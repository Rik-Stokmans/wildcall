package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// sample keeps round-trip times (ms).
type sample struct{ v []float64 }

func (s *sample) add(x float64) {
	if len(s.v) < 100000 {
		s.v = append(s.v, x)
	}
}

// pct is the p-th percentile (0..100), -1 when empty (JSON has no NaN).
func (s *sample) pct(p float64) float64 {
	if len(s.v) == 0 {
		return -1
	}
	c := append([]float64(nil), s.v...)
	sort.Float64s(c)
	i := int(math.Ceil(p/100*float64(len(c)))) - 1
	return c[max(0, min(i, len(c)-1))]
}

// typeStat counts one message type received.
type typeStat struct {
	N     int   `json:"n"`
	Bytes int64 `json:"bytes"` // raw JSON
}

// botStats is one bot's record. Exported fields go into the JSON report.
type botStats struct {
	Bot         int                `json:"bot"`
	Name        string             `json:"name"`
	PlayerID    uint32             `json:"playerId,omitempty"`
	State       string             `json:"state"`
	Err         string             `json:"error,omitempty"`
	Refusal     *proto.LinkRefused `json:"refusal,omitempty"`
	Server      string             `json:"server,omitempty"`
	SeedText    string             `json:"seedText,omitempty"`
	MaxPlayers  int                `json:"maxPlayers,omitempty"`
	DialMs      float64            `json:"dialMs"`
	HandshakeMs float64            `json:"handshakeMs"` // dial to accepted, without the local key derivation
	KDFMs       float64            `json:"kdfMs"`       // the local PBKDF2 (once per run: the others reuse it)
	ProbeDiff   float64            `json:"probeDiff"`   // m: largest terrain difference at the probe points
	ConnectedS  float64            `json:"connectedS"`

	RawDown  int64 `json:"rawDown"` // bytes of JSON received (whole connection)
	RawUp    int64 `json:"rawUp"`
	MsgsDown int   `json:"msgsDown"`
	MsgsUp   int   `json:"msgsUp"`

	KeyFrames    int `json:"keyFrames"`
	KeyRows      int `json:"keyRows"`
	Deltas       int `json:"deltas"`
	DeltaRows    int `json:"deltaRows"`
	MaxRows      int `json:"maxRows"`
	Gone         int `json:"gone"`
	TicksSkipped int `json:"ticksSkipped"` // birds ticks that never arrived (the server dropped a frame)
	Events       int `json:"events"`
	Flushes      int `json:"flushes"`
	FlushedByMe  int `json:"flushedByMe"`
	OthersSeen   int `json:"othersSeen"` // most other players in one players message

	SeedAsks    int            `json:"seedAsks"`
	LuresOK     int            `json:"luresOk"`
	LureRefused map[string]int `json:"lureRefused,omitempty"`
	Notices     []string       `json:"notices,omitempty"`

	ByType map[string]*typeStat `json:"byType"`

	// Derived at the end (steady state: from accepted to the end).
	DownRawBps  float64 `json:"downRawBps"`
	DownWireBps float64 `json:"downWireBps"`
	UpRawBps    float64 `json:"upRawBps"`
	UpWireBps   float64 `json:"upWireBps"`
	MsgsPerS    float64 `json:"msgsPerS"`
	PingP50     float64 `json:"pingP50Ms"`
	PingP95     float64 `json:"pingP95Ms"`
	SeedP50     float64 `json:"seedAskP50Ms"`
	LureP50     float64 `json:"lureP50Ms"`

	ping, seedRTT, lureRTT sample
	lastNotice             string
	wireInAt, wireOutAt    int64
	wireIn, wireOut        int64
	rawUpAt                int64
}

// report is the whole run.
type report struct {
	Addr     string     `json:"addr"`
	Bots     int        `json:"bots"`
	Walk     string     `json:"walk"`
	Seconds  float64    `json:"seconds"`
	Wrong    bool       `json:"wrong"`
	Linked   int        `json:"linked"`
	Refused  int        `json:"refused"`
	Failed   int        `json:"failed"`
	Dropped  int        `json:"dropped"`
	OK       bool       `json:"ok"`
	Avg      botStats   `json:"avg"` // the mean over the bots that were linked
	Per      []botStats `json:"bots_detail"`
	Warnings []string   `json:"warnings,omitempty"`
}

// run starts the bots (staggered), prints progress and gathers the report.
func run(ctx context.Context, cfg config, log io.Writer) report {
	sh := &shared{cfg: cfg}
	bots := make([]*bot, cfg.N)
	for i := range bots { // all made before progress() reads them
		bots[i] = newBot(i, sh)
	}
	var wg sync.WaitGroup
	start := time.Now()
	stopProgress := make(chan struct{})
	if cfg.Every > 0 && !cfg.Quiet {
		go progress(cfg, log, bots, start, stopProgress)
	}
	cfg.logf(log, "%d bot(s) → ws://%s%s for %s (walk %s)", cfg.N, cfg.Addr, proto.LinkPath, cfg.Duration, cfg.Walk)
	for i := range bots {
		if i > 0 && cfg.Stagger > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(cfg.Stagger):
			}
		}
		b := bots[i]
		if ctx.Err() != nil {
			b.fail(stateCanceled, "interrupted before connecting")
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.run(ctx)
			b.mu.Lock()
			st := b.st
			b.mu.Unlock()
			switch st.State {
			case stateRefused:
				r := st.Refusal
				cfg.logf(log, "%s: refused %s (%q, retry after %.0f s)", st.Name, r.Reason, r.Text, r.RetryAfter)
			case stateFailed, stateDropped:
				cfg.logf(log, "%s: %s: %s", st.Name, st.State, st.Err)
			}
		}()
	}
	wg.Wait()
	close(stopProgress)
	return gather(cfg, bots)
}

// progress prints one line every cfg.Every while the bots run.
func progress(cfg config, log io.Writer, bots []*bot, start time.Time, stop <-chan struct{}) {
	t := time.NewTicker(cfg.Every)
	defer t.Stop()
	type prev struct{ raw, wire int64 }
	last := map[int]prev{}
	lastT := time.Now()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			dt := now.Sub(lastT).Seconds()
			lastT = now
			var linked int
			var raw, wire float64
			var rows, frames int
			var ping sample
			for _, b := range bots {
				b.mu.Lock()
				if b.st.State == stateLinked {
					linked++
					p := last[b.idx]
					var in int64
					if b.cc != nil {
						in = b.cc.in.Load()
					}
					raw += float64(b.st.RawDown-p.raw) / dt
					wire += float64(in-p.wire) / dt
					last[b.idx] = prev{b.st.RawDown, in}
					rows += b.st.KeyRows + b.st.DeltaRows
					frames += b.st.KeyFrames + b.st.Deltas
					ping.v = append(ping.v, b.st.ping.v...)
				}
				b.mu.Unlock()
			}
			if linked == 0 {
				cfg.logf(log, "t=%3.0fs  no bot linked", now.Sub(start).Seconds())
				continue
			}
			cfg.logf(log, "t=%3.0fs  linked %d/%d  per bot down %s raw, %s wire  rows/frame %.0f  ping p50 %.1f ms",
				now.Sub(start).Seconds(), linked, len(bots), kb(raw/float64(linked)), kb(wire/float64(linked)),
				float64(rows)/math.Max(1, float64(frames)), ping.pct(50))
		}
	}
}

// gather finishes every bot's derived numbers and the averages.
func gather(cfg config, bots []*bot) report {
	rep := report{Addr: cfg.Addr, Bots: cfg.N, Walk: cfg.Walk, Seconds: cfg.Duration.Seconds(), Wrong: cfg.Wrong}
	var linked []botStats
	for _, b := range bots {
		b.mu.Lock()
		st := b.st
		b.mu.Unlock()
		if st.ConnectedS > 0 {
			s := st.ConnectedS
			st.DownWireBps = float64(st.wireIn) / s
			st.UpWireBps = float64(st.wireOut) / s
			st.UpRawBps = float64(st.RawUp-st.rawUpAt) / s
			st.DownRawBps = float64(st.RawDown) / s // accepted is the only pre-link message: negligible
			st.MsgsPerS = float64(st.MsgsDown) / s
		}
		st.PingP50, st.PingP95 = st.ping.pct(50), st.ping.pct(95)
		st.SeedP50, st.LureP50 = st.seedRTT.pct(50), st.lureRTT.pct(50)
		switch st.State {
		case stateDone, stateCanceled:
			rep.Linked++
			linked = append(linked, st)
		case stateDropped:
			rep.Dropped++
			linked = append(linked, st)
		case stateRefused:
			rep.Refused++
		default:
			rep.Failed++
		}
		if st.ProbeDiff > proto.LinkProbeTol {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: the server's world differs from this tool's by %.2f m at a probe point (different build): heights are off", st.Name, st.ProbeDiff))
		}
		rep.Per = append(rep.Per, st)
	}
	rep.Avg = average(linked)
	if cfg.Wrong {
		rep.OK = rep.Refused == cfg.N
	} else {
		rep.OK = rep.Linked == cfg.N
	}
	return rep
}

func average(list []botStats) botStats {
	a := botStats{Name: "average", ByType: map[string]*typeStat{}}
	if len(list) == 0 {
		return a
	}
	n := float64(len(list))
	mean := func(get func(botStats) float64) float64 { // over the bots that have a value (>= 0)
		var s float64
		var k int
		for _, b := range list {
			if v := get(b); v >= 0 {
				s += v
				k++
			}
		}
		if k == 0 {
			return -1
		}
		return s / float64(k)
	}
	for _, b := range list {
		a.DownRawBps += b.DownRawBps / n
		a.DownWireBps += b.DownWireBps / n
		a.UpRawBps += b.UpRawBps / n
		a.UpWireBps += b.UpWireBps / n
		a.MsgsPerS += b.MsgsPerS / n
		a.HandshakeMs += b.HandshakeMs / n
		a.ConnectedS += b.ConnectedS / n
		a.KeyFrames += b.KeyFrames
		a.KeyRows += b.KeyRows
		a.Deltas += b.Deltas
		a.DeltaRows += b.DeltaRows
		a.MaxRows = max(a.MaxRows, b.MaxRows)
		a.TicksSkipped += b.TicksSkipped
		a.Events += b.Events
		a.Flushes += b.Flushes
		a.FlushedByMe += b.FlushedByMe
		a.LuresOK += b.LuresOK
		a.SeedAsks += b.SeedAsks
		a.OthersSeen = max(a.OthersSeen, b.OthersSeen)
		for k, t := range b.ByType {
			x := a.ByType[k]
			if x == nil {
				x = &typeStat{}
				a.ByType[k] = x
			}
			x.N += t.N
			x.Bytes += t.Bytes
		}
	}
	a.PingP50 = mean(func(b botStats) float64 { return b.PingP50 })
	a.PingP95 = mean(func(b botStats) float64 { return b.PingP95 })
	a.SeedP50 = mean(func(b botStats) float64 { return b.SeedP50 })
	a.LureP50 = mean(func(b botStats) float64 { return b.LureP50 })
	return a
}

// write prints the human report.
func (r report) write(w io.Writer) {
	fmt.Fprintf(w, "\nWildcall link load test: %d bot(s) at %s, walk %s, %.0f s each\n", r.Bots, r.Addr, r.Walk, r.Seconds)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "bot\tid\tstate\thandshake ms\tdown raw/s\tdown wire/s\tup wire/s\tmsg/s\trows key\trows delta\tping p50/p95 ms\tseed ms\tlures\t")
	for _, b := range r.Per {
		id := "-"
		if b.PlayerID > 0 {
			id = fmt.Sprint(b.PlayerID)
		}
		lures := fmt.Sprint(b.LuresOK)
		if n := sumMap(b.LureRefused); n > 0 {
			lures += fmt.Sprintf(" (+%d no)", n)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%.0f\t%s\t%s\t%s\t%.1f\t%s\t%s\t%s/%s\t%s\t%s\t\n",
			b.Name, id, b.State, b.HandshakeMs, kb(b.DownRawBps), kb(b.DownWireBps), kb(b.UpWireBps), b.MsgsPerS,
			per(b.KeyRows, b.KeyFrames), per(b.DeltaRows, b.Deltas), num(b.PingP50), num(b.PingP95), num(b.SeedP50), lures)
	}
	_ = tw.Flush()
	for _, b := range r.Per {
		if b.Refusal != nil {
			fmt.Fprintf(w, "  %s refused: %s - %q", b.Name, b.Refusal.Reason, b.Refusal.Text)
			if b.Refusal.RetryAfter > 0 {
				fmt.Fprintf(w, " (retry after %.0f s)", b.Refusal.RetryAfter)
			}
			fmt.Fprintln(w)
		}
		if b.Err != "" && b.Refusal == nil {
			fmt.Fprintf(w, "  %s: %s\n", b.Name, b.Err)
		}
		for _, n := range b.Notices {
			fmt.Fprintf(w, "  %s notice %s\n", b.Name, n)
		}
		if len(b.LureRefused) > 0 {
			fmt.Fprintf(w, "  %s lures refused: %v\n", b.Name, b.LureRefused)
		}
	}
	a := r.Avg
	if r.Linked+r.Dropped > 0 {
		fmt.Fprintf(w, "\nPer linked player (mean of %d): down %s raw, %s on the wire; up %s on the wire; %.1f messages/s\n",
			r.Linked+r.Dropped, kb(a.DownRawBps), kb(a.DownWireBps), kb(a.UpWireBps), a.MsgsPerS)
		fmt.Fprintf(w, "Birds: %s rows per key frame, %s per delta, at most %d in one frame; %d ticks skipped in all\n",
			per(a.KeyRows, a.KeyFrames), per(a.DeltaRows, a.Deltas), a.MaxRows, a.TicksSkipped)
		fmt.Fprintf(w, "Round trips: ping p50 %s / p95 %s ms, seedAsk p50 %s ms, lure p50 %s ms; handshake %.0f ms (+ the KDF once, %.0f ms)\n",
			num(a.PingP50), num(a.PingP95), num(a.SeedP50), num(a.LureP50), a.HandshakeMs, maxKDF(r.Per))
		fmt.Fprintf(w, "Events %d (flushes %d, %d by the bots themselves); other players seen at once: up to %d\n",
			a.Events, a.Flushes, a.FlushedByMe, a.OthersSeen)
		fmt.Fprintf(w, "Raw bytes received by type (share of all):")
		var total int64
		keys := make([]string, 0, len(a.ByType))
		for k, t := range a.ByType {
			keys = append(keys, k)
			total += t.Bytes
		}
		sort.Slice(keys, func(i, j int) bool { return a.ByType[keys[i]].Bytes > a.ByType[keys[j]].Bytes })
		var parts []string
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s %.0f%%", k, 100*float64(a.ByType[k].Bytes)/math.Max(1, float64(total))))
		}
		fmt.Fprintf(w, " %s\n", strings.Join(parts, ", "))
	}
	fmt.Fprintf(w, "\nlinked %d, refused %d, failed %d, dropped %d of %d", r.Linked, r.Refused, r.Failed, r.Dropped, r.Bots)
	if r.OK {
		fmt.Fprintln(w, ": OK")
	} else {
		fmt.Fprintln(w, ": NOT OK")
	}
	for _, s := range r.Warnings {
		fmt.Fprintln(w, "warning:", s)
	}
}

func maxKDF(list []botStats) float64 {
	var m float64
	for _, b := range list {
		m = math.Max(m, b.KDFMs)
	}
	return m
}

func sumMap(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func per(rows, frames int) string {
	if frames == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f", float64(rows)/float64(frames))
}

func num(v float64) string {
	if v < 0 || math.IsNaN(v) {
		return "-"
	}
	if v < 10 {
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.0f", v)
}

// kb formats bytes per second.
func kb(bps float64) string {
	switch {
	case math.IsNaN(bps):
		return "-"
	case bps >= 1000:
		return fmt.Sprintf("%.1f kB", bps/1000)
	}
	return fmt.Sprintf("%.0f B", bps)
}
