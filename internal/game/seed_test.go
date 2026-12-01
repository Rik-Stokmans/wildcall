package game

// [R1] Finn's "A Perfect Moment" on scattered seed, played by a scripted player: the
// round-8 friend scattered seed five times and never saw a bird come. On five worlds,
// in the morning, with Finn's two free bags: scatter by Finn's stall, back off ten
// metres, sit with the camera up and wait. A feeding bird must be there to photograph
// within three minutes, and the photograph must count for the quest.

import (
	"math"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

const finnQuest = "perfect_moment"

func TestFinnsSeedQuestOnFiveWorlds(t *testing.T) {
	if testing.Short() {
		t.Skip("plays five worlds")
	}
	for _, seedText := range []string{"meadow", "harrow", "fern", "wren", "sam"} {
		t.Run(seedText, func(t *testing.T) { playSeedQuest(t, seedText, 10) })
	}
}

// [INT] The texts say "back off about 8 m". A player who backs off by key and stops
// a little short (7 m, as in the round-8 integration replay) must still get birds.
func TestFinnsSeedQuestAFewStepsShort(t *testing.T) {
	if testing.Short() {
		t.Skip("plays two worlds")
	}
	for _, seedText := range []string{"meadow", "sam"} {
		t.Run(seedText, func(t *testing.T) { playSeedQuest(t, seedText, 7) })
	}
}

func playSeedQuest(t *testing.T, seedText string, backOff float32) {
	h := &harness{t: t, dir: t.TempDir(), out: &capture{}}
	h.s = newSession(t, h.dir, seedText, false)
	h.s.Attach(h.out)
	h.send(proto.CHello, proto.Hello{Name: "Tester"})
	s := h.s
	s.clock.Set(8.5, s.clock.Env().Day)
	if _, err := s.tracker.Accept(s.p, finnQuest, s.clock.Env().Day); err != nil {
		t.Fatalf("accept %s: %v", finnQuest, err)
	}
	have := progress.Carried(s.p, "seed_mix")
	if have < 2 {
		if _, err := progress.AddItem(s.p, "seed_mix", 2-have); err != nil {
			t.Fatal(err)
		}
	}
	s.p.Film.Cap = s.p.Film.Used + 200

	// Scatter seed a few metres out from Finn's stall, facing away from it.
	feet := h.standNear("npc_finn", 8)
	finn, _ := s.world.POI("npc_finn")
	yaw := core.HeadingTo(finn.Pos, feet)
	h.stand(feet, yaw)
	h.tick(10)
	h.take()
	h.send(proto.CUse, proto.ItemAction{Item: "seed_mix"})
	var toast string
	for _, m := range h.take() {
		if m.T == proto.SToast {
			if tm := decodeAs[proto.Toast](t, m.D); tm.Title == seedTitle {
				toast = tm.Text
			}
		}
	}
	if toast == "" || !strings.Contains(toast, "Back off") {
		t.Fatalf("no seed scattered toast (%q)", toast)
	}
	if got := progress.Carried(s.p, "seed_mix"); got != 1 {
		t.Fatalf("one bag should be used, %d left", got)
	}
	seed := s.lures[len(s.lures)-1].pos
	t.Logf("toast: %s", toast)

	// Walk back ten metres and sit facing the seed with the camera raised, where the
	// seed can be seen (a player would not sit behind a tree trunk).
	back, bestOcc := core.Vec3{}, float32(2)
	for i := 0; i < 16; i++ {
		a := yaw + float32(i)*(2*math.Pi/16)
		c := seed.Add(core.HeadingDir(a).Scale(backOff))
		c.Y = s.world.HeightAt(c.X, c.Z)
		if c.Y < 0.2 {
			continue
		}
		eye := core.V(c.X, c.Y+0.9, c.Z)
		occ := s.world.Occlusion(eye, seed) + s.world.TrunkOcclusion(eye, seed.Add(core.V(0, 0.1, 0)))
		if occ < bestOcc-0.05 {
			back, bestOcc = c, occ
		}
	}
	if bestOcc > 1.5 {
		t.Fatalf("nowhere to sit %.0f m from the seed", backOff)
	}
	s.Teleport(back, core.HeadingTo(back, seed))
	pose := standPose(back, core.HeadingTo(back, seed))
	pose.Sit, pose.Tool, pose.Raised = true, "camera", true
	pose.Y = back.Y + 0.9
	pose.FOV, pose.Zoom = 50/s.p.Stats.CamZoom, s.p.Stats.CamZoom
	h.send(proto.CPose, pose)

	first, shots := float32(-1), 0
	for k := 1; k <= 1800 && h.questStatus(finnQuest) != "complete"; k++ {
		h.s.Tick(0.1)
		if k%5 != 0 {
			continue
		}
		h.send(proto.CPose, pose) // the client keeps sending its pose
		for _, b := range s.sim.Near(seed, 3, nil) {
			if b.Act != core.ActFeeding {
				continue
			}
			eye := core.V(back.X, pose.Y, back.Z)
			if first < 0 {
				first = float32(k) / 10
				t.Logf("first feeding bird (%s) at %.0f s, %.1f m", s.spAt(int(b.Species)).ID, first, eye.DistXZ(b.Pos))
			}
			if shots > 30 {
				break
			}
			yaw, pitch := aim(eye, b.Pos)
			h.take()
			h.send(proto.CPhoto, proto.Photo{X: eye.X, Y: eye.Y, Z: eye.Z, Yaw: yaw, Pitch: pitch,
				FOV: clientPhotoFOV(s.p.Stats.CamZoom), Aspect: 1.6, Sharp: 1, Img: testJPEG, // [S3 hook] the real viewfinder
				ApparentScale: clientApparentScale(s.spAt(int(b.Species)).Look.Length, eye.Dist(b.Pos))}) // [S3 hook] what the client sends
			shots++
			if d, ok := h.last(proto.SPhoto); ok {
				if pr := decodeAs[proto.PhotoResult](t, d); pr.Photo != nil {
					t.Logf("photo at %.0f s: %d stars, %s %v", float32(k)/10, pr.Photo.Stars, "", pr.Notes)
				}
			}
			break
		}
	}
	if first < 0 {
		t.Fatalf("no bird came down to feed within three minutes of scattering")
	}
	if st := h.questStatus(finnQuest); st != "complete" {
		t.Fatalf("feeding birds came (first at %.0f s) but %d photographs did not complete the quest (%q)", first, shots, st)
	}
}

// [R1] At night nothing comes to seed: the bag is kept and the player is told why.
func TestSeedAtNightKeepsTheBag(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	h.standNear("npc_finn", 8)
	s.clock.Set(23.5, s.clock.Env().Day)
	h.tick(20)
	if _, err := progress.AddItem(s.p, "seed_mix", 2); err != nil {
		t.Fatal(err)
	}
	before := progress.Carried(s.p, "seed_mix")
	h.take()
	h.send(proto.CUse, proto.ItemAction{Item: "seed_mix"})
	title := ""
	for _, m := range h.take() {
		if m.T == proto.SToast {
			title = decodeAs[proto.Toast](t, m.D).Title
		}
	}
	if title != seedDarkTitle || progress.Carried(s.p, "seed_mix") != before {
		t.Fatalf("night scatter: toast %q, bags %d -> %d", title, before, progress.Carried(s.p, "seed_mix"))
	}
	if len(s.lures) > 0 && s.lures[len(s.lures)-1].kind == "seed" {
		t.Fatal("seed placed at night")
	}
}
