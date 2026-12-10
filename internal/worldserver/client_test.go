package worldserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// Headless link clients for the tests (and the measurements): they speak
// internal/proto/link.go exactly as a linked engine would.

const testPassword = "wren-oak-47"

var (
	worldMu    sync.Mutex
	worldCache = map[int64]*world.World{}
)

func cachedWorld(seed int64) *world.World {
	worldMu.Lock()
	defer worldMu.Unlock()
	w := worldCache[seed]
	if w == nil {
		w = world.New(seed)
		worldCache[seed] = w
	}
	return w
}

type testServer struct {
	*Server
	t   *testing.T
	out *syncBuf
	log *syncBuf
}

type syncBuf struct {
	mu  sync.Mutex
	buf []byte
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.buf = append(b.buf, p...)
	b.mu.Unlock()
	return len(p), nil
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// startServer runs a world server on a free loopback port with testPassword.
func startServer(t *testing.T, dir string, mod func(*Options)) *testServer {
	t.Helper()
	if dir == "" {
		dir = t.TempDir()
	}
	pw := filepath.Join(t.TempDir(), "pw.txt")
	if err := os.WriteFile(pw, []byte(testPassword+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, lg := &syncBuf{}, &syncBuf{}
	opt := Options{StateDir: dir, Seed: "wren", Name: "Test valley", PasswordFile: pw, Stdout: out, Worlds: cachedWorld,
		Logf: func(f string, a ...any) {
			lg.Write([]byte(time.Now().Format("15:04:05.000 ")))
			lg.Write(fmtBytes(f, a...))
			lg.Write([]byte{'\n'})
		}}
	if mod != nil {
		mod(&opt)
	}
	s, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Start(ln)
	ts := &testServer{Server: s, t: t, out: out, log: lg}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.Shutdown(ctx)
		if t.Failed() {
			t.Logf("server log:\n%s", lg.String())
		}
	})
	return ts
}

// countConn counts the bytes read from the socket (compressed: the wire).
type countConn struct {
	net.Conn
	in *atomic.Int64
}

func (c countConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.in.Add(int64(n))
	return n, err
}

// client is a headless linked engine.
type client struct {
	t        testing.TB
	ws       *websocket.Conn
	acc      proto.LinkAccepted
	key      string
	wireIn   atomic.Int64
	rawIn    atomic.Int64
	msgs     chan proto.Envelope
	done     chan struct{}
	closeErr atomic.Value
	counts   sync.Map // type → *atomic.Int64
	bytesBy  sync.Map // type → *atomic.Int64
	wmu      sync.Mutex
}

var keyCache sync.Map // salt+pw → derived key

func deriveKey(pw string, salt []byte, p linkauth.Params) ([]byte, error) {
	ck := pw + "|" + hex.EncodeToString(salt)
	if k, ok := keyCache.Load(ck); ok {
		return k.([]byte), nil
	}
	k, err := linkauth.Derive(pw, salt, p)
	if err == nil {
		keyCache.Store(ck, k)
	}
	return k, err
}

func newAdventureKey() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// dial opens a socket to the server's /link.
func dial(t testing.TB, addr string) *client {
	t.Helper()
	c := &client{t: t, msgs: make(chan proto.Envelope, 4096), done: make(chan struct{})}
	d := websocket.Dialer{
		EnableCompression: true, HandshakeTimeout: 5 * time.Second,
		NetDialContext: func(ctx context.Context, network, a string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(ctx, network, a)
			if err != nil {
				return nil, err
			}
			return countConn{conn, &c.wireIn}, nil
		},
	}
	ws, _, err := d.Dial(proto.LinkURL(addr), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	ws.SetReadLimit(proto.LinkMaxServerMsg)
	c.ws = ws
	return c
}

func (c *client) send(t string, payload any) error {
	data, err := proto.Encode(t, payload)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return c.ws.WriteMessage(websocket.TextMessage, data)
}

func (c *client) sendRaw(data []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.ws.WriteMessage(websocket.TextMessage, data)
}

// readOne reads the next message synchronously (handshake only).
func (c *client) readOne(timeout time.Duration) (proto.Envelope, error) {
	c.ws.SetReadDeadline(time.Now().Add(timeout))
	defer c.ws.SetReadDeadline(time.Time{})
	_, data, err := c.ws.ReadMessage()
	if err != nil {
		return proto.Envelope{}, err
	}
	var e proto.Envelope
	err = json.Unmarshal(data, &e)
	return e, err
}

type joinResult struct {
	challenge proto.LinkChallenge
	accepted  *proto.LinkAccepted
	refused   *proto.LinkRefused
	nonce     []byte
	cnonce    []byte
	mac       []byte
}

// join runs the handshake. A nil error with refused set means the server said no.
func (c *client) join(name, pw, key string, protocol int) (joinResult, error) {
	var r joinResult
	if protocol == 0 {
		protocol = proto.LinkProtocol
	}
	if err := c.send(proto.LHello, proto.LinkHello{Protocol: protocol, Build: "test", Name: name}); err != nil {
		return r, err
	}
	e, err := c.readOne(15 * time.Second)
	if err != nil {
		return r, err
	}
	if e.T == proto.LRefused {
		r.refused = &proto.LinkRefused{}
		return r, json.Unmarshal(e.D, r.refused)
	}
	if err := json.Unmarshal(e.D, &r.challenge); err != nil {
		return r, err
	}
	k, err := deriveKey(pw, r.challenge.Salt, r.challenge.KDF)
	if err != nil {
		return r, err
	}
	r.nonce = r.challenge.Nonce
	r.cnonce = make([]byte, linkauth.NonceLen)
	rand.Read(r.cnonce)
	r.mac = linkauth.MAC(k, r.nonce, r.cnonce)
	if err := c.send(proto.LAuth, proto.LinkAuth{ClientNonce: r.cnonce, MAC: r.mac, AdventureKey: key}); err != nil {
		return r, err
	}
	e, err = c.readOne(15 * time.Second)
	if err != nil {
		return r, err
	}
	switch e.T {
	case proto.LRefused:
		r.refused = &proto.LinkRefused{}
		return r, json.Unmarshal(e.D, r.refused)
	case proto.LAccepted:
		r.accepted = &proto.LinkAccepted{}
		if err := json.Unmarshal(e.D, r.accepted); err != nil {
			return r, err
		}
		if !linkauth.VerifyProof(k, r.nonce, r.cnonce, r.accepted.Proof) {
			c.t.Errorf("the server's proof does not verify")
		}
		c.acc, c.key = *r.accepted, key
		go c.readLoop()
	default:
		c.t.Errorf("unexpected %q in the handshake", e.T)
	}
	return r, nil
}

// connect dials and joins, failing the test unless accepted.
func connect(t testing.TB, addr, name string) *client {
	t.Helper()
	c := dial(t, addr)
	r, err := c.join(name, testPassword, newAdventureKey(), 0)
	if err != nil {
		t.Fatalf("join %s: %v", name, err)
	}
	if r.accepted == nil {
		t.Fatalf("join %s refused: %+v", name, r.refused)
	}
	return c
}

func (c *client) readLoop() {
	defer close(c.done)
	for {
		_, data, err := c.ws.ReadMessage()
		if err != nil {
			c.closeErr.Store(err)
			return
		}
		c.rawIn.Add(int64(len(data)))
		var e proto.Envelope
		if json.Unmarshal(data, &e) != nil {
			c.t.Errorf("bad JSON from the server: %.80s", data)
			continue
		}
		v, _ := c.counts.LoadOrStore(e.T, new(atomic.Int64))
		v.(*atomic.Int64).Add(1)
		v, _ = c.bytesBy.LoadOrStore(e.T, new(atomic.Int64))
		v.(*atomic.Int64).Add(int64(len(data)))
		select {
		case c.msgs <- e:
		default: // the test is not reading: keep the newest only
			select {
			case <-c.msgs:
			default:
			}
			c.msgs <- e
		}
	}
}

func (c *client) count(t string) int64 {
	if v, ok := c.counts.Load(t); ok {
		return v.(*atomic.Int64).Load()
	}
	return 0
}

// await returns the first message of type t (others are passed to seen, if set).
func (c *client) await(t string, timeout time.Duration, seen func(proto.Envelope)) (proto.Envelope, bool) {
	deadline := time.After(timeout)
	for {
		select {
		case e := <-c.msgs:
			if e.T == t {
				return e, true
			}
			if seen != nil {
				seen(e)
			}
		case <-deadline:
			return proto.Envelope{}, false
		case <-c.done:
			// Drain what is left.
			for {
				select {
				case e := <-c.msgs:
					if e.T == t {
						return e, true
					}
				default:
					return proto.Envelope{}, false
				}
			}
		}
	}
}

func (c *client) drain() {
	for {
		select {
		case <-c.msgs:
		default:
			return
		}
	}
}

func (c *client) close() { c.ws.Close() }

// obsAt is a standing observer at a point (eye 1.6 m above the feet).
func obsAt(w *world.World, x, z float32) proto.LinkObs {
	fy := w.HeightAt(x, z)
	return proto.LinkObs{Present: true, X: x, Y: fy + 1.6, Z: z, FY: fy, Move: "still", Still: 5,
		Stealth: 1, CrouchBonus: 0.75, Settle: 1, Familiarity: 1, Tool: "none"}
}

// pump sends obs at 10 Hz until stop is closed.
func (c *client) pump(o func() proto.LinkObs, stop <-chan struct{}) {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-c.done:
			return
		case <-t.C:
			if c.send(proto.LObs, o()) != nil {
				return
			}
		}
	}
}

func fmtBytes(f string, a ...any) []byte { return []byte(fmt.Sprintf(f, a...)) }
