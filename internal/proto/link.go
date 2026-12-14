package proto

// The link (docs/contract.md "Multiplayer (world server and linked mode)").
//
// Two conversations are defined here:
//
//  1. THE LINK: a player's own local engine ("the linked engine") ↔ the world server
//     (`wildcall -server`), one WebSocket per player at ws://<host>:<port>/link. The
//     server runs the shared ecosystem, the clock and the weather; everything else
//     (terrain, perception, quests, progress, saves) stays in the linked engine.
//     Constants and types are prefixed Link*/L*.
//  2. Additions to the local engine ↔ web client protocol for the join flow, the
//     connection status and the other players (CLink, CUnlink, SLink, SPlayers,
//     SPlayerEvent, Welcome.Linked).
//
// Every message of the link is a JSON envelope {"t": <type>, "d": <payload>}, the same
// Envelope as the client protocol, in text frames; there are no binary frames. Both
// ends enable permessage-deflate (gorilla: Upgrader/Dialer EnableCompression).
//
// Handshake (the server speaks only after hello; any other order is "malformed"):
//
//	client → server  hello      LinkHello
//	server → client  challenge  LinkChallenge        (or refused)
//	client → server  auth       LinkAuth             (MAC by internal/linkauth)
//	server → client  accepted   LinkAccepted         (or refused, then close)
//
// After accepted, the client sends obs / lure / seedAsk / circuit / bye and the
// server sends env / events / birds / nests / lures / players / joined / left /
// lureAck / seedInfo / circuitId / notice. Within one server tick the order is:
// events, then birds (so a bird an event names is in the cache when the event is
// handled), then players; env, nests and lures follow when due.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
)

// LinkProtocol is the link's version. Bump it on ANY change to the link messages,
// to world generation (both ends must build the same world from a seed), or to the
// meaning of a bird/event field. A hello with another version is refused ("version").
const LinkProtocol = 1

// Network.
const (
	LinkPath        = "/link" // the only HTTP path the world server answers (WebSocket upgrade)
	LinkDefaultPort = 47800   // -listen default ":47800"; the port the host forwards
)

// Limits. The server enforces every one; the client honours them.
const (
	LinkMaxHandshakeMsg = 2 << 10 // bytes: read limit before accepted (hello, auth)
	LinkMaxClientMsg    = 8 << 10 // bytes: read limit for one client → server message after accepted
	LinkMaxServerMsg    = 2 << 20 // bytes: the linked engine's read limit for one server message
	LinkMaxName         = 24      // runes in a player name (LinkCleanName)
	LinkDefaultPlayers  = 8       // -max-players default
	LinkMaxPlayers      = core.MaxObservers
	LinkMaxPending      = 16      // handshakes in progress at once, server-wide (more → refused "busy")
	LinkMaxPendingPerIP = 4       // handshakes in progress at once from one IP
	LinkClientRate      = 30      // client → server messages per second, sustained (token bucket)
	LinkClientBurst     = 60      // ... bucket size; empty bucket → notice "limit" and close
	LinkObsHz           = 10      // obs: at most this often
	LinkObsMinHz        = 1       // obs: at least this often (it is also the keep-alive)
	LinkLureGap         = 2.0     // s: at least this between two lure actions of one player
	LinkMaxLuresEach    = 6       // live lures one player may own (seed); the oldest is not replaced: refused
	LinkMaxFeeders      = 4       // permanent feeders server-wide (deduplicated by position)
	LinkFeederSame      = 1.0     // m: a feeder within this of an existing one IS that one
	LinkMaxSeedTTL      = 900     // s: longest life a seed lure may ask for
	LinkMaxLureRadius   = 100     // m
	LinkLureReach       = 60      // m: seed is scattered within this of the player's last obs (feeders exempt)
	LinkSeedAskHz       = 2       // seedAsk: at most this often
	LinkMaxCircuitsEach = 2       // circuit keys one player may hold
	LinkMaxCircuits     = 8       // circuits server-wide
	LinkMaxPosts        = 4       // posts in one circuit
	LinkPostSpread      = 30      // m: posts of one circuit lie within this of their centre
	LinkWorldBound      = 1 << 20 // m: |x|, |z| of any position a client sends must be below this
	LinkAdventureKeyMin = 16      // hex characters
	LinkAdventureKeyMax = 64      //
	LinkDayLenMin       = 60      // s: the server's -daylen bounds
	LinkDayLenMax       = 86400 * 7
)

// Timing.
const (
	LinkHandshakeTimeout = 10 * time.Second // hello → accepted must finish within this
	LinkIdleTimeout      = 30 * time.Second // no message from a client for this long → dropped (notice "idle")
	LinkPingEvery        = 15 * time.Second // server WebSocket pings; the client answers with pongs
	LinkReadTimeout      = 45 * time.Second // the linked engine treats this much silence as a lost link
	LinkSaveEvery        = 60 * time.Second // the server writes world.json at least this often
)

// Interest: what one player is sent (all distances from the player's eye, horizontal
// for birds/nests/lures, 3D for events as the local engine measures them).
const (
	LinkInterestR = 400 // m: birds kept in the player's cache; flush/land/arrive events
	LinkNearR     = 260 // m: birds inside this get rows at 10 Hz; outside, at most every LinkFarEvery ticks
	LinkFarEvery  = 5   // ticks
	LinkKeyEvery  = 20  // ticks between key frames of the bird stream (2 s)
	LinkCallR     = 400 // m: call events
	LinkMoveR     = 60  // m: EvMove events (eco's moveCueRadius)
	LinkNestR     = 300 // m: nests
	LinkLureR     = 500 // m: lures
	LinkNestEvery = 1.0 // s: nests re-checked; sent on change and at least every LinkNestBeat
	LinkNestBeat  = 10  // s
	LinkLureEvery = 1.0 // s: lures re-checked; sent on change and at least every LinkLureBeat
	LinkLureBeat  = 5   // s
	LinkEnvEvery  = 1.0 // s: env, and at once on a weather or season change
	LinkPlayersHz = 10  // players snapshots per second (only when some other player is connected)
)

// LinkEventRange is how far from a player's eye an event of this kind is sent to
// that player (0 = never sent).
func LinkEventRange(k core.EcoEventKind) float32 {
	switch k {
	case core.EvCall:
		return LinkCallR
	case core.EvMove:
		return LinkMoveR
	case core.EvFlush, core.EvLand, core.EvArrive:
		return LinkInterestR
	}
	return 0
}

// LinkProbePoints are where the server samples its terrain height for
// LinkAccepted.Probe; the linked engine compares its own world.HeightAt there and
// refuses to play a world that differs by more than LinkProbeTol (another build).
var LinkProbePoints = [...][2]float32{{0, 0}, {137, -251}, {-733, 419}, {1609, 1597}, {-2203, -1811}}

// LinkProbeTol is the largest height difference (m) at a probe point that still
// counts as the same world.
const LinkProbeTol = 0.01

// Message types. Handshake.
const (
	LHello     = "hello"     // client → server  LinkHello
	LChallenge = "challenge" // server → client  LinkChallenge
	LAuth      = "auth"      // client → server  LinkAuth
	LAccepted  = "accepted"  // server → client  LinkAccepted
	LRefused   = "refused"   // server → client  LinkRefused; the server closes after it
)

// Message types. Client → server after accepted.
const (
	LObs     = "obs"     // LinkObs: the player as an observer, LinkObsMinHz..LinkObsHz
	LLure    = "lure"    // LinkLure: scatter seed / put up a feeder → lureAck
	LSeedAsk = "seedAsk" // LinkSeedAsk: what would seed bring here? → seedInfo
	LCircuit = "circuit" // LinkCircuit: hold / let go of a circuit resident (the quest singer) → circuitId
	LBye     = "bye"     // LinkBye: leaving on purpose; the server closes
)

// Message types. Server → client after accepted.
const (
	LEnv       = "env"       // EnvMsg (the client protocol's own; Paused never set)
	LEvents    = "events"    // LinkEvents: the tick's eco events near this player (only when there are any)
	LBirds     = "birds"     // LinkBirds: bird stream, every tick (10 Hz)
	LNests     = "nests"     // LinkNests: nests near the player
	LLures     = "lures"     // LinkLures: lures near the player
	LPlayers   = "players"   // LinkPlayers: the other players, 10 Hz
	LJoined    = "joined"    // LinkPlayerInfo: a player joined
	LLeft      = "left"      // LinkLeft: a player left
	LLureAck   = "lureAck"   // LinkLureAck
	LSeedInfo  = "seedInfo"  // LinkSeedInfo
	LCircuitID = "circuitId" // LinkCircuitID
	LNotice    = "notice"    // LinkNotice: the server is going away / dropping this connection / a note
)

// ---------------------------------------------------------------------------
// Handshake

// LinkHello opens the conversation.
type LinkHello struct {
	Protocol int    `json:"protocol"` // LinkProtocol
	Build    string `json:"build"`    // BuildInfo() of the linked engine (logged; not compared)
	Name     string `json:"name"`     // the player's name as typed (the server cleans it: LinkCleanName)
}

// LinkChallenge carries what the client needs to prove it knows the password.
// []byte fields are base64 (standard, padded) in JSON.
type LinkChallenge struct {
	Protocol   int             `json:"protocol"`   // the server's LinkProtocol
	Nonce      []byte          `json:"nonce"`      // linkauth.NonceLen fresh random bytes
	Salt       []byte          `json:"salt"`       // linkauth.SaltLen, fixed per server (auth.json)
	KDF        linkauth.Params `json:"kdf"`        // {alg: "pbkdf2-sha256", iter, len: 32}; the client refuses params outside linkauth.Params.Validate
	ServerName string          `json:"serverName"` // shown to the player ("Rik's valley")
	ServerID   string          `json:"serverId"`   // 16 lowercase hex, fixed per state dir: keys the player's local adventure
}

// LinkAuth answers the challenge.
type LinkAuth struct {
	ClientNonce []byte `json:"clientNonce"` // linkauth.NonceLen fresh random bytes
	MAC         []byte `json:"mac"`         // linkauth.MAC(Derive(password, salt, kdf), nonce, clientNonce)
	// AdventureKey identifies the player's local adventure on this server (random hex,
	// LinkAdventureKeyMin..Max characters, kept in that adventure's save). A new
	// connection with the key of a connected player replaces that connection (the old
	// one gets notice "replaced") and keeps its player id.
	AdventureKey string `json:"adventureKey"`
}

// LinkAccepted welcomes a player into the shared world.
type LinkAccepted struct {
	PlayerID   uint32 `json:"playerId"` // >= 1; this player's Observer.ID; stable for an AdventureKey while the server runs
	Name       string `json:"name"`     // the name as the others see it (cleaned, made unique: "Sam 2")
	ServerID   string `json:"serverId"`
	ServerName string `json:"serverName"`
	Build      string `json:"build"` // the server's BuildInfo()
	Seed       int64  `json:"seed"`  // the world: the linked engine builds world.New(Seed)
	SeedText   string `json:"seedText"`
	Tick       uint32 `json:"tick"`   // the server's tick counter now
	TickHz     int    `json:"tickHz"` // core.TickHz
	Env        EnvMsg `json:"env"`    // the world's time, season and weather now
	// Players are the other players already connected.
	Players        []LinkPlayerInfo `json:"players"`
	MaxPlayers     int              `json:"maxPlayers"`
	InterestRadius float32          `json:"interestRadius"` // LinkInterestR
	// Probe: the server's terrain height at LinkProbePoints, in that order.
	Probe []float32 `json:"probe"`
	// Proof = linkauth.Proof(key, nonce, clientNonce): the server knew the password.
	// The linked engine checks it and treats a mismatch as refused "password".
	Proof []byte `json:"proof"`
}

// Refusal reason codes (LinkRefused.Reason).
const (
	RefuseVersion   = "version"   // LinkHello.Protocol differs
	RefusePassword  = "password"  // wrong MAC (no hint which part was wrong)
	RefuseFull      = "full"      // max players connected
	RefuseBlocked   = "blocked"   // too many wrong passwords from this IP: RetryAfter says how long
	RefuseBusy      = "busy"      // too many handshakes in progress (server-wide or from this IP)
	RefuseName      = "name"      // the name is empty after cleaning
	RefuseMalformed = "malformed" // bad JSON, wrong order, wrong sizes, timeout
	RefuseShutdown  = "shutdown"  // the server is stopping
)

// LinkRefusalText is the sentence the server sends for each reason (the client
// shows LinkRefused.Text, or this when Text is empty).
var LinkRefusalText = map[string]string{
	RefuseVersion:   "This server runs a different version of Wildcall. Update both to the same version.",
	RefusePassword:  "Onjuist wachtwoord.",
	RefuseFull:      "The server is full. Try again a little later.",
	RefuseBlocked:   "Too many wrong passwords. Wait a while before trying again.",
	RefuseBusy:      "The server is busy. Try again in a moment.",
	RefuseName:      "Choose a name to play with.",
	RefuseMalformed: "The server did not understand this game.",
	RefuseShutdown:  "The server is shutting down.",
}

// LinkRefused ends a handshake (the server closes the socket right after it).
type LinkRefused struct {
	Reason     string  `json:"reason"`               // Refuse* code
	Text       string  `json:"text"`                 // one calm sentence for the player
	RetryAfter float32 `json:"retryAfter,omitempty"` // s before another attempt can succeed (blocked, busy, full, password back-off)
}

// ---------------------------------------------------------------------------
// Client → server

// LinkObs is the player as an observer of the shared ecosystem: exactly the
// core.Observer the local engine would have passed to its own Step (stats, camp,
// hide and noise already folded in), plus what other players need to draw them.
// The server clamps every number (see docs/contract.md) and keeps the latest; Noise
// is the maximum over the obs received since its last step (a burst is never lost).
type LinkObs struct {
	// Present is false while the player is not in the world (title screen, loading):
	// they then frighten nothing and are not drawn.
	Present bool    `json:"present"`
	X       float32 `json:"x"` // eye position (Observer.Pos)
	Y       float32 `json:"y"`
	Z       float32 `json:"z"`
	FY      float32 `json:"fy"` // feet height (for drawing; X/Z are the same)
	VX      float32 `json:"vx"` // Observer.Vel
	VY      float32 `json:"vy"`
	VZ      float32 `json:"vz"`
	Speed   float32 `json:"speed"`
	Move    string  `json:"move"` // Observer.Move: still|crouch|crawl|walk|run|sprint|""
	Crouch  bool    `json:"crouch,omitempty"`
	Sit     bool    `json:"sit,omitempty"`
	Prone   bool    `json:"prone,omitempty"`
	Still   float32 `json:"still"`           // s motionless
	Noise   float32 `json:"noise,omitempty"` // 0..1
	// Multipliers from the player's own stats (core.Observer).
	Stealth     float32 `json:"stealth"`
	CrouchBonus float32 `json:"crouchBonus"`
	Settle      float32 `json:"settle"`
	Familiarity float32 `json:"familiarity"`
	// For drawing.
	Yaw    float32 `json:"yaw"`
	Pitch  float32 `json:"pitch"`
	Tool   string  `json:"tool"` // none|binoculars|camera|recorder
	Raised bool    `json:"raised,omitempty"`
}

// Clamp ranges for LinkObs numbers (the server applies them; out-of-range values
// are clamped, NaN/Inf make the obs malformed and it is ignored).
const (
	LinkStealthMin, LinkStealthMax         = 0.1, 2
	LinkCrouchBonusMin, LinkCrouchBonusMax = 0.2, 1.5
	LinkSettleMin, LinkSettleMax           = 0.25, 6
	LinkFamiliarMin, LinkFamiliarMax       = 0.25, 6
	LinkSpeedMax                           = 12 // m/s
)

// Observer converts an obs (already clamped) into the shared ecosystem's observer.
func (o LinkObs) Observer(id uint32) core.Observer {
	return core.Observer{
		ID: id, Present: o.Present,
		Pos: core.V(o.X, o.Y, o.Z), Vel: core.V(o.VX, o.VY, o.VZ), Speed: o.Speed, Move: o.Move,
		Crouch: o.Crouch, Sitting: o.Sit, Prone: o.Prone, Still: o.Still, Noise: o.Noise,
		Stealth: o.Stealth, CrouchBonus: o.CrouchBonus, Settle: o.Settle, Familiarity: o.Familiarity,
	}
}

// Clamp makes an obs safe to use: false when it carries a NaN/Inf or a position
// outside LinkWorldBound (ignore it); otherwise every number is clamped in place
// and unknown words become "".
func (o *LinkObs) Clamp() bool {
	for _, v := range [...]float32{o.X, o.Y, o.Z, o.FY, o.VX, o.VY, o.VZ, o.Speed, o.Still, o.Noise,
		o.Stealth, o.CrouchBonus, o.Settle, o.Familiarity, o.Yaw, o.Pitch} {
		if f := float64(v); math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	if abs32(o.X) >= LinkWorldBound || abs32(o.Z) >= LinkWorldBound || abs32(o.Y) >= 10000 || abs32(o.FY) >= 10000 {
		return false
	}
	o.VX, o.VY, o.VZ = clamp32(o.VX, -LinkSpeedMax, LinkSpeedMax), clamp32(o.VY, -LinkSpeedMax, LinkSpeedMax), clamp32(o.VZ, -LinkSpeedMax, LinkSpeedMax)
	o.Speed = clamp32(o.Speed, 0, LinkSpeedMax)
	o.Still = clamp32(o.Still, 0, 86400)
	o.Noise = clamp32(o.Noise, 0, 1)
	o.Stealth = clamp32(o.Stealth, LinkStealthMin, LinkStealthMax)
	o.CrouchBonus = clamp32(o.CrouchBonus, LinkCrouchBonusMin, LinkCrouchBonusMax)
	o.Settle = clamp32(o.Settle, LinkSettleMin, LinkSettleMax)
	o.Familiarity = clamp32(o.Familiarity, LinkFamiliarMin, LinkFamiliarMax)
	o.Pitch = clamp32(o.Pitch, -math.Pi/2, math.Pi/2)
	o.Yaw = float32(math.Mod(float64(o.Yaw), 2*math.Pi))
	switch o.Move {
	case "", "still", "crouch", "crawl", "walk", "run", "sprint":
	default:
		o.Move = ""
	}
	switch o.Tool {
	case "none", "binoculars", "camera", "recorder":
	default:
		o.Tool = "none"
	}
	return true
}

// Stance is how other players draw this one: "prone", "sit", "crouch" or "stand".
func (o LinkObs) Stance() string {
	switch {
	case o.Prone:
		return "prone"
	case o.Sit:
		return "sit"
	case o.Crouch:
		return "crouch"
	}
	return "stand"
}

// LinkLure asks the server to place a lure in the shared world (core.Lure with
// Owner = the player's id).
type LinkLure struct {
	Req    uint32    `json:"req"`  // client's request number (echoed in lureAck)
	Kind   string    `json:"kind"` // "seed" | "feeder"
	Pos    core.Vec3 `json:"pos"`
	Radius float32   `json:"radius"` // m, 1..LinkMaxLureRadius
	TTL    float32   `json:"ttl"`    // s; seed 1..LinkMaxSeedTTL; ignored for a feeder (lasts)
}

// LinkSeedAsk asks what scattering seed at Pos would bring (eco.Sim.SeedOutlook).
type LinkSeedAsk struct {
	Req    uint32    `json:"req"`
	Pos    core.Vec3 `json:"pos"`
	Radius float32   `json:"radius"`
}

// LinkPerch is a perch on the wire (core.Perch has no JSON tags).
type LinkPerch struct {
	X     float32 `json:"x"`
	Y     float32 `json:"y"`
	Z     float32 `json:"z"`
	Kind  uint8   `json:"kind"` // core.PerchKind
	Cover float32 `json:"cover"`
}

// Perch converts to core.Perch.
func (p LinkPerch) Perch() core.Perch {
	return core.Perch{Pos: core.V(p.X, p.Y, p.Z), Kind: core.PerchKind(p.Kind), Cover: p.Cover}
}

// LinkPerchOf converts from core.Perch.
func LinkPerchOf(p core.Perch) LinkPerch {
	return LinkPerch{X: p.Pos.X, Y: p.Pos.Y, Z: p.Pos.Z, Kind: uint8(p.Kind), Cover: p.Cover}
}

// LinkCircuit holds or lets go of a circuit resident (eco.Circuit): the quest
// singer of "The Unseen Singer". Every linked engine computes the same Key, species
// and posts from the same world, so they all hold the same bird. The server adds it
// on the first want (eco.Sim.AddCircuit), keeps it while any connected player holds
// the key, and releases it (eco.Sim.ReleaseCircuit) when the last holder lets go or
// leaves.
type LinkCircuit struct {
	Key     string      `json:"key"` // the uint64 eco.Circuit.Key in decimal (JSON numbers lose bits above 2^53)
	Species int         `json:"sp"`  // species index
	Posts   []LinkPerch `json:"posts,omitempty"`
	Want    bool        `json:"want"`
}

// LinkBye says the player is leaving on purpose.
type LinkBye struct {
	Reason string `json:"reason,omitempty"` // "quit" | "unlink" | free text for the log (≤ 64 bytes kept)
}

// ---------------------------------------------------------------------------
// Server → client

// LinkBird is one bird on the link: core.BirdState plus the mixed flock it is in.
// On the wire it is the array
//
//	[id, sp, act, flags, x, y, z, yaw, speed, cover, fear, perch, mixed]
//
// (numbers; positions to the centimetre, yaw to 1/1000 rad, speed/cover/fear to
// 1/100). Trailing zeros may be left out (a decoder reads missing elements as 0).
// The linked engine answers Ecosystem.Near/Get and eco.Sim.MixedFlock from these.
type LinkBird struct {
	core.BirdState
	Mixed uint32 // eco.Sim.MixedFlock(id): the mixed feeding flock it is in, 0 = none
}

// LinkBirds is the bird stream. A key frame (Key) holds every bird within
// LinkInterestR of the player: the receiver replaces its whole cache. A delta holds
// the rows that changed since the last row sent to this player for that bird (any
// field after the wire rounding: Same), and the birds that came into interest;
// Gone lists the birds that left interest or the world. Rows of birds beyond
// LinkNearR are refreshed in deltas at most every LinkFarEvery ticks. The server
// sends a key frame every LinkKeyEvery ticks, as the first birds message after
// accepted, and whenever it had to drop a message to this player (slow link).
type LinkBirds struct {
	Tick uint32     `json:"tick"`
	Key  bool       `json:"key,omitempty"`
	B    []LinkBird `json:"b"`
	Gone []uint32   `json:"gone,omitempty"`
}

// LinkEvent is a core.EcoEvent on the link, with the bird's flags at the moment
// (so a call can be heard even when its bird is not in the cache).
type LinkEvent struct {
	Kind    core.EcoEventKind `json:"k"`
	Bird    uint32            `json:"b"`
	Species int               `json:"sp"`
	Call    int               `json:"c,omitempty"`
	Repeats int               `json:"r,omitempty"`
	Pos     core.Vec3         `json:"p"`
	Dur     float32           `json:"d,omitempty"`
	Seed    uint32            `json:"s,omitempty"`
	From    *core.Vec3        `json:"f,omitempty"`  // EvFlush / EvLand
	To      *core.Vec3        `json:"to,omitempty"` // EvFlush / EvLand
	By      uint32            `json:"by,omitempty"` // the flushing player's id (server ids; the linked engine maps its own to 0)
	Flags   uint8             `json:"fl,omitempty"` // core.BirdState.Flags of the bird when the event happened
}

// LinkEventOf converts an ecosystem event (and its bird's flags).
func LinkEventOf(e core.EcoEvent, flags uint8) LinkEvent {
	le := LinkEvent{Kind: e.Kind, Bird: e.Bird, Species: e.Species, Call: e.Call, Repeats: e.Repeats,
		Pos: e.Pos, Dur: e.Dur, Seed: e.Seed, By: e.By, Flags: flags}
	if e.Kind == core.EvFlush || e.Kind == core.EvLand {
		f, t := e.From, e.To
		le.From, le.To = &f, &t
	}
	return le
}

// Eco converts back to the ecosystem event (By unchanged: map it yourself).
func (e LinkEvent) Eco() core.EcoEvent {
	ev := core.EcoEvent{Kind: e.Kind, Bird: e.Bird, Species: e.Species, Call: e.Call, Repeats: e.Repeats,
		Pos: e.Pos, Dur: e.Dur, Seed: e.Seed, By: e.By}
	if e.From != nil {
		ev.From = *e.From
	}
	if e.To != nil {
		ev.To = *e.To
	}
	return ev
}

// LinkEvents carries one tick's events for this player (sent only when Ev or
// Settled is non-empty), filtered by LinkEventRange around the player's eye.
type LinkEvents struct {
	Tick uint32      `json:"tick"`
	Ev   []LinkEvent `json:"ev,omitempty"`
	// Settled: core.SharedEcosystem.SettledFor(this player) for the tick.
	Settled []uint32 `json:"settled,omitempty"`
}

// LinkNest is a nest on the link (core.Nest + what the linked engine's NestOf and
// NestAlarm need).
type LinkNest struct {
	ID      uint32    `json:"id"`
	Species int       `json:"sp"`
	Site    string    `json:"site"`
	Stage   uint8     `json:"stage"`
	Pos     core.Vec3 `json:"p"`
	Size    float32   `json:"size"`
	Yaw     float32   `json:"yaw"`
	// Alarm: eco.Sim.NestAlarm for its adults - SOME player is within the alarm
	// radius (in a shared world it may be a friend who set them off).
	Alarm bool `json:"alarm,omitempty"`
	// Adults: the birds within LinkInterestR whose eco.Sim.NestOf is this nest.
	Adults []uint32 `json:"adults,omitempty"`
}

// Nest converts to core.Nest.
func (n LinkNest) Nest() core.Nest {
	return core.Nest{ID: n.ID, Species: n.Species, Site: n.Site, Stage: n.Stage, Pos: n.Pos, Size: n.Size, Yaw: n.Yaw}
}

// LinkNestOf converts from core.Nest.
func LinkNestOf(n core.Nest, alarm bool, adults []uint32) LinkNest {
	return LinkNest{ID: n.ID, Species: n.Species, Site: n.Site, Stage: n.Stage, Pos: n.Pos, Size: n.Size, Yaw: n.Yaw, Alarm: alarm, Adults: adults}
}

// LinkNests is the full list of nests within LinkNestR of the player.
type LinkNests struct {
	List []LinkNest `json:"list"`
}

// LinkLureState is a live lure in the shared world.
type LinkLureState struct {
	ID     uint32    `json:"id"`    // server lure id (never 0)
	Owner  uint32    `json:"owner"` // player id who placed it (0 = the server's own)
	Kind   string    `json:"kind"`  // "seed" | "feeder"
	Pos    core.Vec3 `json:"pos"`
	Radius float32   `json:"radius"`
	Life   float32   `json:"life,omitempty"` // s of seed left; 0 = lasts (feeder)
}

// LinkLures is the full list of live lures within LinkLureR of the player. A seed
// lure missing from the list is gone (eaten up or stale): eco.Sim.SeedLeft is false.
type LinkLures struct {
	List []LinkLureState `json:"list"`
}

// LinkLureAck answers a lure.
type LinkLureAck struct {
	Req    uint32 `json:"req"`
	ID     uint32 `json:"id"` // 0 when refused
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"` // "rate" | "limit" | "far" | "bad" | "feeders"
}

// LinkSeedInfo answers a seedAsk (eco.SeedOutlook).
type LinkSeedInfo struct {
	Req     uint32 `json:"req"`
	Dark    bool   `json:"dark"`
	Species []int  `json:"species"` // species indexes, most numerous first
	Birds   int    `json:"birds"`
}

// LinkCircuitID answers a circuit: the resident's bird id, 0 when refused or
// released.
type LinkCircuitID struct {
	Key string `json:"key"`
	ID  uint32 `json:"id"`
}

// LinkPlayerInfo names a player.
type LinkPlayerInfo struct {
	ID   uint32 `json:"id"`
	Name string `json:"name"`
}

// LinkLeft says a player left.
type LinkLeft struct {
	ID     uint32 `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"` // "left" (bye) | "lost" (dropped, timed out) | "replaced" | "kicked"
}

// LinkPlayer is one other player as drawn: where they stand and what they hold.
// Name is filled only on the local client protocol (SPlayers); the link leaves it
// out (names come with accepted / joined).
type LinkPlayer struct {
	ID     uint32  `json:"id"`
	Name   string  `json:"name,omitempty"`
	X      float32 `json:"x"` // feet position
	Y      float32 `json:"y"`
	Z      float32 `json:"z"`
	Yaw    float32 `json:"yaw"`
	Pitch  float32 `json:"pitch"`
	Speed  float32 `json:"speed"`
	Stance string  `json:"stance"` // stand|crouch|sit|prone
	Move   string  `json:"move"`   // still|crouch|crawl|walk|run|sprint|""
	Tool   string  `json:"tool"`   // none|binoculars|camera|recorder
	Raised bool    `json:"raised,omitempty"`
}

// LinkPlayers is the snapshot of every other connected player who is present
// (LinkObs.Present), wherever they are.
type LinkPlayers struct {
	Tick uint32       `json:"tick"`
	List []LinkPlayer `json:"list"`
}

// Notice kinds (LinkNotice.Kind).
const (
	NoticeShutdown = "shutdown" // the server is stopping (Reconnect true: it may come back)
	NoticeKicked   = "kicked"   // the host removed this player (Reconnect false)
	NoticeReplaced = "replaced" // the same adventure connected again elsewhere (Reconnect false)
	NoticeLimit    = "limit"    // too many / too large messages: dropped (Reconnect true)
	NoticeIdle     = "idle"     // nothing heard for LinkIdleTimeout: dropped (Reconnect true)
	NoticeInfo     = "info"     // a line for the player; the connection stays
)

// LinkNotice tells the player something about the server; every kind but info is
// followed by the server closing the socket.
type LinkNotice struct {
	Kind       string  `json:"kind"`
	Text       string  `json:"text"`
	Reconnect  bool    `json:"reconnect"`
	RetryAfter float32 `json:"retryAfter,omitempty"` // s
}

// ---------------------------------------------------------------------------
// Bird rows: encoding, decoding, comparison

// MarshalJSON writes the row array.
func (b LinkBird) MarshalJSON() ([]byte, error) { return AppendLinkBird(nil, b), nil }

// AppendLinkBird appends the row array of one bird (the fast path for the server's
// hand-built frames). Trailing zero elements are left out.
func AppendLinkBird(buf []byte, b LinkBird) []byte {
	v := linkRow(b)
	n := len(v)
	for n > 9 && v[n-1] == 0 { // the first nine always go out
		n--
	}
	buf = append(buf, '[')
	for i := 0; i < n; i++ {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = strconv.AppendFloat(buf, v[i], 'f', -1, 64)
	}
	return append(buf, ']')
}

// linkRowPrec is the wire rounding of each row element (decimal places).
var linkRowPrec = [13]int{0, 0, 0, 0, 2, 2, 2, 3, 2, 2, 2, 0, 0}

// linkRow is the rounded row of a bird, exactly as it goes on the wire.
func linkRow(b LinkBird) [13]float64 {
	v := [13]float64{
		float64(b.ID), float64(b.Species), float64(b.Act), float64(b.Flags),
		float64(b.Pos.X), float64(b.Pos.Y), float64(b.Pos.Z), float64(b.Yaw), float64(b.Speed),
		float64(b.Cover), float64(b.Fear), float64(b.Perch), float64(b.Mixed),
	}
	for i := range v {
		if math.IsNaN(v[i]) || math.IsInf(v[i], 0) {
			v[i] = 0
		}
		if p := linkRowPrec[i]; p > 0 {
			s := math.Pow(10, float64(p))
			v[i] = math.Round(v[i]*s) / s
		}
	}
	return v
}

// Same reports whether two states are identical on the wire (the server's delta
// test: a bird whose row would not change is not re-sent).
func (b LinkBird) Same(o LinkBird) bool { return linkRow(b) == linkRow(o) }

// UnmarshalJSON reads the row array.
func (b *LinkBird) UnmarshalJSON(data []byte) error {
	var v []float64
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if len(v) < 9 || len(v) > 13 {
		return fmt.Errorf("proto: bird row has %d elements", len(v))
	}
	var r [13]float64
	copy(r[:], v)
	if r[0] < 0 || r[0] > math.MaxUint32 || r[12] < 0 || r[12] > math.MaxUint32 {
		return errors.New("proto: bird row id out of range")
	}
	*b = LinkBird{
		BirdState: core.BirdState{
			ID: uint32(r[0]), Species: int(r[1]), Act: core.BirdAct(r[2]), Flags: uint8(r[3]),
			Pos: core.V(float32(r[4]), float32(r[5]), float32(r[6])), Yaw: float32(r[7]), Speed: float32(r[8]),
			Cover: float32(r[9]), Fear: float32(r[10]), Perch: uint8(r[11]),
		},
		Mixed: uint32(r[12]),
	}
	return nil
}

// AppendLinkBirdsFrame appends a whole birds envelope {"t":"birds","d":{…}} (what
// json.Marshal of Envelope{LBirds, LinkBirds} would give, without reflection).
func AppendLinkBirdsFrame(buf []byte, m *LinkBirds) []byte {
	buf = append(buf, `{"t":"birds","d":{"tick":`...)
	buf = strconv.AppendUint(buf, uint64(m.Tick), 10)
	if m.Key {
		buf = append(buf, `,"key":true`...)
	}
	buf = append(buf, `,"b":[`...)
	for i := range m.B {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = AppendLinkBird(buf, m.B[i])
	}
	buf = append(buf, ']')
	if len(m.Gone) > 0 {
		buf = append(buf, `,"gone":[`...)
		for i, id := range m.Gone {
			if i > 0 {
				buf = append(buf, ',')
			}
			buf = strconv.AppendUint(buf, uint64(id), 10)
		}
		buf = append(buf, ']')
	}
	return append(buf, "}}"...)
}

// ---------------------------------------------------------------------------
// Names, keys and addresses

// LinkCleanName is a player name as the server uses it: control and format
// characters removed, runs of white space made one space, trimmed, at most
// LinkMaxName runes. ok is false when nothing is left.
func LinkCleanName(s string) (name string, ok bool) {
	var b strings.Builder
	space, n := false, 0
	for _, r := range s {
		if unicode.IsSpace(r) { // before the control test: a tab is both
			space = b.Len() > 0
			continue
		}
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if n >= LinkMaxName {
			break
		}
		if space {
			if n+1 >= LinkMaxName {
				break
			}
			b.WriteByte(' ')
			n++
			space = false
		}
		b.WriteRune(r)
		n++
	}
	name = b.String()
	return name, name != ""
}

// LinkValidAdventureKey reports whether an adventure key has the right shape.
func LinkValidAdventureKey(k string) bool {
	if len(k) < LinkAdventureKeyMin || len(k) > LinkAdventureKeyMax {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// LinkTLSPrefix starts a normalised address that is reached over TLS (wss://),
// for instance through a Cloudflare Tunnel or another reverse proxy.
const LinkTLSPrefix = "wss://"

// LinkTLSPort is the port of a wss:// address that names none.
const LinkTLSPort = 443

// linkPublicName reports whether host looks like a public DNS name (not an IP, not
// "localhost", not a single-label or .local/.lan/.home name): such a name typed
// without a port is reached over wss:// on 443, the way a browser would.
func linkPublicName(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if net.ParseIP(strings.Trim(h, "[]")) != nil || !strings.Contains(h, ".") {
		return false
	}
	for _, suf := range []string{".local", ".lan", ".home", ".internal", ".localdomain", ".test", ".localhost"} {
		if strings.HasSuffix(h, suf) {
			return false
		}
	}
	return true
}

// LinkAddr normalises what a player typed as the server address:
//
//   - "host:port", "[v6]:port" and "ip": a plain ws:// connection (LAN or direct);
//     the port is LinkDefaultPort when none is given. Result "host:port".
//   - "wss://host[:port][/link]" or "https://...": TLS; port 443 when none is given.
//     Result "wss://host:port".
//   - "ws://host[:port][/link]" or "http://...": plain, as above.
//   - a public DNS name with no scheme and no port ("wildcall.example.com"):
//     TLS on 443, like a browser. Result "wss://host:443".
func LinkAddr(s string) (string, error) {
	s = strings.TrimSpace(s)
	tls, scheme := false, false
	for _, p := range []struct {
		prefix string
		tls    bool
	}{{"wss://", true}, {"https://", true}, {"ws://", false}, {"http://", false}} {
		if len(s) >= len(p.prefix) && strings.EqualFold(s[:len(p.prefix)], p.prefix) {
			s, tls, scheme = s[len(p.prefix):], p.tls, true
			break
		}
	}
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, LinkPath)
	s = strings.TrimSuffix(s, "/")
	if s == "" {
		return "", errors.New("Enter the server's address.")
	}
	if strings.ContainsAny(s, "/?#@ \t") || strings.Contains(s, "://") {
		return "", errors.New("The address should look like wildcall.example.com, wss://wildcall.example.com or 192.168.1.20:47800.")
	}
	host, port, err := net.SplitHostPort(s)
	hasPort := err == nil
	if !hasPort {
		// No port (or a bare IPv6 address).
		host = strings.Trim(s, "[]")
	}
	if host == "" {
		return "", errors.New("Enter the server's address.")
	}
	if !hasPort {
		if !scheme && linkPublicName(host) {
			tls = true
		}
		if tls {
			port = strconv.Itoa(LinkTLSPort)
		} else {
			port = strconv.Itoa(LinkDefaultPort)
		}
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return "", errors.New("The port must be a number from 1 to 65535.")
	}
	out := net.JoinHostPort(host, strconv.Itoa(p))
	if tls {
		out = LinkTLSPrefix + out
	}
	return out, nil
}

// LinkURL is the WebSocket URL of a normalised address.
func LinkURL(addr string) string {
	if strings.HasPrefix(addr, LinkTLSPrefix) {
		return addr + LinkPath
	}
	return "ws://" + addr + LinkPath
}

// ---------------------------------------------------------------------------
// Local engine ↔ web client: joining, status and the other players

// Client → local engine.
const (
	// CLink asks the engine to join a world server (LinkRequest). The engine
	// answers with SLink states; on "linked" it switches to the player's adventure on
	// that server and sends a fresh welcome (Welcome.Linked set).
	CLink = "link"
	// CUnlink leaves the server: the engine says bye, switches back to the
	// single-player adventure and sends a fresh welcome (Welcome.Linked nil). Also
	// how the player gives up while "reconnecting".
	CUnlink = "unlink"
)

// Local engine → client.
const (
	SLink        = "link"        // LinkStatus, on every change (and once after every welcome)
	SPlayers     = "players"     // PlayersMsg, at LinkPlayersHz while linked and another player is present
	SPlayerEvent = "playerEvent" // PlayerEvent: someone joined or left
)

// LinkRequest is the join form. The password crosses only the loopback socket to
// the player's own engine; the engine never stores it and never sends it on.
type LinkRequest struct {
	Addr     string `json:"addr"` // as typed; the engine normalises it (LinkAddr)
	Name     string `json:"name"`
	Password string `json:"password"`
}

// Link states (LinkStatus.State).
const (
	LinkOff          = "off"          // single-player
	LinkConnecting   = "connecting"   // dialling / handshake in progress (first attempt)
	LinkLinked       = "linked"       // in the shared world
	LinkReconnecting = "reconnecting" // the link dropped; retrying (RetryIn, Attempt)
	LinkRefusedState = "refused"      // the server said no (Reason, Text); no automatic retry
	LinkFailed       = "failed"       // the first attempt could not reach the server (Text says why)
)

// LinkStatus is the engine's link state for the client (ctx.link mirrors it).
type LinkStatus struct {
	State      string  `json:"state"`                // Link* state
	Addr       string  `json:"addr,omitempty"`       // normalised host:port
	ServerName string  `json:"serverName,omitempty"` // from the challenge
	ServerID   string  `json:"serverId,omitempty"`
	PlayerID   uint32  `json:"playerId,omitempty"`
	Name       string  `json:"name,omitempty"`    // the name the others see
	Players    int     `json:"players,omitempty"` // players connected including you (linked)
	Reason     string  `json:"reason,omitempty"`  // Refuse* code (refused) or Notice* kind (reconnecting after a notice)
	Text       string  `json:"text,omitempty"`    // one calm sentence for the player
	RetryIn    float32 `json:"retryIn,omitempty"` // s to the next attempt (reconnecting)
	Attempt    int     `json:"attempt,omitempty"` // reconnect attempt number, from 1
	// Others: the other players connected now, sent with every linked status, so the
	// client can rebuild its roster after a reconnect (player ids are per server run).
	Others []LinkPlayerInfo `json:"others,omitempty"`
}

// LinkedInfo is Welcome.Linked: present exactly when the adventure being welcomed
// is a linked one.
type LinkedInfo struct {
	Addr           string           `json:"addr"`
	ServerName     string           `json:"serverName"`
	ServerID       string           `json:"serverId"`
	PlayerID       uint32           `json:"playerId"`
	Name           string           `json:"name"`
	Players        []LinkPlayerInfo `json:"players"` // the others connected now
	InterestRadius float32          `json:"interestRadius"`
}

// PlayersMsg is every other present player, with names.
type PlayersMsg struct {
	You  uint32       `json:"you"`
	List []LinkPlayer `json:"list"`
}

// PlayerEvent says someone joined or left.
type PlayerEvent struct {
	Kind string `json:"kind"` // "joined" | "left"
	ID   uint32 `json:"id"`
	Name string `json:"name"`
	// Reason for "left": "left" | "lost" | "replaced" | "kicked".
	Reason string `json:"reason,omitempty"`
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func clamp32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
