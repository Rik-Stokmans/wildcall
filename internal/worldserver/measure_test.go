package worldserver

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// TestMeasure measures what the world server costs (docs/contract.md MP.3
// "Bandwidth", MP.6 "CPU budget"): per-player bytes/s on the wire and raw, and the
// server's ms/tick, with 1, 4 and 8 headless players walking slowly (a) each in a
// different place and (b) all at the cabin. It takes a couple of minutes, so it runs
// only with WILDCALL_MEASURE=1:
//
//	WILDCALL_MEASURE=1 go test -run TestMeasure -v ./internal/worldserver
//
// With WILDCALL_MEASURE_BIN=<built wildcall> it also runs that binary as the server
// and reports its process CPU (ps) over the window.
func TestMeasure(t *testing.T) {
	if os.Getenv("WILDCALL_MEASURE") == "" {
		t.Skip("set WILDCALL_MEASURE=1 to measure")
	}
	window := 20 * time.Second
	if v, err := strconv.Atoi(os.Getenv("WILDCALL_MEASURE_SECONDS")); err == nil && v > 0 {
		window = time.Duration(v) * time.Second
	}
	for _, spread := range []bool{true, false} {
		for _, n := range []int{1, 4, 8} {
			name := fmt.Sprintf("%d-at-cabin", n)
			if spread {
				name = fmt.Sprintf("%d-spread", n)
			}
			t.Run(name, func(t *testing.T) { measureOnce(t, n, spread, window) })
		}
	}
}

// spot is where bot i walks: around the cabin, or 600 m apart around it.
func spot(w *world.World, i int, spread bool) (x, z float32) {
	sp, _ := w.Spawn()
	if !spread {
		a := float64(i) * 2 * math.Pi / 8
		return sp.X + float32(8*math.Cos(a)), sp.Z + float32(8*math.Sin(a))
	}
	if i == 0 {
		return sp.X, sp.Z
	}
	a := float64(i-1) * 2 * math.Pi / 7
	return sp.X + float32(600*math.Cos(a)), sp.Z + float32(600*math.Sin(a))
}

func measureOnce(t *testing.T, n int, spread bool, window time.Duration) {
	var addr string
	var srv *testServer
	var ticks []float64
	var tmu sync.Mutex
	var pid int
	if bin := os.Getenv("WILDCALL_MEASURE_BIN"); bin != "" {
		addr, pid = startBinary(t, bin)
	} else {
		srv = startServer(t, "", func(o *Options) {
			o.OnTick = func(_ uint32, ms float64) {
				tmu.Lock()
				ticks = append(ticks, ms)
				tmu.Unlock()
			}
		})
		addr = srv.Addr()
	}
	w := cachedWorld(world.SeedFromText("wren"))
	bots := make([]*client, n)
	for i := range bots {
		bots[i] = connect(t, addr, "Bot "+strconv.Itoa(i+1))
		defer bots[i].close()
	}
	stop := make(chan struct{})
	start := time.Now()
	for i, c := range bots {
		cx, cz := spot(w, i, spread)
		go c.pump(func() proto.LinkObs {
			// A slow walk on a 15 m circle (a lap a minute), with pauses.
			el := time.Since(start).Seconds()
			a := el*2*math.Pi/60 + float64(i)
			o := obsAt(w, cx+float32(15*math.Cos(a)), cz+float32(15*math.Sin(a)))
			if int(el/10)%2 == 0 {
				o.Move, o.Speed, o.Still = "walk", 1.6, 0
			}
			o.Yaw = float32(a)
			return o
		}, stop)
		go func(c *client) { // the test reads nothing: drain
			for {
				select {
				case <-c.msgs:
				case <-c.done:
					return
				case <-stop:
					return
				}
			}
		}(c)
	}
	time.Sleep(3 * time.Second) // settle: first key frames, cells filled
	type snap struct{ wire, raw int64 }
	before := make([]snap, n)
	for i, c := range bots {
		before[i] = snap{c.wireIn.Load(), c.rawIn.Load()}
	}
	byType0 := typeBytes(bots)
	cpu0 := psCPU(pid)
	tmu.Lock()
	ticks = ticks[:0]
	tmu.Unlock()
	t0 := time.Now()
	time.Sleep(window)
	el := time.Since(t0).Seconds()
	cpu1 := psCPU(pid)
	close(stop)
	var wire, raw []float64
	for i, c := range bots {
		wire = append(wire, float64(c.wireIn.Load()-before[i].wire)/el)
		raw = append(raw, float64(c.rawIn.Load()-before[i].raw)/el)
	}
	byType1 := typeBytes(bots)
	var parts []string
	for k, v := range byType1 {
		if d := float64(v-byType0[k]) / el / float64(n); d >= 1 {
			parts = append(parts, fmt.Sprintf("%s %.1f", k, d/1000))
		}
	}
	sort.Strings(parts)
	line := fmt.Sprintf("players=%d spread=%v: wire %.1f kB/s per player (max %.1f), raw %.1f kB/s (max %.1f); raw by type kB/s: %s",
		n, spread, mean(wire)/1000, maxf(wire)/1000, mean(raw)/1000, maxf(raw)/1000, strings.Join(parts, ", "))
	if srv != nil {
		tmu.Lock()
		ts := append([]float64(nil), ticks...)
		tmu.Unlock()
		sort.Float64s(ts)
		if len(ts) > 0 {
			line += fmt.Sprintf("; server ms/tick mean %.2f p95 %.2f max %.2f over %d ticks (%.1f%% of one core)",
				mean(ts), ts[len(ts)*95/100], ts[len(ts)-1], len(ts), mean(ts)*float64(len(ts))/el/10)
		}
	}
	if pid != 0 && cpu0 >= 0 && cpu1 >= 0 {
		line += fmt.Sprintf("; server process CPU %.1f%% of one core", (cpu1-cpu0)/el*100)
	}
	t.Log(line)
}

func typeBytes(bots []*client) map[string]int64 {
	m := map[string]int64{}
	for _, c := range bots {
		c.bytesBy.Range(func(k, v any) bool {
			m[k.(string)] += v.(interface{ Load() int64 }).Load()
			return true
		})
	}
	return m
}

func mean(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(max(len(v), 1))
}

func maxf(v []float64) float64 {
	m := 0.0
	for _, x := range v {
		m = math.Max(m, x)
	}
	return m
}

// startBinary runs a built wildcall as the world server and returns its address.
func startBinary(t *testing.T, bin string) (string, int) {
	dir := t.TempDir()
	pw := filepath.Join(dir, "pw.txt")
	os.WriteFile(pw, []byte(testPassword+"\n"), 0o600)
	cmd := exec.Command(bin, "-server", "-listen", "127.0.0.1:0", "-state", filepath.Join(dir, "state"), "-seed", "wren", "-password-file", pw)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Signal(syscall.SIGTERM)
		cmd.Wait()
	})
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if a, ok := strings.CutPrefix(sc.Text(), "WILDCALL_SERVER_LISTENING "); ok {
			go func() {
				for sc.Scan() {
				}
			}()
			return a, cmd.Process.Pid
		}
	}
	t.Fatal("the server never listened")
	return "", 0
}

// psCPU is a process's CPU time in seconds (ps), or -1.
func psCPU(pid int) float64 {
	if pid == 0 {
		return -1
	}
	out, err := exec.Command("ps", "-o", "time=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return -1
	}
	s := strings.TrimSpace(string(out)) // [[hh:]mm:]ss.cc
	total := 0.0
	for _, part := range strings.Split(s, ":") {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return -1
		}
		total = total*60 + v
	}
	return total
}
