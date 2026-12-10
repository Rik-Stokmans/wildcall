package worldserver

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// Outbound queue limits (MP.3 "Slow players").
const (
	queueMaxMsgs  = 256
	queueMaxBytes = 4 << 20
	queueStall    = 5 * time.Second // a queue full this long: the player is dropped ("lost")
	writeTimeout  = 10 * time.Second
	closeGrace    = 2 * time.Second // time the writer gets to flush a notice before the socket closes
)

type outMsg struct {
	data  []byte
	birds bool // may be dropped when the queue is full (the next birds is then a key frame)
}

// outQueue is one player's outbound messages, drained by its writer goroutine.
type outQueue struct {
	mu        sync.Mutex
	msgs      []outMsg
	bytes     int
	closing   bool // no more messages; the writer closes after what is queued
	fullSince time.Time
	wake      chan struct{}
	needKey   atomic.Bool // a birds message was dropped: send a key frame next
	dropped   atomic.Int64
}

func newOutQueue() *outQueue { return &outQueue{wake: make(chan struct{}, 1)} }

func (q *outQueue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// push queues a message. A birds message is dropped when the queue is full; any
// other message makes room by dropping a queued birds message, and is queued even
// beyond the limit when there is none (events and answers are never dropped while
// the connection lives; a queue that stays full drops the player instead).
func (q *outQueue) push(data []byte, birds bool, now time.Time) {
	q.mu.Lock()
	if q.closing {
		q.mu.Unlock()
		return
	}
	full := len(q.msgs) >= queueMaxMsgs || q.bytes+len(data) > queueMaxBytes
	if full {
		if q.fullSince.IsZero() {
			q.fullSince = now
		}
		if birds {
			q.mu.Unlock()
			q.needKey.Store(true)
			q.dropped.Add(1)
			return
		}
		for i := range q.msgs {
			if q.msgs[i].birds {
				q.bytes -= len(q.msgs[i].data)
				q.msgs = append(q.msgs[:i], q.msgs[i+1:]...)
				q.needKey.Store(true)
				q.dropped.Add(1)
				break
			}
		}
	} else {
		q.fullSince = time.Time{}
	}
	q.msgs = append(q.msgs, outMsg{data: data, birds: birds})
	q.bytes += len(data)
	q.mu.Unlock()
	q.signal()
}

// stalled reports whether the queue has been full for longer than queueStall.
func (q *outQueue) stalled(now time.Time) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return !q.fullSince.IsZero() && now.Sub(q.fullSince) > queueStall
}

// take removes everything queued.
func (q *outQueue) take(buf []outMsg) ([]outMsg, bool) {
	q.mu.Lock()
	buf = append(buf[:0], q.msgs...)
	clear(q.msgs)
	q.msgs = q.msgs[:0]
	q.bytes = 0
	q.fullSince = time.Time{}
	closing := q.closing
	q.mu.Unlock()
	return buf, closing
}

// close stops the queue after what is in it (plus last, when given).
func (q *outQueue) close(last []byte) {
	q.mu.Lock()
	if !q.closing {
		if last != nil {
			q.msgs = append(q.msgs, outMsg{data: last})
		}
		q.closing = true
	}
	q.mu.Unlock()
	q.signal()
}

// player is one accepted connection.
type player struct {
	id   uint32
	name string
	key  string // adventure key
	ip   string
	ws   *websocket.Conn
	out  *outQueue
	at   time.Time // accepted

	gone     chan struct{} // closed when the connection is finished
	goneOnce sync.Once
	dropOnce sync.Once

	rawOut atomic.Int64 // bytes handed to the socket (before compression)

	mu      sync.Mutex // guards the inputs below (reader goroutine → world goroutine)
	obs     proto.LinkObs
	hasObs  bool
	noise   float32 // max noise since the last step
	inbox   []any   // *proto.LinkLure, *proto.LinkSeedAsk
	circ    map[string]proto.LinkCircuit
	lureAt  time.Time
	askAt   []time.Time
	unknown bool // an unknown message type was logged

	// World goroutine only.
	view worldView
}

// worldView is what the world goroutine remembers about one player's streams.
type worldView struct {
	present   bool
	eye       core.Vec3
	obs       proto.LinkObs
	sent      map[uint32]sentRow // bird id → the row last sent
	sinceKey  int
	nestsSent []byte
	nestsAt   float64
	luresSent []byte
	luresAt   float64
	sawOthers bool
	nestAcc   float64
	lureAcc   float64
}

func (p *player) finish() { p.goneOnce.Do(func() { close(p.gone) }) }

// takeInputs hands the world goroutine the latest obs and the queued requests.
func (p *player) takeInputs() (o proto.LinkObs, has bool, inbox []any, circ []proto.LinkCircuit) {
	p.mu.Lock()
	o, has = p.obs, p.hasObs
	o.Noise = p.noise // a burst counts once: the max since the last step, then 0
	p.noise = 0
	inbox = p.inbox
	p.inbox = nil
	for _, c := range p.circ {
		circ = append(circ, c)
	}
	clear(p.circ)
	p.mu.Unlock()
	return
}

// send queues a message for this player.
func (p *player) send(t string, payload any) {
	data, err := proto.Encode(t, payload)
	if err != nil {
		return
	}
	p.out.push(data, false, time.Now())
}

// writer drains the queue onto the socket, with pings every LinkPingEvery.
func (p *player) writer(wire *atomic.Int64) {
	defer p.finish()
	ping := time.NewTicker(proto.LinkPingEvery)
	defer ping.Stop()
	var buf []outMsg
	for {
		select {
		case <-p.out.wake:
		case <-ping.C:
			if err := p.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
				p.ws.Close()
				return
			}
			continue
		case <-p.gone:
			return
		}
		var closing bool
		buf, closing = p.out.take(buf)
		for _, m := range buf {
			_ = p.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := p.ws.WriteMessage(websocket.TextMessage, m.data); err != nil {
				p.ws.Close()
				return
			}
			p.rawOut.Add(int64(len(m.data)))
			wire.Add(int64(len(m.data)))
		}
		if closing {
			_ = p.ws.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			// Give the client a moment to read before the socket goes.
			time.AfterFunc(closeGrace, func() { p.ws.Close() })
			return
		}
	}
}

// readLimited reads one message of at most limit bytes AFTER decompression
// (gorilla's SetReadLimit counts the compressed frames only: a small deflated frame
// could otherwise inflate to any size).
func readLimited(ws *websocket.Conn, limit int64) (int, []byte, error) {
	mt, r, err := ws.NextReader()
	if err != nil {
		return 0, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return 0, nil, err
	}
	if int64(len(data)) > limit {
		return 0, nil, websocket.ErrReadLimit
	}
	return mt, data, nil
}

// bucket is a token bucket (LinkClientRate per second, LinkClientBurst deep).
type bucket struct {
	tokens float64
	at     time.Time
}

func (b *bucket) take(now time.Time) bool {
	if b.at.IsZero() {
		b.tokens, b.at = proto.LinkClientBurst, now
	}
	b.tokens += now.Sub(b.at).Seconds() * proto.LinkClientRate
	if b.tokens > proto.LinkClientBurst {
		b.tokens = proto.LinkClientBurst
	}
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// errLimit / errIdle end a reader with the matching notice.
var (
	errLimit = errors.New("limit")
	errIdle  = errors.New("idle")
	errBye   = errors.New("bye")
)

// reader reads client messages until the connection ends; the returned error says
// why (errBye, errLimit, errIdle, or a socket error).
func (s *Server) reader(p *player) (err error) {
	defer func() {
		if r := recover(); r != nil {
			s.logf("panic in the handler of %s (id %d): %v", p.name, p.id, r)
			err = errLimit
		}
	}()
	p.ws.SetReadLimit(proto.LinkMaxClientMsg)
	var tb bucket
	for {
		_ = p.ws.SetReadDeadline(time.Now().Add(s.idle))
		mt, data, err := readLimited(p.ws, proto.LinkMaxClientMsg)
		if err != nil {
			var ne net.Error
			switch {
			case errors.Is(err, websocket.ErrReadLimit):
				return errLimit
			case errors.As(err, &ne) && ne.Timeout():
				return errIdle
			}
			return err
		}
		now := time.Now()
		if !tb.take(now) || mt != websocket.TextMessage {
			return errLimit
		}
		var env proto.Envelope
		if json.Unmarshal(data, &env) != nil {
			return errLimit
		}
		if err := s.handle(p, env, now); err != nil {
			return err
		}
	}
}

// handle takes one client message (reader goroutine).
func (s *Server) handle(p *player, env proto.Envelope, now time.Time) error {
	switch env.T {
	case proto.LObs:
		var o proto.LinkObs
		if json.Unmarshal(env.D, &o) != nil {
			return errLimit
		}
		if !o.Clamp() {
			return nil // a NaN or an impossible position: ignored
		}
		p.mu.Lock()
		p.obs, p.hasObs = o, true
		if o.Noise > p.noise {
			p.noise = o.Noise
		}
		p.mu.Unlock()
	case proto.LLure:
		var l proto.LinkLure
		if json.Unmarshal(env.D, &l) != nil {
			return errLimit
		}
		p.mu.Lock()
		early := !p.lureAt.IsZero() && now.Sub(p.lureAt) < time.Duration(proto.LinkLureGap*float64(time.Second))
		full := len(p.inbox) >= 16
		if !early && !full {
			p.lureAt = now
			p.inbox = append(p.inbox, &l)
		}
		p.mu.Unlock()
		if early || full {
			p.send(proto.LLureAck, proto.LinkLureAck{Req: l.Req, Reason: "rate"})
		}
	case proto.LSeedAsk:
		var a proto.LinkSeedAsk
		if json.Unmarshal(env.D, &a) != nil {
			return errLimit
		}
		p.mu.Lock()
		keep := p.askAt[:0]
		for _, t := range p.askAt {
			if now.Sub(t) < time.Second {
				keep = append(keep, t)
			}
		}
		p.askAt = keep
		if len(p.askAt) < proto.LinkSeedAskHz && len(p.inbox) < 16 {
			p.askAt = append(p.askAt, now)
			p.inbox = append(p.inbox, &a)
		}
		p.mu.Unlock()
	case proto.LCircuit:
		var c proto.LinkCircuit
		if json.Unmarshal(env.D, &c) != nil {
			return errLimit
		}
		p.mu.Lock()
		if p.circ == nil {
			p.circ = map[string]proto.LinkCircuit{}
		}
		// The latest request per key wins; a handful of keys at most per tick.
		if _, ok := p.circ[c.Key]; ok || len(p.circ) < 2*proto.LinkMaxCircuitsEach {
			p.circ[c.Key] = c
		}
		p.mu.Unlock()
	case proto.LBye:
		var b proto.LinkBye
		_ = json.Unmarshal(env.D, &b)
		if len(b.Reason) > 64 {
			b.Reason = b.Reason[:64]
		}
		s.logf("bye id=%d name=%q reason=%q", p.id, p.name, b.Reason)
		return errBye
	default:
		p.mu.Lock()
		first := !p.unknown
		p.unknown = true
		p.mu.Unlock()
		if first {
			s.logf("ignoring unknown message %q from id=%d", truncate(env.T, 32), p.id)
		}
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
