// Command botclient is the load tool for the Wildcall world server
// (docs/contract.md MP.9). It connects N headless players that speak the link
// protocol exactly as a linked engine does (internal/proto link.go, internal/linkauth),
// walks them about, sits them down, scatters seed now and then, and reports per
// player: handshake time, bytes per second down (raw JSON and on the wire, after
// permessage-deflate) and up, messages per second, birds per frame and round-trip
// times.
//
//	go run ./tools/server/botclient -addr 127.0.0.1:47800 -password … -n 8 -walk cabin -seconds 60
//	go run ./tools/server/botclient -addr 127.0.0.1:47800 -wrong -n 1     # see the back-off
//
// The password may also come from -password-file or the WILDCALL_PASSWORD environment
// variable (so it stays out of the shell history). The world (internal/world, built
// from the seed the server announces) gives the bots the cabin, the ground height under
// their feet and the terrain probe check; nothing else of the game is used.
//
// Exit status: 0 when every bot was accepted (or, with -wrong, refused as expected)
// and none was dropped before the end; 1 otherwise; 2 for bad flags.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// config is everything the flags say.
type config struct {
	Addr      string        // normalised host:port
	Password  string        // as given (cleaned by linkauth)
	N         int           // bots
	Walk      string        // cabin | spread | still
	Duration  time.Duration // how long each bot stays connected
	Name      string        // name prefix: "Bot 1", "Bot 2"…
	Wrong     bool          // answer the challenge with a wrong password
	SeedEvery time.Duration // mean time between seed scatters per bot (0 = never)
	ObsHz     int           // obs per second (proto.LinkObsMinHz..LinkObsHz)
	Stagger   time.Duration // delay between two bots' connects
	Every     time.Duration // progress line interval (0 = none)
	JSON      bool          // print the final report as JSON
	Quiet     bool          // no progress lines
	Seed      int64         // random seed of the bots' choices (0 = from the clock)
}

func main() {
	cfg, err := parseFlags(os.Args[1:], os.Getenv)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "botclient:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	rep := run(ctx, cfg, os.Stderr)
	if cfg.JSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		rep.write(os.Stdout)
	}
	if !rep.OK {
		os.Exit(1)
	}
}

func parseFlags(args []string, getenv func(string) string) (config, error) {
	fs := flag.NewFlagSet("botclient", flag.ContinueOnError)
	addr := fs.String("addr", fmt.Sprintf("127.0.0.1:%d", proto.LinkDefaultPort), "world server address (host or host:port)")
	pw := fs.String("password", "", "the server password (or -password-file, or $WILDCALL_PASSWORD)")
	pwFile := fs.String("password-file", "", "read the password from the first line of this file")
	n := fs.Int("n", 8, "number of bots")
	walk := fs.String("walk", "cabin", "where the bots go: cabin (all around the cabin), spread (each its own patch, up to ~1 km out), still (stand at the cabin)")
	seconds := fs.Float64("seconds", 60, "how long each bot stays connected")
	name := fs.String("name", "Bot", "name prefix (bots are called \"<prefix> 1\", \"<prefix> 2\"…)")
	wrong := fs.Bool("wrong", false, "answer with a wrong password (to see the refusal and the back-off)")
	seedEvery := fs.Float64("seed-every", 20, "mean seconds between two seed scatters of one bot (0 = never)")
	obsHz := fs.Int("obs-hz", proto.LinkObsHz, "obs messages per second per bot")
	stagger := fs.Float64("stagger", 0.25, "seconds between two bots' connects")
	every := fs.Float64("every", 10, "seconds between progress lines (0 = none)")
	jsonOut := fs.Bool("json", false, "print the final report as JSON on stdout")
	quiet := fs.Bool("quiet", false, "no progress lines on stderr")
	seed := fs.Int64("rand", 0, "seed of the bots' random choices (0 = from the clock)")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	hp, err := proto.LinkAddr(*addr)
	if err != nil {
		return config{}, fmt.Errorf("-addr: %v", err)
	}
	password := *pw
	if *pwFile != "" {
		b, err := os.ReadFile(*pwFile)
		if err != nil {
			return config{}, fmt.Errorf("-password-file: %v", err)
		}
		password, _, _ = strings.Cut(string(b), "\n")
	}
	if password == "" {
		password = getenv("WILDCALL_PASSWORD")
	}
	if password == "" && !*wrong {
		return config{}, errors.New("no password: give -password, -password-file or WILDCALL_PASSWORD")
	}
	if password != "" {
		if err := linkauth.CheckPassword(password); err != nil {
			return config{}, err
		}
	}
	switch *walk {
	case "cabin", "spread", "still":
	default:
		return config{}, fmt.Errorf("-walk must be cabin, spread or still, not %q", *walk)
	}
	if *n < 1 || *n > 64 {
		return config{}, errors.New("-n must be 1..64")
	}
	if !(*seconds > 0) || *seconds > 86400 {
		return config{}, errors.New("-seconds must be above 0 (at most a day)")
	}
	if *obsHz < proto.LinkObsMinHz || *obsHz > proto.LinkObsHz {
		return config{}, fmt.Errorf("-obs-hz must be %d..%d", proto.LinkObsMinHz, proto.LinkObsHz)
	}
	if *seedEvery < 0 || *stagger < 0 || *every < 0 {
		return config{}, errors.New("-seed-every, -stagger and -every cannot be negative")
	}
	clean, ok := proto.LinkCleanName(*name)
	if !ok {
		return config{}, errors.New("-name is empty")
	}
	return config{
		Addr: hp, Password: password, N: *n, Walk: *walk,
		Duration: secs(*seconds), Name: clean, Wrong: *wrong,
		SeedEvery: secs(*seedEvery), ObsHz: *obsHz, Stagger: secs(*stagger), Every: secs(*every),
		JSON: *jsonOut, Quiet: *quiet, Seed: *seed,
	}, nil
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// logf writes a progress line unless the run is quiet.
func (c config) logf(w io.Writer, format string, a ...any) {
	if c.Quiet || w == nil {
		return
	}
	fmt.Fprintf(w, "%s botclient: %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(format, a...))
}
