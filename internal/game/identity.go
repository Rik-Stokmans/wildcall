package game

// [foundation] Phase 3 identity helpers: the adventure id, the save notice and the
// lure message with its radius and remaining life (docs/contract.md, Phase 3).

import (
	crand "crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// lureRadius is the distance (m) from which seed-eaters come to a lure the
// session places (see addLure).
const lureRadius = 30

// newAdventureID returns a fresh random id for a new adventure ("a" + 16 hex).
func newAdventureID() string {
	var b [8]byte
	if _, err := crand.Read(b[:]); err != nil {
		// crypto/rand does not fail on supported platforms; never leave it empty.
		return fmt.Sprintf("a%016x", uint64(time.Now().UnixNano()))
	}
	return "a" + hex.EncodeToString(b[:])
}

// saveNoticeText is the calm sentence shown on the title screen when the previous
// save could not be opened and was moved aside.
func saveNoticeText(aside, dir string) string {
	return fmt.Sprintf("Your previous adventure could not be opened by this version of Wildcall. "+
		"It is kept safe as %s in %s.", filepath.Base(aside), dir)
}

// msg builds the lure message for the client: where the seed lies, how far it
// draws birds from and how many seconds of it are left (0 for the lasting feeder).
func (l lure) msg(active bool) proto.LureMsg {
	m := proto.LureMsg{ID: l.id, Pos: l.pos, Kind: l.kind, Active: active, Radius: lureRadius}
	if l.kind == "seed" {
		m.Radius = seedRadius // [R1 hook] seed draws from further (seed.go)
	}
	if active && !l.permanent && l.ttl > 0 {
		m.Life = l.ttl
	}
	return m
}
