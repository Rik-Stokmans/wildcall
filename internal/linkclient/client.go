// Package linkclient is the linked engine's end of the link to a world server
// (docs/contract.md "Multiplayer", MP.2-MP.4 and MP.7): it dials
// ws://<host>:<port>/link, runs the handshake (hello → challenge → auth with the
// linkauth MAC → accepted, whose proof it checks), pumps messages both ways and
// reconnects with back-off when the link drops.
//
// The client never touches game state. Everything it learns goes into an inbox that
// the owner drains with Poll on its own goroutine (the session's simulation
// goroutine), so the game stays single-threaded:
//
//	EvStatus    the link's state changed (connecting, linked, reconnecting, refused, failed)
//	EvAccepted  a handshake succeeded (the first one and every reconnect)
//	EvMessage   one server message after accepted (type and raw payload)
//
// The password is used for the first handshake only: the derived key (and the salt
// and parameters it belongs to) is kept in memory for reconnects and the password
// is dropped. Neither is ever written anywhere.
package linkclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// Event kinds.
const (
	EvStatus   = 1 // Status holds the new state
	EvAccepted = 2 // Accepted (and AdventureKey) hold the handshake's result
	EvMessage  = 3 // T and D hold one server message
)

// Event is one thing the client learnt, in order.
type Event struct {
	Kind         int
	Status       proto.LinkStatus
	Accepted     *proto.LinkAccepted
	AdventureKey string
	T            string
	D            json.RawMessage
}

// DefaultBackoff are the reconnect delays (MP.7): 1, 2, 4, 8, 15, 30 s, then 30 s
// for ever, each ±20 % jitter and never shorter than a notice's retryAfter.
var DefaultBackoff = []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}

// Options configure a Client.
type Options struct {
	Addr     string // normalised host:port (proto.LinkAddr)
	Name     string // the player's name, cleaned (proto.LinkCleanName)
	Password string // as typed; used for the first handshake, then forgotten
	Build    string // proto.BuildInfo()
	// AdventureKey returns the player's adventure key on the server with this id
	// (called once, during the first handshake, on the client's goroutine). A result
	// that is not a valid key is replaced by a fresh one.
	AdventureKey func(serverID string) string
	// Backoff overrides DefaultBackoff (tests).
	Backoff []time.Duration
	// Logf receives diagnostics (nil = silent). Never the password or the key.
	Logf func(format string, args ...any)
}

// inboxMax bounds the inbox: beyond it, bird stream messages are dropped (the next
// key frame, at most 2 s away, repairs the cache); nothing else is.
const inboxMax = 4096

// sendQueue is the number of messages waiting to be written per connection.
const sendQueue = 256

// Client is one link. Start it with Start; stop it with Close.
type Client struct {
	opt Options

	mu       sync.Mutex
	inbox    []Event
	password string
	key      []byte
	salt     []byte
	kdf      linkauth.Params
	advKey   string
	serverID string
	server   string // server name
	cur      *link  // the live connection (nil while not linked)
	last     proto.LinkStatus

	closed    chan struct{}
	closeOnce sync.Once
	done      chan struct{}

	recv, sent atomic.Uint64
	bytesIn    atomic.Int64
}

// link is one live connection after accepted.
type link struct {
	ws    *websocket.Conn
	out   chan []byte
	stop  chan struct{} // closed when the connection ends (reader gone)
	once  sync.Once
	wdone chan struct{} // closed when the writer has finished
}

func (l *link) end() { l.once.Do(func() { close(l.stop) }) }

// Start begins connecting in the background. The first event is EvStatus
// "connecting".
func Start(opt Options) *Client {
	if len(opt.Backoff) == 0 {
		opt.Backoff = DefaultBackoff
	}
	c := &Client{opt: opt, password: opt.Password, closed: make(chan struct{}), done: make(chan struct{})}
	c.opt.Password = ""
	c.status(proto.LinkStatus{State: proto.LinkConnecting, Addr: opt.Addr, Name: opt.Name, Text: "Finding the server…"})
	go c.run()
	return c
}

func (c *Client) logf(format string, args ...any) {
	if c.opt.Logf != nil {
		c.opt.Logf("link: "+format, args...)
	}
}

// Poll appends every event since the last Poll to dst (in order) and returns it.
func (c *Client) Poll(dst []Event) []Event {
	c.mu.Lock()
	dst = append(dst, c.inbox...)
	clear(c.inbox)
	c.inbox = c.inbox[:0]
	c.mu.Unlock()
	return dst
}

func (c *Client) push(e Event) {
	c.mu.Lock()
	if e.Kind == EvMessage && e.T == proto.LBirds && len(c.inbox) >= inboxMax {
		c.mu.Unlock()
		return
	}
	c.inbox = append(c.inbox, e)
	c.mu.Unlock()
}

func (c *Client) status(st proto.LinkStatus) {
	c.mu.Lock()
	c.last = st
	c.mu.Unlock()
	c.push(Event{Kind: EvStatus, Status: st})
}

// Status is the last state reported.
func (c *Client) Status() proto.LinkStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// Connected reports whether a connection is live (accepted and not yet dropped).
func (c *Client) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur != nil
}

// Counts are the messages received from and handed to the server since Start, and
// the bytes received (after decompression).
func (c *Client) Counts() (recv, sent uint64, bytesIn int64) {
	return c.recv.Load(), c.sent.Load(), c.bytesIn.Load()
}

// Send queues one message for the server. It returns false when no connection is
// live or the queue is full (the message is dropped: every message the linked
// engine sends is either repeated or re-sent on reconnect).
func (c *Client) Send(t string, payload any) bool {
	data, err := proto.Encode(t, payload)
	if err != nil {
		c.logf("encode %s: %v", t, err)
		return false
	}
	c.mu.Lock()
	l := c.cur
	c.mu.Unlock()
	if l == nil {
		return false
	}
	select {
	case l.out <- data:
		c.sent.Add(1)
		return true
	case <-l.stop:
	default:
	}
	return false
}

// Close leaves the server: says bye (when connected), closes the socket and stops
// reconnecting. No event follows. It waits at most about a second.
func (c *Client) Close(reason string) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		l := c.cur
		c.mu.Unlock()
		if l != nil {
			if data, err := proto.Encode(proto.LBye, proto.LinkBye{Reason: reason}); err == nil {
				select {
				case l.out <- data:
				default:
				}
			}
		}
		close(c.closed)
		if l != nil {
			select {
			case <-l.wdone:
			case <-time.After(time.Second):
			}
			_ = l.ws.Close()
		}
	})
	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
	}
	c.mu.Lock()
	c.inbox = nil
	c.mu.Unlock()
}

// refusal is a handshake the server (or this client) said no to.
type refusal struct {
	reason, text string
	retryAfter   float32
}

func (r *refusal) Error() string { return "refused " + r.reason + ": " + r.text }

// fatal reports whether retrying cannot help (MP.7: password, version and the like
// end the link; full, busy, blocked and shutdown are waited out).
func (r *refusal) fatal() bool {
	switch r.reason {
	case proto.RefuseFull, proto.RefuseBusy, proto.RefuseBlocked, proto.RefuseShutdown:
		return false
	}
	return true
}

func refusedWith(reason, text string) *refusal {
	if text == "" {
		text = proto.LinkRefusalText[reason]
	}
	return &refusal{reason: reason, text: text}
}

func (c *Client) run() {
	defer close(c.done)
	attempt := 0
	linked := false
	var lastNotice *proto.LinkNotice
	for {
		if c.isClosed() {
			return
		}
		ws, acc, err := c.connect()
		if c.isClosed() {
			if ws != nil {
				_ = ws.Close()
			}
			return
		}
		if err != nil {
			var ref *refusal
			isRef := errors.As(err, &ref)
			if !linked || (isRef && ref.fatal()) {
				if isRef {
					c.logf("refused: %s", ref.reason)
					c.status(c.withServer(proto.LinkStatus{State: proto.LinkRefusedState, Reason: ref.reason, Text: ref.text, RetryIn: ref.retryAfter}))
				} else {
					c.logf("could not reach %s: %v", c.opt.Addr, err)
					c.status(c.withServer(proto.LinkStatus{State: proto.LinkFailed, Text: unreachableText(err)}))
				}
				return
			}
			attempt++
			var after float32
			if isRef {
				after = ref.retryAfter
			}
			if !c.wait(attempt, after, "") {
				return
			}
			continue
		}
		linked, attempt = true, 0
		c.push(Event{Kind: EvAccepted, Accepted: acc, AdventureKey: c.advKey})
		c.status(c.withServer(proto.LinkStatus{State: proto.LinkLinked, PlayerID: acc.PlayerID, Name: acc.Name, Players: len(acc.Players) + 1}))
		lastNotice = c.serve(ws)
		if c.isClosed() {
			return
		}
		if lastNotice != nil && !lastNotice.Reconnect {
			c.logf("dropped by the server: %s", lastNotice.Kind)
			text := lastNotice.Text
			if text == "" {
				text = "The server closed the connection."
			}
			c.status(c.withServer(proto.LinkStatus{State: proto.LinkRefusedState, Reason: lastNotice.Kind, Text: text}))
			return
		}
		attempt = 1
		var after float32
		reason := ""
		if lastNotice != nil {
			after, reason = lastNotice.RetryAfter, lastNotice.Kind
		}
		if !c.wait(attempt, after, reason) {
			return
		}
	}
}

// wait reports "reconnecting" and sleeps the back-off of this attempt (at least
// after seconds). false when the client was closed meanwhile.
func (c *Client) wait(attempt int, after float32, reason string) bool {
	b := c.opt.Backoff
	d := b[min(attempt-1, len(b)-1)]
	d = time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
	if a := time.Duration(after * float32(time.Second)); a > d {
		d = a
	}
	name := c.serverName()
	if name == "" {
		name = c.opt.Addr
	}
	c.status(c.withServer(proto.LinkStatus{State: proto.LinkReconnecting, Reason: reason,
		Text:    "Lost the connection to " + name + " - reconnecting…",
		RetryIn: float32(d.Seconds()), Attempt: attempt}))
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-c.closed:
		return false
	}
}

func (c *Client) isClosed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

func (c *Client) serverName() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.server
}

// withServer fills in what the client knows about the server and the player.
func (c *Client) withServer(st proto.LinkStatus) proto.LinkStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	st.Addr = c.opt.Addr
	if st.ServerName == "" {
		st.ServerName = c.server
	}
	if st.ServerID == "" {
		st.ServerID = c.serverID
	}
	if st.Name == "" {
		st.Name = c.opt.Name
	}
	return st
}

func unreachableText(err error) string {
	var ref *refusal
	if errors.As(err, &ref) {
		return ref.text
	}
	return "Could not reach the server. Check the address, and that the server is running and its port is open."
}

// connect dials and runs the handshake. On success the socket is ready for serve.
func (c *Client) connect() (*websocket.Conn, *proto.LinkAccepted, error) {
	ctx, cancel := context.WithTimeout(context.Background(), proto.LinkHandshakeTimeout)
	defer cancel()
	go func() {
		select {
		case <-c.closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	d := websocket.Dialer{HandshakeTimeout: proto.LinkHandshakeTimeout, EnableCompression: true}
	ws, _, err := d.DialContext(ctx, proto.LinkURL(c.opt.Addr), nil)
	if err != nil {
		return nil, nil, err
	}
	acc, err := c.handshake(ws)
	if err != nil {
		_ = ws.Close()
		return nil, nil, err
	}
	return ws, acc, nil
}

func (c *Client) handshake(ws *websocket.Conn) (*proto.LinkAccepted, error) {
	ws.SetReadLimit(proto.LinkMaxServerMsg)
	deadline := time.Now().Add(proto.LinkHandshakeTimeout)
	_ = ws.SetReadDeadline(deadline)
	_ = ws.SetWriteDeadline(deadline)
	if err := writeMsg(ws, proto.LHello, proto.LinkHello{Protocol: proto.LinkProtocol, Build: c.opt.Build, Name: c.opt.Name}); err != nil {
		return nil, err
	}
	var ch proto.LinkChallenge
	if err := readMsg(ws, proto.LChallenge, &ch); err != nil {
		return nil, err
	}
	if ch.Protocol != proto.LinkProtocol {
		return nil, refusedWith(proto.RefuseVersion, "")
	}
	if len(ch.Nonce) != linkauth.NonceLen || !validServerID(ch.ServerID) {
		return nil, refusedWith(proto.RefuseMalformed, "")
	}
	if err := ch.KDF.Validate(); err != nil {
		return nil, refusedWith(proto.RefuseVersion, "")
	}
	c.mu.Lock()
	prevID, password := c.serverID, c.password
	key := c.key
	if key != nil && (string(c.salt) != string(ch.Salt) || c.kdf != ch.KDF) {
		key = nil
	}
	c.mu.Unlock()
	if prevID != "" && ch.ServerID != prevID {
		return nil, refusedWith(proto.RefuseVersion, "This address now runs a different world. Return to the title to join it afresh.")
	}
	ch.ServerName = clip(ch.ServerName, maxServerName)
	name := ch.ServerName
	if name == "" {
		name = "the server"
	}
	c.mu.Lock()
	c.serverID, c.server = ch.ServerID, ch.ServerName
	c.mu.Unlock()
	if key == nil {
		if password == "" {
			return nil, refusedWith(proto.RefusePassword, "The password of "+name+" has changed. Return to the title and join again.")
		}
		k, err := linkauth.Derive(password, ch.Salt, ch.KDF)
		if err != nil {
			return nil, refusedWith(proto.RefusePassword, "")
		}
		key = k
	}
	c.mu.Lock()
	if c.advKey == "" && c.opt.AdventureKey != nil {
		c.mu.Unlock()
		k := c.opt.AdventureKey(ch.ServerID)
		c.mu.Lock()
		c.advKey = k
	}
	if !proto.LinkValidAdventureKey(c.advKey) {
		c.advKey = newKey()
	}
	advKey := c.advKey
	c.mu.Unlock()
	cn, err := linkauth.NewNonce()
	if err != nil {
		return nil, err
	}
	if err := writeMsg(ws, proto.LAuth, proto.LinkAuth{ClientNonce: cn, MAC: linkauth.MAC(key, ch.Nonce, cn), AdventureKey: advKey}); err != nil {
		return nil, err
	}
	var acc proto.LinkAccepted
	if err := readMsg(ws, proto.LAccepted, &acc); err != nil {
		return nil, err
	}
	if !linkauth.VerifyProof(key, ch.Nonce, cn, acc.Proof) {
		c.logf("the server's proof did not match: treating it as a wrong password")
		return nil, refusedWith(proto.RefusePassword, "")
	}
	if acc.PlayerID == 0 || acc.ServerID != ch.ServerID {
		return nil, refusedWith(proto.RefuseMalformed, "")
	}
	acc.ServerName = clip(acc.ServerName, maxServerName)
	if acc.ServerName == "" {
		acc.ServerName = ch.ServerName
	}
	c.mu.Lock()
	c.key, c.salt, c.kdf = key, append([]byte(nil), ch.Salt...), ch.KDF
	c.password = "" // from now on only the derived key
	c.server = acc.ServerName
	c.mu.Unlock()
	return &acc, nil
}

// maxServerName is the most runes of a server's name the player is shown.
const maxServerName = 64

// clip shortens s to at most n runes.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func newKey() string {
	b, _ := linkauth.Random(16)
	return fmt.Sprintf("%x", b)
}

func validServerID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func writeMsg(ws *websocket.Conn, t string, v any) error {
	data, err := proto.Encode(t, v)
	if err != nil {
		return err
	}
	return ws.WriteMessage(websocket.TextMessage, data)
}

// readMsg reads the next handshake message: want, or refused (returned as a
// *refusal), anything else is malformed.
func readMsg(ws *websocket.Conn, want string, v any) error {
	mt, data, err := ws.ReadMessage()
	if err != nil {
		return err
	}
	if mt != websocket.TextMessage {
		return refusedWith(proto.RefuseMalformed, "")
	}
	var env proto.Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return refusedWith(proto.RefuseMalformed, "")
	}
	switch env.T {
	case want:
		if err := json.Unmarshal(env.D, v); err != nil {
			return refusedWith(proto.RefuseMalformed, "")
		}
		return nil
	case proto.LRefused:
		var r proto.LinkRefused
		_ = json.Unmarshal(env.D, &r)
		if r.Reason == "" {
			r.Reason = proto.RefuseMalformed
		}
		ref := refusedWith(r.Reason, r.Text)
		ref.retryAfter = r.RetryAfter
		return ref
	}
	return refusedWith(proto.RefuseMalformed, "")
}

// serve pumps one accepted connection until it ends. It returns the last notice
// the server sent (nil when the link simply dropped).
func (c *Client) serve(ws *websocket.Conn) *proto.LinkNotice {
	l := &link{ws: ws, out: make(chan []byte, sendQueue), stop: make(chan struct{}), wdone: make(chan struct{})}
	_ = ws.SetWriteDeadline(time.Time{})
	c.mu.Lock()
	c.cur = l
	c.mu.Unlock()
	go c.writer(l)
	notice := c.reader(l)
	c.mu.Lock()
	if c.cur == l {
		c.cur = nil
	}
	c.mu.Unlock()
	l.end()
	select {
	case <-l.wdone:
	case <-time.After(2 * time.Second):
	}
	_ = ws.Close()
	return notice
}

func (c *Client) reader(l *link) *proto.LinkNotice {
	ws := l.ws
	ws.SetReadLimit(proto.LinkMaxServerMsg)
	extend := func() { _ = ws.SetReadDeadline(time.Now().Add(proto.LinkReadTimeout)) }
	extend()
	ws.SetPingHandler(func(app string) error {
		extend()
		// A pong that cannot go out is not fatal here: the next read fails instead.
		_ = ws.WriteControl(websocket.PongMessage, []byte(app), time.Now().Add(time.Second))
		return nil
	})
	var notice *proto.LinkNotice
	for {
		mt, data, err := ws.ReadMessage()
		if err != nil {
			if notice == nil && !c.isClosed() {
				c.logf("link lost: %v", err)
			}
			return notice
		}
		extend()
		if mt != websocket.TextMessage {
			continue
		}
		c.recv.Add(1)
		c.bytesIn.Add(int64(len(data)))
		var env proto.Envelope
		if err := json.Unmarshal(data, &env); err != nil || env.T == "" {
			c.logf("unreadable message from the server (%d bytes)", len(data))
			continue
		}
		if env.T == proto.LNotice {
			var n proto.LinkNotice
			if json.Unmarshal(env.D, &n) == nil && n.Kind != proto.NoticeInfo {
				notice = &n
			}
		}
		c.push(Event{Kind: EvMessage, T: env.T, D: env.D})
	}
}

func (c *Client) writer(l *link) {
	defer close(l.wdone)
	for {
		select {
		case data := <-l.out:
			_ = l.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := l.ws.WriteMessage(websocket.TextMessage, data); err != nil {
				l.end()
				_ = l.ws.Close()
				return
			}
		case <-l.stop:
			return
		case <-c.closed:
			// Flush what is queued (the bye), then close politely.
			for {
				select {
				case data := <-l.out:
					_ = l.ws.SetWriteDeadline(time.Now().Add(time.Second))
					if l.ws.WriteMessage(websocket.TextMessage, data) != nil {
						return
					}
					continue
				default:
				}
				break
			}
			_ = l.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "bye"), time.Now().Add(time.Second))
			return
		}
	}
}
