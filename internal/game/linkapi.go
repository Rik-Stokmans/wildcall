package game

import (
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/env"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [MP contract] The two seams of linked mode (docs/contract.md "Multiplayer").
//
// Everything the session asks of its ecosystem and of its clock, as interfaces.
// Single-player keeps *eco.Sim and *env.Clock behind them, unchanged; a linked
// adventure puts the remote proxies of engineer C behind them (the link's bird,
// event, nest and lure caches, and the server's clock). Engineer C switches
// Session.sim / Session.clock (and dayWatch.feederSim) to these types; until then
// they are only declared, so nothing in single-player changes.

// EcoWorld is the session's ecosystem: core.Ecosystem plus the eco.Sim queries the
// session uses. Linked: Step sends the observer (LinkObs) and returns the events
// received since the last Step; Near/Get/Count read the bird cache; Nests/NestOf/
// NestAlarm the nest cache; MixedFlock the bird rows; Settled the last events'
// settled ids; AddLure sends lure (the id comes back in lureAck); SeedLeft reads
// the lure cache; SeedOutlook is answered from the last seedInfo (the seed flow
// asks first with seedAsk); AddCircuit sends circuit {want: true} and returns 0
// until circuitId arrives; ReleaseCircuit sends circuit {want: false}; FastForward,
// SpawnNear do nothing (rest and debug are off when linked); Stats counts the cache.
type EcoWorld interface {
	core.Ecosystem
	Settled() []uint32
	Stats() eco.Stats
	NestAlarm(birdID uint32) bool
	NestOf(birdID uint32) (core.Nest, bool)
	MixedFlock(id uint32) uint32
	SeedOutlook(pos core.Vec3, radius float32) eco.SeedOutlook
	SeedLeft(pos core.Vec3) bool
	AddCircuit(c eco.Circuit) uint32
	ReleaseCircuit(id uint32)
	CircuitOf(id uint32) (eco.CircuitInfo, bool)
	SpawnNear(speciesIndex int, pos core.Vec3) uint32
}

// WorldClock is the session's clock. Linked: Env extrapolates the server's last env
// (Time advances 24/DayLen hours per real second between the 1 Hz updates, and
// snaps to each update); Forecast and DayLen are the server's; Advance moves only
// the extrapolation; SkipTo, Set, SetWeather, SetSeason do nothing (return 0);
// State/Restore keep the last env for the linked save.
type WorldClock interface {
	Advance(dt float32)
	Env() core.Env
	Forecast() []proto.ForecastSlot
	DayLen() float32
	SetDayLen(dayLen float32)
	SkipTo(hour float32) (hoursSkipped float32)
	Set(time float32, day int)
	SetWeather(w core.Weather)
	SetSeason(s core.Season)
	State() env.State
	Restore(st env.State)
}

var (
	_ EcoWorld   = (*eco.Sim)(nil)
	_ WorldClock = (*env.Clock)(nil)
)
