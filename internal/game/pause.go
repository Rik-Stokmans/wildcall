package game

import "github.com/Rik-Stokmans/wildcall/internal/proto"

// [R7] The world holds still while a blocking screen is open (Phase 3 round 8,
// decision a): this is a single-player game, so dialogue, rewards, identification,
// the menu, the journal, the map, the quest log, the shop and the cabin stations stop
// the clock. While paused the game clock, weather, the ecosystem (bird positions),
// buffs (they run on the game clock), lures, the clue board and every session timer
// (s.now) hold. Client messages are still handled, so a dialogue, a purchase or a
// rest at the cabin (which skips the clock on purpose) work as before.
//
// Safety: the client repeats {paused: true} every few seconds while the screen stays
// open. A pause that is not renewed within pauseLease real seconds lapses on its own,
// and a new connection or hello always starts unpaused, so the game can never stay
// frozen with no screen open.

const pauseLease = 90 // real seconds a pause lasts without being renewed (survives a hidden, throttled window)

// pauseState is the session's pause: whether the world holds, how many real seconds
// the lease has left and which screen asked for it (for the log).
type pauseState struct {
	on     bool
	left   float32
	screen string
	envAcc float64
}

// Paused reports whether the world is holding still for a blocking screen.
func (s *Session) Paused() bool { return s.pause.on }

// msgPause handles the client's pause request.
func (s *Session) msgPause(d []byte) {
	var m proto.PauseMsg
	if err := decode(d, &m); err != nil {
		s.fail("That could not be read.")
		return
	}
	if s.linked() {
		return // [MP hook] the shared world keeps time with friends: no pause
	}
	s.setPaused(m.Paused, trim(m.Screen, 32))
}

// setPaused starts, renews or ends the pause. A change is told to the client at once
// with an env message (its local clock stops or runs again in step with ours).
func (s *Session) setPaused(on bool, screen string) {
	was := s.pause.on
	s.pause.on = on
	s.pause.screen = screen
	s.pause.left = pauseLease
	if !on {
		s.pause.left = 0
	}
	if was != on && s.out != nil && s.greeted {
		s.pause.envAcc = 0
		s.send(proto.SEnv, s.envMsg())
	}
}

// resetPause ends any pause without telling the client (a new connection or hello).
func (s *Session) resetPause() { s.pause = pauseState{} }

// pausedTick is Tick while paused: nothing in the world advances. The env message
// keeps flowing once a second (paused, same time) so the HUD stays truthful, autosave
// keeps its rhythm, and the lease runs down in real time.
func (s *Session) pausedTick(dt float32) {
	defer s.recoverMsg("tick")
	s.pause.left -= dt
	if s.pause.left <= 0 {
		s.logf("pause: not renewed for %d s (screen %q); the world runs again", pauseLease, s.pause.screen)
		s.setPaused(false, "")
		s.flush()
		return
	}
	s.pause.envAcc += float64(dt)
	if s.pause.envAcc >= envEvery {
		s.pause.envAcc = 0
		s.send(proto.SEnv, s.envMsg())
	}
	s.saveAcc += float64(dt)
	if s.saveAcc >= autosaveEvery {
		s.saveAcc = 0
		s.autosave()
	}
	s.afterChange()
	s.flush()
}
