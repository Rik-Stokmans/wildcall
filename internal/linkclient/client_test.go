package linkclient_test

import (
	"sync"
	"testing"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/linkclient"
	"github.com/Rik-Stokmans/wildcall/internal/linkclient/linktest"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/species"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

const testSeed = 4242

var (
	worldOnce sync.Once
	testWorld *world.World
)

func server(t *testing.T, pw string) *linktest.Server {
	t.Helper()
	worldOnce.Do(func() { testWorld = world.New(testSeed) })
	s := linktest.New(linktest.Options{Seed: testSeed, World: testWorld, Species: species.All(), Password: pw, Manual: true, Hour: 9})
	t.Cleanup(s.Close)
	return s
}

// collect polls the client until an event matches (or the time runs out).
func collect(t *testing.T, c *linkclient.Client, within time.Duration, done func(linkclient.Event) bool) []linkclient.Event {
	t.Helper()
	var all []linkclient.Event
	end := time.Now().Add(within)
	for time.Now().Before(end) {
		evs := c.Poll(nil)
		for _, e := range evs {
			all = append(all, e)
			if done(e) {
				return all
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out; events so far: %+v", all)
	return nil
}

func isState(s string) func(linkclient.Event) bool {
	return func(e linkclient.Event) bool { return e.Kind == linkclient.EvStatus && e.Status.State == s }
}

func fastBackoff() []time.Duration {
	return []time.Duration{20 * time.Millisecond, 40 * time.Millisecond}
}

func TestHandshakeAndMessages(t *testing.T) {
	srv := server(t, "wren-oak-47")
	keys := 0
	c := linkclient.Start(linkclient.Options{Addr: srv.Addr(), Name: "Sam", Password: "  wren-oak-47 ", Build: "test",
		AdventureKey: func(id string) string {
			keys++
			if id != "0123456789abcdef" {
				t.Errorf("adventure key asked for server %q", id)
			}
			return "00112233445566778899aabbccddeeff"
		}})
	defer c.Close("test")
	evs := collect(t, c, 10*time.Second, isState(proto.LinkLinked))
	if evs[0].Kind != linkclient.EvStatus || evs[0].Status.State != proto.LinkConnecting {
		t.Fatalf("first event %+v", evs[0])
	}
	var acc *proto.LinkAccepted
	for _, e := range evs {
		if e.Kind == linkclient.EvAccepted {
			acc = e.Accepted
			if e.AdventureKey != "00112233445566778899aabbccddeeff" {
				t.Errorf("adventure key %q", e.AdventureKey)
			}
		}
	}
	if acc == nil || acc.PlayerID != 1 || acc.Name != "Sam" || acc.Seed != testSeed || len(acc.Probe) != len(proto.LinkProbePoints) {
		t.Fatalf("accepted %+v", acc)
	}
	last := evs[len(evs)-1].Status
	if last.ServerName != "Test valley" || last.ServerID != "0123456789abcdef" || last.PlayerID != 1 || last.Addr != srv.Addr() {
		t.Fatalf("linked status %+v", last)
	}
	if !c.Connected() {
		t.Fatal("not connected after linked")
	}
	if !c.Send(proto.LObs, proto.LinkObs{Present: false, Stealth: 1, CrouchBonus: 1, Settle: 1, Familiarity: 1, Tool: "none"}) {
		t.Fatal("send failed")
	}
	p := srv.Players()[0]
	for i := 0; i < 400 && p.Obs() == 0; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if p.Obs() == 0 {
		t.Fatal("the server never got the obs")
	}
	srv.Tick()
	collect(t, c, 5*time.Second, func(e linkclient.Event) bool { return e.Kind == linkclient.EvMessage && e.T == proto.LBirds })
	if keys != 1 {
		t.Fatalf("adventure key asked %d times", keys)
	}
}

func TestWrongPasswordIsRefused(t *testing.T) {
	srv := server(t, "wren-oak-47")
	c := linkclient.Start(linkclient.Options{Addr: srv.Addr(), Name: "Sam", Password: "wren-oak-48"})
	defer c.Close("test")
	evs := collect(t, c, 10*time.Second, isState(proto.LinkRefusedState))
	st := evs[len(evs)-1].Status
	if st.Reason != proto.RefusePassword || st.Text == "" {
		t.Fatalf("refused %+v", st)
	}
	for _, e := range evs {
		if e.Kind == linkclient.EvAccepted {
			t.Fatal("accepted with a wrong password")
		}
	}
}

func TestUnreachableFails(t *testing.T) {
	srv := server(t, "wren-oak-47")
	addr := srv.Addr()
	srv.Close()
	c := linkclient.Start(linkclient.Options{Addr: addr, Name: "Sam", Password: "wren-oak-47"})
	defer c.Close("test")
	evs := collect(t, c, 10*time.Second, isState(proto.LinkFailed))
	if evs[len(evs)-1].Status.Text == "" {
		t.Fatal("no text for failed")
	}
}

func TestReconnectKeepsKeyAndID(t *testing.T) {
	srv := server(t, "wren-oak-47")
	c := linkclient.Start(linkclient.Options{Addr: srv.Addr(), Name: "Sam", Password: "wren-oak-47", Backoff: fastBackoff()})
	defer c.Close("test")
	collect(t, c, 10*time.Second, isState(proto.LinkLinked))
	key := srv.Players()[0].Key
	srv.DropAll()
	evs := collect(t, c, 10*time.Second, isState(proto.LinkReconnecting))
	st := evs[len(evs)-1].Status
	if st.Attempt != 1 || st.RetryIn <= 0 || st.Text != "Lost the connection to Test valley - reconnecting…" {
		t.Fatalf("reconnecting %+v", st)
	}
	evs = collect(t, c, 10*time.Second, isState(proto.LinkLinked))
	var acc *proto.LinkAccepted
	for _, e := range evs {
		if e.Kind == linkclient.EvAccepted {
			acc = e.Accepted
		}
	}
	if acc == nil || acc.PlayerID != 1 {
		t.Fatalf("reconnect accepted %+v", acc)
	}
	if p := srv.Players(); len(p) != 1 || p[0].Key != key {
		t.Fatalf("players after reconnect %+v", p)
	}

	// The host changes the password: the cached key no longer works and the client
	// has no password to derive a new one. A refusal while reconnecting ends it.
	srv.SetPassword("new-secret-1")
	srv.DropAll()
	evs = collect(t, c, 10*time.Second, isState(proto.LinkRefusedState))
	if st := evs[len(evs)-1].Status; st.Reason != proto.RefusePassword {
		t.Fatalf("after the password change %+v", st)
	}
}

func TestFullIsWaitedOut(t *testing.T) {
	srv := server(t, "wren-oak-47")
	c := linkclient.Start(linkclient.Options{Addr: srv.Addr(), Name: "Sam", Password: "wren-oak-47", Backoff: fastBackoff()})
	defer c.Close("test")
	collect(t, c, 10*time.Second, isState(proto.LinkLinked))
	srv.Refuse(proto.RefuseFull)
	srv.DropAll()
	collect(t, c, 10*time.Second, func(e linkclient.Event) bool {
		return e.Kind == linkclient.EvStatus && e.Status.State == proto.LinkReconnecting && e.Status.Attempt >= 2
	})
	srv.Refuse("")
	collect(t, c, 10*time.Second, isState(proto.LinkLinked))
}

func TestKickedEndsTheLink(t *testing.T) {
	srv := server(t, "wren-oak-47")
	c := linkclient.Start(linkclient.Options{Addr: srv.Addr(), Name: "Sam", Password: "wren-oak-47", Backoff: fastBackoff()})
	defer c.Close("test")
	collect(t, c, 10*time.Second, isState(proto.LinkLinked))
	srv.Notice(1, proto.LinkNotice{Kind: proto.NoticeKicked, Text: "The host asked you to leave."})
	evs := collect(t, c, 10*time.Second, isState(proto.LinkRefusedState))
	if st := evs[len(evs)-1].Status; st.Reason != proto.NoticeKicked || st.Text != "The host asked you to leave." {
		t.Fatalf("kicked %+v", st)
	}
}

func TestCloseSaysBye(t *testing.T) {
	srv := server(t, "wren-oak-47")
	c := linkclient.Start(linkclient.Options{Addr: srv.Addr(), Name: "Sam", Password: "wren-oak-47"})
	collect(t, c, 10*time.Second, isState(proto.LinkLinked))
	c.Close("unlink")
	for i := 0; i < 400 && len(srv.Players()) > 0; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if len(srv.Players()) != 0 {
		t.Fatal("the server still lists the player after bye")
	}
	if c.Send(proto.LObs, proto.LinkObs{}) {
		t.Fatal("send after close")
	}
}
