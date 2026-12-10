package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// Bot states in the report.
const (
	stateDialing  = "dialing"
	stateLinked   = "linked"
	stateDone     = "done"     // stayed the whole time and said bye
	stateRefused  = "refused"  // the server said no (Refusal)
	stateFailed   = "failed"   // could not connect or the handshake broke
	stateDropped  = "dropped"  // the connection ended early (notice or error)
	stateCanceled = "canceled" // interrupted (Ctrl-C) before the end
)

// seedRadius matches the engine's scattered-seed reach (internal/game/seed.go).
const (
	seedRadius = 80
	seedTTL    = 600
	pingEvery  = 2 * time.Second
)

// countConn counts the bytes that cross the TCP connection: the WebSocket frames
// after permessage-deflate (plus the HTTP upgrade), i.e. what the network carries.
type countConn struct {
	net.Conn
	in, out atomic.Int64
}

func (c *countConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.in.Add(int64(n))
	return n, err
}

func (c *countConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.out.Add(int64(n))
	return n, err
}

// keyCache derives the shared key once per (password, salt, params): every bot of
// a run talks to the same server, and PBKDF2 at 200 000 rounds is deliberately slow.
type keyCache struct {
	mu   sync.Mutex
	keys map[string][]byte
}

func (k *keyCache) get(password string, salt []byte, p linkauth.Params) ([]byte, error) {
	id := fmt.Sprintf("%s|%x|%s|%d|%d", password, salt, p.Alg, p.Iter, p.Len)
	k.mu.Lock()
	defer k.mu.Unlock()
	if key, ok := k.keys[id]; ok {
		return key, nil
	}
	key, err := linkauth.Derive(password, salt, p)
	if err != nil {
		return nil, err
	}
	if k.keys == nil {
		k.keys = map[string][]byte{}
	}
	k.keys[id] = key
	return key, nil
}

// worlds builds each announced world once and answers ground heights (the world's
// caches are not meant for many goroutines at once, hence the lock).
type worlds struct {
	mu sync.Mutex
	m  map[int64]*world.World
}

func (w *worlds) height(seed int64, x, z float32) float32 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.get(seed).HeightAt(x, z)
}

func (w *worlds) spawn(seed int64) (core.Vec3, float32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.get(seed).Spawn()
}

func (w *worlds) get(seed int64) *world.World {
	if w.m == nil {
		w.m = map[int64]*world.World{}
	}
	wd, ok := w.m[seed]
	if !ok {
		wd = world.New(seed)
		w.m[seed] = wd
	}
	return wd
}

// shared is what every bot of one run uses.
type shared struct {
	cfg    config
	keys   keyCache
	worlds worlds
}

// bot is one headless player.
type bot struct {
	idx  int
	name string
	sh   *shared
	rng  *rand.Rand

	conn *websocket.Conn
	cc   *countConn
	wmu  sync.Mutex // one writer at a time (gorilla)

	mu sync.Mutex // guards st and the pending maps
	st botStats

	seed     int64
	walker   walker
	reqN     uint32
	seedAsks map[uint32]time.Time
	lures    map[uint32]time.Time
}

func newBot(idx int, sh *shared) *bot {
	rs := uint64(sh.cfg.Seed)
	if rs == 0 {
		rs = uint64(time.Now().UnixNano())
	}
	b := &bot{
		idx: idx, sh: sh,
		name:     fmt.Sprintf("%s %d", sh.cfg.Name, idx+1),
		rng:      rand.New(rand.NewPCG(rs, uint64(idx)+1)),
		seedAsks: map[uint32]time.Time{},
		lures:    map[uint32]time.Time{},
	}
	b.st = botStats{Bot: idx + 1, Name: b.name, State: stateDialing, ByType: map[string]*typeStat{}, LureRefused: map[string]int{}}
	return b
}

// run connects, plays for the configured time and leaves. It never panics on a bad
// server: every failure ends up in the bot's stats.
func (b *bot) run(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			b.fail(stateFailed, fmt.Sprintf("panic: %v", r))
		}
		if b.conn != nil {
			_ = b.conn.Close()
		}
	}()
	acc, err := b.connect(ctx)
	if err != nil {
		return // connect recorded why
	}
	b.play(ctx, acc)
}

func (b *bot) fail(state, why string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.st.State = state
	if b.st.Err == "" {
		b.st.Err = why
	}
}

// connect dials and runs the handshake (MP.3): hello → challenge → auth → accepted.
func (b *bot) connect(ctx context.Context) (*proto.LinkAccepted, error) {
	cfg := b.sh.cfg
	start := time.Now()
	d := websocket.Dialer{
		HandshakeTimeout:  proto.LinkHandshakeTimeout,
		EnableCompression: true,
		NetDialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := (&net.Dialer{Timeout: proto.LinkHandshakeTimeout}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			cc := &countConn{Conn: c}
			b.mu.Lock() // progress() reads it
			b.cc = cc
			b.mu.Unlock()
			return cc, nil
		},
	}
	dctx, cancel := context.WithTimeout(ctx, proto.LinkHandshakeTimeout)
	defer cancel()
	conn, resp, err := d.DialContext(dctx, proto.LinkURL(cfg.Addr), nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		b.fail(stateFailed, "dial: "+err.Error())
		return nil, err
	}
	b.conn = conn
	conn.SetReadLimit(proto.LinkMaxServerMsg)
	_ = conn.SetReadDeadline(start.Add(proto.LinkHandshakeTimeout))
	b.mu.Lock()
	b.st.DialMs = ms(time.Since(start))
	b.mu.Unlock()

	if err := b.send(proto.LHello, proto.LinkHello{Protocol: proto.LinkProtocol, Build: "botclient " + proto.BuildInfo(), Name: b.name}); err != nil {
		b.fail(stateFailed, "hello: "+err.Error())
		return nil, err
	}
	var ch proto.LinkChallenge
	if err := b.expect(proto.LChallenge, &ch); err != nil {
		return nil, err
	}
	if err := ch.KDF.Validate(); err != nil {
		b.fail(stateFailed, "challenge: "+err.Error())
		return nil, err
	}
	b.mu.Lock()
	b.st.Server = ch.ServerName
	b.mu.Unlock()
	password := cfg.Password
	if cfg.Wrong {
		password = "not " + password + " at all"
	}
	keyStart := time.Now()
	key, err := b.sh.keys.get(password, ch.Salt, ch.KDF)
	if err != nil {
		b.fail(stateFailed, "derive: "+err.Error())
		return nil, err
	}
	keyTime := time.Since(keyStart)
	cn, err := linkauth.NewNonce()
	if err != nil {
		b.fail(stateFailed, err.Error())
		return nil, err
	}
	akey := make([]byte, 16)
	for i := range akey {
		akey[i] = byte(b.rng.UintN(256))
	}
	auth := proto.LinkAuth{ClientNonce: cn, MAC: linkauth.MAC(key, ch.Nonce, cn), AdventureKey: hex.EncodeToString(akey)}
	if err := b.send(proto.LAuth, auth); err != nil {
		b.fail(stateFailed, "auth: "+err.Error())
		return nil, err
	}
	var acc proto.LinkAccepted
	if err := b.expect(proto.LAccepted, &acc); err != nil {
		return nil, err
	}
	if !linkauth.VerifyProof(key, ch.Nonce, cn, acc.Proof) {
		b.fail(stateFailed, "the server's proof does not match: it does not know the password")
		return nil, errors.New("bad proof")
	}
	// The probe: does this tool build the same world as the server?
	var worst float64
	for i, p := range proto.LinkProbePoints {
		if i >= len(acc.Probe) {
			worst = 1e9 // no probe at all: certainly not the same world
			break
		}
		worst = math.Max(worst, math.Abs(float64(b.sh.worlds.height(acc.Seed, p[0], p[1])-acc.Probe[i])))
	}
	b.mu.Lock()
	b.st.State = stateLinked
	b.st.PlayerID = acc.PlayerID
	b.st.Name = acc.Name
	b.st.HandshakeMs = ms(time.Since(start) - keyTime) // the network part; the KDF is local
	b.st.KDFMs = ms(keyTime)
	b.st.ProbeDiff = worst
	b.st.SeedText = acc.SeedText
	b.st.MaxPlayers = acc.MaxPlayers
	b.mu.Unlock()
	return &acc, nil
}

// expect reads one handshake message of the wanted type; a refusal is recorded.
func (b *bot) expect(t string, v any) error {
	_, data, err := b.conn.ReadMessage()
	if err != nil {
		b.fail(stateFailed, "waiting for "+t+": "+err.Error())
		return err
	}
	var env proto.Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		b.fail(stateFailed, "bad JSON from the server: "+err.Error())
		return err
	}
	switch env.T {
	case t:
		if err := json.Unmarshal(env.D, v); err != nil {
			b.fail(stateFailed, "bad "+t+": "+err.Error())
			return err
		}
		return nil
	case proto.LRefused:
		var r proto.LinkRefused
		_ = json.Unmarshal(env.D, &r)
		b.mu.Lock()
		b.st.State = stateRefused
		b.st.Refusal = &r
		b.mu.Unlock()
		return fmt.Errorf("refused: %s", r.Reason)
	}
	b.fail(stateFailed, fmt.Sprintf("expected %s, got %q", t, env.T))
	return errors.New("unexpected message")
}

// send writes one envelope (raw bytes counted).
func (b *bot) send(t string, payload any) error {
	data, err := proto.Encode(t, payload)
	if err != nil {
		return err
	}
	b.wmu.Lock()
	_ = b.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err = b.conn.WriteMessage(websocket.TextMessage, data)
	b.wmu.Unlock()
	if err == nil {
		b.mu.Lock()
		b.st.RawUp += int64(len(data))
		b.st.MsgsUp++
		b.mu.Unlock()
	}
	return err
}

// play is the linked part: obs at ObsHz, pings, seed now and then, until the time
// is up, the context ends or the server lets go.
func (b *bot) play(ctx context.Context, acc *proto.LinkAccepted) {
	cfg := b.sh.cfg
	b.seed = acc.Seed
	spawn, yaw := b.sh.worlds.spawn(acc.Seed)
	b.walker = newWalker(cfg.Walk, b.idx, spawn, yaw, b.rng, func(x, z float32) float32 { return b.sh.worlds.height(acc.Seed, x, z) })

	linkedAt := time.Now()
	b.mu.Lock()
	b.st.wireInAt, b.st.wireOutAt = b.cc.in.Load(), b.cc.out.Load()
	b.st.rawUpAt = b.st.RawUp
	b.mu.Unlock()

	b.conn.SetPongHandler(func(s string) error {
		if len(s) == 8 {
			sent := time.Unix(0, int64(binary.BigEndian.Uint64([]byte(s))))
			b.mu.Lock()
			b.st.ping.add(ms(time.Since(sent)))
			b.mu.Unlock()
		}
		return nil
	})
	readDone := make(chan error, 1)
	go func() { readDone <- b.readLoop() }()

	end := time.NewTimer(cfg.Duration)
	defer end.Stop()
	obsT := time.NewTicker(time.Second / time.Duration(cfg.ObsHz))
	defer obsT.Stop()
	pingT := time.NewTicker(pingEvery)
	defer pingT.Stop()
	nextSeed := b.nextSeed()
	last := time.Now()

	finish := func(state string) {
		b.mu.Lock()
		b.st.ConnectedS = time.Since(linkedAt).Seconds()
		b.st.wireIn = b.cc.in.Load() - b.st.wireInAt
		b.st.wireOut = b.cc.out.Load() - b.st.wireOutAt
		if b.st.State == stateLinked {
			b.st.State = state
		}
		b.mu.Unlock()
	}

	for {
		select {
		case <-ctx.Done():
			b.leave("interrupted", readDone)
			finish(stateCanceled)
			return
		case <-end.C:
			b.leave("quit", readDone)
			finish(stateDone)
			return
		case err := <-readDone:
			if err != nil {
				b.fail(stateDropped, err.Error())
			}
			finish(stateDropped)
			return
		case <-pingT.C:
			var p [8]byte
			binary.BigEndian.PutUint64(p[:], uint64(time.Now().UnixNano()))
			_ = b.conn.WriteControl(websocket.PingMessage, p[:], time.Now().Add(5*time.Second))
		case now := <-obsT.C:
			dt := float32(now.Sub(last).Seconds())
			last = now
			o := b.walker.step(dt)
			if err := b.send(proto.LObs, o); err != nil {
				b.fail(stateDropped, "obs: "+err.Error())
				finish(stateDropped)
				return
			}
			if cfg.SeedEvery > 0 && now.After(nextSeed) && b.walker.resting() {
				nextSeed = b.nextSeed()
				b.askSeed()
			}
		}
	}
}

func (b *bot) nextSeed() time.Time {
	d := b.sh.cfg.SeedEvery
	return time.Now().Add(time.Duration(float64(d) * (0.5 + b.rng.Float64())))
}

// askSeed asks what seed would bring at the spot in front of the bot; the answer
// (handled in readLoop) scatters it when birds can come, like the engine does.
func (b *bot) askSeed() {
	pos := b.walker.seedSpot()
	b.mu.Lock()
	b.reqN++
	req := b.reqN
	b.seedAsks[req] = time.Now()
	b.st.SeedAsks++
	b.mu.Unlock()
	_ = b.send(proto.LSeedAsk, proto.LinkSeedAsk{Req: req, Pos: pos, Radius: seedRadius})
}

func (b *bot) scatter() {
	pos := b.walker.seedSpot()
	b.mu.Lock()
	b.reqN++
	req := b.reqN
	b.lures[req] = time.Now()
	b.mu.Unlock()
	_ = b.send(proto.LLure, proto.LinkLure{Req: req, Kind: "seed", Pos: pos, Radius: seedRadius, TTL: seedTTL})
}

// leave says bye, closes politely and waits briefly for the reader to finish.
func (b *bot) leave(reason string, readDone <-chan error) {
	_ = b.send(proto.LBye, proto.LinkBye{Reason: reason})
	_ = b.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, reason), time.Now().Add(time.Second))
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
	}
}

// readLoop reads until the connection ends. It returns nil when the end was ours
// (bye / close after the time was up) and an error when the server ended it.
func (b *bot) readLoop() error {
	var lastTick uint32
	for {
		_ = b.conn.SetReadDeadline(time.Now().Add(proto.LinkReadTimeout))
		_, data, err := b.conn.ReadMessage()
		if err != nil {
			var ce *websocket.CloseError
			if errors.As(err, &ce) && ce.Code == websocket.CloseNormalClosure {
				b.mu.Lock()
				notice := b.st.lastNotice
				b.mu.Unlock()
				if notice != "" && notice != proto.NoticeInfo {
					return fmt.Errorf("server closed after notice %q", notice)
				}
				return nil
			}
			b.mu.Lock()
			done := b.st.State != stateLinked
			b.mu.Unlock()
			if done {
				return nil
			}
			return err
		}
		var env proto.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			return fmt.Errorf("bad JSON from the server: %v", err)
		}
		now := time.Now()
		b.mu.Lock()
		b.st.RawDown += int64(len(data))
		b.st.MsgsDown++
		ts := b.st.ByType[env.T]
		if ts == nil {
			ts = &typeStat{}
			b.st.ByType[env.T] = ts
		}
		ts.N++
		ts.Bytes += int64(len(data))
		b.mu.Unlock()

		switch env.T {
		case proto.LBirds:
			var m proto.LinkBirds
			if err := json.Unmarshal(env.D, &m); err != nil {
				return fmt.Errorf("bad birds: %v", err)
			}
			b.mu.Lock()
			if lastTick != 0 && m.Tick > lastTick+1 {
				b.st.TicksSkipped += int(m.Tick - lastTick - 1)
			}
			lastTick = m.Tick
			if m.Key {
				b.st.KeyFrames++
				b.st.KeyRows += len(m.B)
			} else {
				b.st.Deltas++
				b.st.DeltaRows += len(m.B)
			}
			if len(m.B) > b.st.MaxRows {
				b.st.MaxRows = len(m.B)
			}
			b.st.Gone += len(m.Gone)
			b.mu.Unlock()
		case proto.LEvents:
			var m proto.LinkEvents
			if err := json.Unmarshal(env.D, &m); err == nil {
				b.mu.Lock()
				b.st.Events += len(m.Ev)
				for _, e := range m.Ev {
					if e.Kind == core.EvFlush {
						b.st.Flushes++
						if e.By == b.st.PlayerID {
							b.st.FlushedByMe++
						}
					}
				}
				b.mu.Unlock()
			}
		case proto.LPlayers:
			var m proto.LinkPlayers
			if err := json.Unmarshal(env.D, &m); err == nil {
				b.mu.Lock()
				if len(m.List) > b.st.OthersSeen {
					b.st.OthersSeen = len(m.List)
				}
				b.mu.Unlock()
			}
		case proto.LSeedInfo:
			var m proto.LinkSeedInfo
			if err := json.Unmarshal(env.D, &m); err == nil {
				b.mu.Lock()
				if t, ok := b.seedAsks[m.Req]; ok {
					b.st.seedRTT.add(ms(now.Sub(t)))
					delete(b.seedAsks, m.Req)
				}
				b.mu.Unlock()
				if !m.Dark && m.Birds > 0 {
					b.scatter()
				}
			}
		case proto.LLureAck:
			var m proto.LinkLureAck
			if err := json.Unmarshal(env.D, &m); err == nil {
				b.mu.Lock()
				if t, ok := b.lures[m.Req]; ok {
					b.st.lureRTT.add(ms(now.Sub(t)))
					delete(b.lures, m.Req)
				}
				if m.OK {
					b.st.LuresOK++
				} else {
					b.st.LureRefused[m.Reason]++
				}
				b.mu.Unlock()
			}
		case proto.LNotice:
			var m proto.LinkNotice
			if err := json.Unmarshal(env.D, &m); err == nil {
				b.mu.Lock()
				b.st.Notices = append(b.st.Notices, m.Kind+": "+m.Text)
				b.st.lastNotice = m.Kind
				b.mu.Unlock()
			}
		}
	}
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
