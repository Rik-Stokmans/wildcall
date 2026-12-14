// Package worldserver is `wildcall -server`: the shared world of a multiplayer
// game (docs/contract.md "Multiplayer", MP.6). It runs the shared ecosystem (every
// bird, nest, lure and the quest singer's circuit), the clock and the weather, and a
// registry of the connected players; it relays each player's pose to the others and
// streams to each one the birds, events, nests and lures around them. It has no web
// client, no profiles, no quests and keeps no player's progress: that all stays in
// the players' own engines ("linked mode").
//
// Concurrency: one world goroutine owns the ecosystem, the clock, the lures and the
// circuits and steps them at core.TickHz. Every connection has a reader goroutine
// (client messages → the player's input slots) and a writer goroutine (its outbound
// queue → the socket). The registry of players is guarded by Server.mu.
package worldserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/env"
	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/species"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// DefaultName is the server's name when -name was never given.
const DefaultName = "Wildcall"

// Options configure a world server (the -server flags).
type Options struct {
	Listen       string  // -listen, default ":47800" (Run only)
	StateDir     string  // -state, default DefaultStateDir()
	Seed         string  // -seed: only when the state dir has no world yet
	Name         string  // -name (stored; may change between runs)
	PasswordFile string  // -password-file
	Password     string  // env WILDCALL_SERVER_PASSWORD: held in memory only, wins over -password-file and auth.json
	MaxPlayers   int     // -max-players (0 = stored or proto.LinkDefaultPlayers)
	DayLen       float32 // -daylen (0 = stored or env.DefaultDayLen)

	Stdout io.Writer                     // the WILDCALL_SERVER_* lines (default os.Stdout)
	Logf   func(string, ...any)          // diagnostics (default: none)
	Now    func() time.Time              // the password guard's clock (tests; default time.Now)
	Worlds func(int64) *world.World      // world generation (tests may cache; default world.New)
	OnTick func(tick uint32, ms float64) // called after every world tick (measurements)
}

// Server is a running world server.
type Server struct {
	opt   Options
	dir   string
	cfg   serverConfig
	logf  func(string, ...any)
	guard *guard

	world    *world.World
	sim      *eco.Sim
	nSpecies int
	clock    *env.Clock
	probe    []float32

	envPassword bool // the password came from WILDCALL_SERVER_PASSWORD: auth.json is ignored

	authMu    sync.Mutex
	verifier  linkauth.Verifier
	authStamp authStamp

	mu        sync.Mutex // the registry
	players   map[uint32]*player
	byKey     map[string]uint32
	nextID    uint32
	pending   int
	pendingIP map[string]int
	closing   bool
	snapTick  uint32
	snapEnv   proto.EnvMsg

	// World goroutine only (see world.go).
	w worldLoop

	idle  time.Duration // proto.LinkIdleTimeout (tests shorten it)
	calls chan func()   // run on the world goroutine at the start of a tick (inWorld)

	wire    atomic.Int64 // bytes handed to all sockets
	started time.Time
	httpSrv *http.Server
	ln      net.Listener
	cancel  context.CancelFunc
	done    chan struct{}
	conns   sync.WaitGroup
}

// New opens the state dir (creating the world on first start), sets up the
// password and builds the world. It does not listen yet (Start).
func New(opt Options) (*Server, error) {
	if opt.Logf == nil {
		opt.Logf = func(string, ...any) {}
	}
	if opt.Stdout == nil {
		opt.Stdout = os.Stdout
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Worlds == nil {
		opt.Worlds = world.New
	}
	if opt.DayLen != 0 && (opt.DayLen < proto.LinkDayLenMin || opt.DayLen > proto.LinkDayLenMax) {
		return nil, fmt.Errorf("-daylen must be %d..%d seconds (or 0 for the default)", proto.LinkDayLenMin, proto.LinkDayLenMax)
	}
	if opt.MaxPlayers < 0 || opt.MaxPlayers > proto.LinkMaxPlayers {
		return nil, fmt.Errorf("-max-players must be 1..%d", proto.LinkMaxPlayers)
	}
	dir := opt.StateDir
	if dir == "" {
		d, err := DefaultStateDir()
		if err != nil {
			return nil, err
		}
		dir = d
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Server{
		opt: opt, dir: dir, logf: opt.Logf, guard: newGuard(opt.Now),
		players: map[uint32]*player{}, byKey: map[string]uint32{}, pendingIP: map[string]int{},
		done: make(chan struct{}), idle: proto.LinkIdleTimeout, calls: make(chan func(), 16),
	}
	now := time.Now()
	cfg, err := loadConfig(dir, opt, now, s.logf)
	if err != nil {
		return nil, err
	}
	s.cfg = cfg
	var (
		v         linkauth.Verifier
		generated string
	)
	if opt.Password != "" {
		// The password comes from the environment: derive the verifier in memory and
		// never write it (or the password) to the state dir.
		pw := strings.TrimSpace(opt.Password)
		if err := linkauth.CheckPassword(pw); err != nil {
			return nil, fmt.Errorf("WILDCALL_SERVER_PASSWORD: the password must be %d to %d characters", linkauth.MinPassword, linkauth.MaxPassword)
		}
		v, err = linkauth.NewVerifier(pw)
		if err != nil {
			return nil, err
		}
		s.envPassword = true
		s.logf("password taken from the environment (WILDCALL_SERVER_PASSWORD)")
	} else if v, generated, err = setupPassword(dir, opt.PasswordFile, now, s.logf); err != nil {
		return nil, err
	}
	s.verifier, s.authStamp = v, statAuth(dir)

	s.world = opt.Worlds(cfg.Seed)
	// players far apart each keep their own patch of terrain busy (integration fix:
	// the single-player caches thrashed with 8 spread-out players, ~10% of a core)
	s.world.ScaleCaches(cfg.MaxPlayers)
	for _, pt := range proto.LinkProbePoints {
		s.probe = append(s.probe, s.world.HeightAt(pt[0], pt[1]))
	}
	sp := species.All()
	s.nSpecies = len(sp)
	s.sim = eco.New(s.world, sp, cfg.Seed)
	s.clock = env.New(cfg.Seed, cfg.DayLen)
	var ws worldState
	ok, err := readJSON(filepath.Join(dir, worldFile), &ws)
	if err != nil {
		s.logf("world.json: %v; starting the clock afresh", err)
		ok = false
	}
	s.w.init()
	if ok && ws.Version == stateVersion {
		s.clock.Restore(ws.Clock)
		s.clock.SetDayLen(cfg.DayLen)
		s.w.tick = ws.Tick
	}
	// Populate the ecosystem around home (the first step activates every cell).
	s.sim.StepShared(0.001, s.clock.Env(), nil)
	if ok {
		for _, l := range ws.Lures {
			s.restoreLure(l)
		}
	}
	s.snapTick, s.snapEnv = s.w.tick, s.envMsg()
	e := s.clock.Env()
	s.logf("world server build %s (link protocol %d): world %q (%d), day %d %02d:%02d %s, %d birds, state dir %s",
		proto.BuildInfo(), proto.LinkProtocol, cfg.SeedText, cfg.Seed, e.Day, int(e.Time), int((e.Time-float32(int(e.Time)))*60),
		e.Season, s.sim.Count(), dir)
	if generated != "" {
		fmt.Fprintln(opt.Stdout, "WILDCALL_SERVER_PASSWORD "+generated)
	}
	return s, nil
}

// ServerID is this server's id (server.json).
func (s *Server) ServerID() string { return s.cfg.ServerID }

// Seed is the world's seed.
func (s *Server) Seed() int64 { return s.cfg.Seed }

// StateDir is where the server keeps its state.
func (s *Server) StateDir() string { return s.dir }

// Start serves the link on ln and starts the world loop.
func (s *Server) Start(ln net.Listener) {
	s.ln = ln
	s.started = time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go s.loop(ctx)
	mux := http.NewServeMux()
	mux.HandleFunc(proto.LinkPath, s.serveLink)
	mux.HandleFunc("/healthz", s.serveHealth)
	s.httpSrv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	go func() {
		if err := s.httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logf("serve: %v", err)
		}
	}()
	fmt.Fprintln(s.opt.Stdout, "WILDCALL_SERVER_LISTENING "+ln.Addr().String())
	s.logf("listening on %s (only %s; max %d players, name %q, server id %s)", ln.Addr(), proto.LinkPath, s.cfg.MaxPlayers, s.cfg.Name, s.cfg.ServerID)
}

// Addr is the listening address.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Shutdown tells every player the server is stopping, closes the connections,
// stops the world and writes world.json.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return nil
	}
	s.closing = true
	list := s.sortedLocked()
	s.mu.Unlock()
	s.logf("shutting down: %d player(s) connected", len(list))
	note := proto.LinkNotice{Kind: proto.NoticeShutdown, Text: "The server is shutting down. It may be back soon.", Reconnect: true, RetryAfter: 10}
	for _, p := range list {
		s.drop(p, "lost", &note)
	}
	if s.httpSrv != nil {
		_ = s.httpSrv.Shutdown(ctx)
	}
	var err error
	if s.cancel != nil {
		s.cancel() // the world loop writes world.json as it stops
		select {
		case <-s.done:
		case <-ctx.Done():
			err = ctx.Err()
		}
	} else if err = s.saveWorld(); err != nil {
		s.logf("world.json: %v", err)
	}
	// Let the writers flush their notices.
	waited := make(chan struct{})
	go func() { s.conns.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-ctx.Done():
	}
	if err == nil {
		s.logf("world saved; bye")
	}
	return err
}

// Run is `wildcall -server`: it serves until ctx ends, then shuts down.
func Run(ctx context.Context, opt Options) error {
	s, err := New(opt)
	if err != nil {
		return err
	}
	addr := opt.Listen
	if addr == "" {
		addr = ":" + strconv.Itoa(proto.LinkDefaultPort)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.Start(ln)
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.Shutdown(sctx)
}

// ---------------------------------------------------------------------------
// The handshake

var upgrader = websocket.Upgrader{
	ReadBufferSize:    4096,
	WriteBufferSize:   16384,
	EnableCompression: true,
	// No Origin check: the password is the gate (MP.2).
	CheckOrigin: func(*http.Request) bool { return true },
}

// remoteIP is the address of the player, for the password back-off and the logs.
// Behind a reverse proxy or a Cloudflare Tunnel the TCP peer is the proxy on this
// machine (loopback or private): then the proxy's own header names the player
// (CF-Connecting-IP, else the last X-Forwarded-For entry the proxy added). A peer
// that is not local is never trusted for these headers, so they cannot be spoofed
// from outside.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		if v := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); net.ParseIP(v) != nil {
			return net.ParseIP(v).String()
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if v := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(v) != nil {
				return net.ParseIP(v).String()
			}
		}
	}
	return host
}

// serveHealth is GET /healthz for monitoring (and the tunnel's health check). It
// reveals no player names or secrets.
func (s *Server) serveHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	closing, n := s.closing, len(s.players)
	s.mu.Unlock()
	status, code := "ok", http.StatusOK
	if closing {
		status, code = "shutting-down", http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": status, "players": n, "maxPlayers": s.cfg.MaxPlayers,
		"build": proto.BuildInfo(), "linkProtocol": proto.LinkProtocol,
		"uptimeSeconds": int(time.Since(s.started).Seconds()),
	})
}

// serveLink upgrades a connection and runs it to the end.
func (s *Server) serveLink(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != proto.LinkPath {
		http.NotFound(w, r)
		return
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // the upgrader has answered
	}
	s.conns.Add(1)
	defer s.conns.Done()
	ip := remoteIP(r)
	defer func() {
		if rec := recover(); rec != nil {
			s.logf("panic in a handshake from %s: %v", ip, rec)
			ws.Close()
		}
	}()
	if !s.acquire(ip) {
		s.refuse(ws, ip, proto.RefuseBusy, 2)
		return
	}
	p, ok := s.handshake(ws, ip)
	s.release(ip)
	if !ok {
		return
	}
	go p.writer(&s.wire)
	err = s.reader(p)
	switch {
	case errors.Is(err, errBye):
		s.drop(p, "left", nil)
	case errors.Is(err, errLimit):
		s.logf("dropping id=%d name=%q: message limits", p.id, p.name)
		s.drop(p, "lost", &proto.LinkNotice{Kind: proto.NoticeLimit, Text: "The connection sent too much at once and was closed.", Reconnect: true, RetryAfter: 2})
	case errors.Is(err, errIdle):
		s.logf("dropping id=%d name=%q: idle", p.id, p.name)
		s.drop(p, "lost", &proto.LinkNotice{Kind: proto.NoticeIdle, Text: "Nothing was heard from your game for a while.", Reconnect: true})
	default:
		s.drop(p, "lost", nil)
	}
	<-p.gone
}

func (s *Server) acquire(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending >= proto.LinkMaxPending || s.pendingIP[ip] >= proto.LinkMaxPendingPerIP {
		return false
	}
	s.pending++
	s.pendingIP[ip]++
	return true
}

func (s *Server) release(ip string) {
	s.mu.Lock()
	s.pending--
	if s.pendingIP[ip]--; s.pendingIP[ip] <= 0 {
		delete(s.pendingIP, ip)
	}
	s.mu.Unlock()
}

// refuse sends refused and closes.
func (s *Server) refuse(ws *websocket.Conn, ip, reason string, retry float32) {
	s.logf("refused %s: %s", ip, reason)
	data, _ := proto.Encode(proto.LRefused, proto.LinkRefused{Reason: reason, Text: proto.LinkRefusalText[reason], RetryAfter: retry})
	_ = ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_ = ws.WriteMessage(websocket.TextMessage, data)
	_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, reason), time.Now().Add(time.Second))
	ws.Close()
}

// readHandshake reads one handshake message of type t into v.
func readHandshake(ws *websocket.Conn, t string, v any) bool {
	mt, data, err := readLimited(ws, proto.LinkMaxHandshakeMsg)
	if err != nil || mt != websocket.TextMessage {
		return false
	}
	var env proto.Envelope
	if json.Unmarshal(data, &env) != nil || env.T != t {
		return false
	}
	return json.Unmarshal(env.D, v) == nil
}

func secs(d time.Duration) float32 {
	v := float32(d.Seconds())
	if v < 1 {
		v = 1
	}
	return float32(int(v + 0.999))
}

// handshake runs hello → challenge → auth → accepted. It returns the registered
// player, or false after refusing.
func (s *Server) handshake(ws *websocket.Conn, ip string) (*player, bool) {
	deadline := time.Now().Add(proto.LinkHandshakeTimeout)
	_ = ws.SetReadDeadline(deadline)
	_ = ws.SetWriteDeadline(deadline)
	ws.SetReadLimit(proto.LinkMaxHandshakeMsg)

	var hello proto.LinkHello
	if !readHandshake(ws, proto.LHello, &hello) {
		s.refuse(ws, ip, proto.RefuseMalformed, 0)
		return nil, false
	}
	if hello.Protocol != proto.LinkProtocol {
		s.logf("refused %s: link protocol %d, this server speaks %d (build %q)", ip, hello.Protocol, proto.LinkProtocol, truncate(hello.Build, 64))
		s.refuse(ws, ip, proto.RefuseVersion, 0)
		return nil, false
	}
	ok, wait, _, unblocked := s.guard.check(ip)
	if unblocked {
		s.logf("unblocked %s: its 15-minute block ran out", ip)
	}
	if !ok {
		s.refuse(ws, ip, proto.RefuseBlocked, secs(wait))
		return nil, false
	}
	s.mu.Lock()
	closing, full := s.closing, len(s.players) >= s.cfg.MaxPlayers
	s.mu.Unlock()
	if closing {
		s.refuse(ws, ip, proto.RefuseShutdown, 10)
		return nil, false
	}
	if full {
		// A full server still lets a player back in who replaces their own
		// connection; that is only known after auth, so check again there.
		s.refuse(ws, ip, proto.RefuseFull, 30)
		return nil, false
	}
	name, ok := proto.LinkCleanName(hello.Name)
	if !ok {
		s.refuse(ws, ip, proto.RefuseName, 0)
		return nil, false
	}

	v := s.currentVerifier()
	nonce, err := linkauth.NewNonce()
	if err != nil {
		s.refuse(ws, ip, proto.RefuseBusy, 2)
		return nil, false
	}
	ch, _ := proto.Encode(proto.LChallenge, proto.LinkChallenge{
		Protocol: proto.LinkProtocol, Nonce: nonce, Salt: v.Salt, KDF: v.KDF,
		ServerName: s.cfg.Name, ServerID: s.cfg.ServerID,
	})
	if ws.WriteMessage(websocket.TextMessage, ch) != nil {
		ws.Close()
		return nil, false
	}
	var auth proto.LinkAuth
	if !readHandshake(ws, proto.LAuth, &auth) || len(auth.ClientNonce) != linkauth.NonceLen ||
		len(auth.MAC) != linkauth.MACLen || !proto.LinkValidAdventureKey(auth.AdventureKey) {
		s.refuse(ws, ip, proto.RefuseMalformed, 0)
		return nil, false
	}
	if !v.Check(nonce, auth.ClientNonce, auth.MAC) {
		wait, blocked := s.guard.fail(ip)
		if blocked {
			s.logf("wrong password from %s (name %q): blocked for %v", ip, name, wait)
		} else {
			s.logf("wrong password from %s (name %q): next attempt in %v", ip, name, wait)
		}
		s.refuse(ws, ip, proto.RefusePassword, secs(wait))
		return nil, false
	}
	s.guard.ok(ip)

	p := &player{key: auth.AdventureKey, ip: ip, ws: ws, out: newOutQueue(), at: time.Now(), gone: make(chan struct{})}
	if reason := s.register(p, name, nonce, auth.ClientNonce, v.Key); reason != "" {
		s.refuse(ws, ip, reason, 30)
		return nil, false
	}
	_ = ws.SetReadDeadline(time.Time{})
	_ = ws.SetWriteDeadline(time.Time{})
	return p, true
}

func (s *Server) currentVerifier() linkauth.Verifier {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.envPassword {
		return s.verifier
	}
	if st := statAuth(s.dir); st != s.authStamp && !st.mod.IsZero() {
		v, ok, err := readVerifier(s.dir)
		switch {
		case err != nil:
			s.logf("auth.json changed but cannot be read (%v); keeping the old password", err)
		case ok:
			s.verifier = v
			s.logf("the password was changed (auth.json reloaded)")
		}
		s.authStamp = st
	}
	return s.verifier
}

// uniqueName makes name unique among the connected players (other than skip).
func (s *Server) uniqueNameLocked(name string, skip uint32) string {
	taken := func(n string) bool {
		for id, p := range s.players {
			if id != skip && strings.EqualFold(p.name, n) {
				return true
			}
		}
		return false
	}
	if !taken(name) {
		return name
	}
	for k := 2; ; k++ {
		suf := " " + strconv.Itoa(k)
		base := []rune(name)
		if max := proto.LinkMaxName - len(suf); len(base) > max {
			base = base[:max]
		}
		if n := string(base) + suf; !taken(n) {
			return n
		}
	}
}

// register adds an authenticated player (or replaces the connection of the same
// adventure) and queues accepted. reason is a refusal code when it cannot.
func (s *Server) register(p *player, name string, nonce, clientNonce, key []byte) string {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return proto.RefuseShutdown
	}
	var old *player
	if id, ok := s.byKey[p.key]; ok {
		old = s.players[id]
		p.id = id
	}
	if old == nil && len(s.players) >= s.cfg.MaxPlayers {
		s.mu.Unlock()
		return proto.RefuseFull
	}
	if p.id == 0 {
		s.nextID++
		p.id = s.nextID
		s.byKey[p.key] = p.id
	}
	p.name = s.uniqueNameLocked(name, p.id)
	others := make([]proto.LinkPlayerInfo, 0, len(s.players))
	for _, q := range s.sortedLocked() {
		if q.id != p.id {
			others = append(others, proto.LinkPlayerInfo{ID: q.id, Name: q.name})
		}
	}
	acc := proto.LinkAccepted{
		PlayerID: p.id, Name: p.name, ServerID: s.cfg.ServerID, ServerName: s.cfg.Name, Build: proto.BuildInfo(),
		Seed: s.cfg.Seed, SeedText: s.cfg.SeedText, Tick: s.snapTick, TickHz: core.TickHz, Env: s.snapEnv,
		Players: others, MaxPlayers: s.cfg.MaxPlayers, InterestRadius: proto.LinkInterestR,
		Probe: s.probe, Proof: linkauth.Proof(key, nonce, clientNonce),
	}
	p.send(proto.LAccepted, acc)
	s.players[p.id] = p
	n := len(s.players)
	if old == nil || old.name != p.name {
		for _, q := range s.players {
			if q.id != p.id {
				q.send(proto.LJoined, proto.LinkPlayerInfo{ID: p.id, Name: p.name})
			}
		}
	}
	s.mu.Unlock()
	if old != nil {
		s.logf("replaced id=%d name=%q ip=%s (the same adventure connected again from %s)", p.id, old.name, old.ip, p.ip)
		old.dropOnce.Do(func() {
			old.out.close(mustEncode(proto.LNotice, proto.LinkNotice{Kind: proto.NoticeReplaced,
				Text: "You joined this server again from somewhere else, so this connection was closed."}))
		})
	}
	s.logf("join id=%d name=%q ip=%s players=%d", p.id, p.name, p.ip, n)
	return ""
}

func mustEncode(t string, payload any) []byte {
	data, err := proto.Encode(t, payload)
	if err != nil {
		panic(err)
	}
	return data
}

// drop removes a player (once) and closes its connection after an optional
// notice. reason is the "left" reason the others are told.
func (s *Server) drop(p *player, reason string, note *proto.LinkNotice) {
	p.dropOnce.Do(func() {
		s.mu.Lock()
		registered := s.players[p.id] == p
		if registered {
			delete(s.players, p.id)
			for _, q := range s.players {
				q.send(proto.LLeft, proto.LinkLeft{ID: p.id, Name: p.name, Reason: reason})
			}
		}
		n := len(s.players)
		s.mu.Unlock()
		var last []byte
		if note != nil {
			last = mustEncode(proto.LNotice, *note)
		}
		p.out.close(last)
		if registered {
			s.logf("leave id=%d name=%q ip=%s reason=%s after %v players=%d", p.id, p.name, p.ip, reason,
				time.Since(p.at).Round(time.Second), n)
		}
	})
	// Make sure the socket goes even if the writer is stuck.
	time.AfterFunc(closeGrace+writeTimeout, func() { p.ws.Close(); p.finish() })
}

// sortedLocked lists the connected players by id (the caller holds mu).
func (s *Server) sortedLocked() []*player {
	list := make([]*player, 0, len(s.players))
	for _, p := range s.players {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
	return list
}

// Players lists the connected players' ids and names (tests, status).
func (s *Server) Players() []proto.LinkPlayerInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []proto.LinkPlayerInfo
	for _, p := range s.sortedLocked() {
		out = append(out, proto.LinkPlayerInfo{ID: p.id, Name: p.name})
	}
	return out
}
