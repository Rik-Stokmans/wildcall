package worldserver

import (
	"math"
	"sync"
	"time"
)

// guard rate-limits wrong passwords per remote IP (docs/contract.md MP.4): after
// the n-th wrong password within guardWindow, the next attempt is refused until
// min(2^(n-1), 60) s have passed; the guardBlockAt-th wrong password within the
// window blocks the IP for guardBlockFor. A correct password clears the record.
// At most guardMaxIPs are tracked (the longest unseen is forgotten first).
const (
	guardWindow   = 15 * time.Minute
	guardBlockAt  = 10
	guardBlockFor = 15 * time.Minute
	guardMaxIPs   = 1024
	guardMaxBack  = 60 * time.Second

	// The burst rule: guardBurstAt wrong passwords within guardBurstWindow block the
	// IP for guardBurstBlock (brute force from one address: at most ~5 tries a minute).
	guardBurstAt     = 5
	guardBurstWindow = time.Minute
	guardBurstBlock  = 5 * time.Minute
)

type ipRecord struct {
	fails []time.Time // wrong passwords within the window, oldest first
	until time.Time   // no attempt before this (back-off or block)
	block bool        // until is a full block
	seen  time.Time
}

type guard struct {
	mu  sync.Mutex
	ips map[string]*ipRecord
	now func() time.Time
}

func newGuard(now func() time.Time) *guard {
	return &guard{ips: map[string]*ipRecord{}, now: now}
}

// check reports whether an attempt from ip may go ahead now; when it may not,
// wait is how long until it may and blocked tells a full block from a back-off.
// unblocked is true once, for the first attempt after a full block ran out (log it).
func (g *guard) check(ip string) (ok bool, wait time.Duration, blocked, unblocked bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.ips[ip]
	if r == nil {
		return true, 0, false, false
	}
	now := g.now()
	r.seen = now
	if now.Before(r.until) {
		return false, r.until.Sub(now), r.block, false
	}
	unblocked, r.block = r.block, false
	return true, 0, false, unblocked
}

// fail records a wrong password. It returns the back-off now in force and whether
// this failure started a full block (log it).
func (g *guard) fail(ip string) (wait time.Duration, nowBlocked bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	r := g.ips[ip]
	if r == nil {
		if len(g.ips) >= guardMaxIPs {
			g.evict()
		}
		r = &ipRecord{}
		g.ips[ip] = r
	}
	r.seen = now
	keep := r.fails[:0]
	for _, t := range r.fails {
		if now.Sub(t) < guardWindow {
			keep = append(keep, t)
		}
	}
	r.fails = append(keep, now)
	n := len(r.fails)
	if n >= guardBlockAt {
		r.until, r.block = now.Add(guardBlockFor), true
		r.fails = r.fails[:0]
		return guardBlockFor, true
	}
	recent := 0
	for _, t := range r.fails {
		if now.Sub(t) < guardBurstWindow {
			recent++
		}
	}
	if recent >= guardBurstAt {
		r.until, r.block = now.Add(guardBurstBlock), true
		r.fails = r.fails[:0]
		return guardBurstBlock, true
	}
	back := time.Duration(math.Pow(2, float64(n-1))) * time.Second
	if back > guardMaxBack {
		back = guardMaxBack
	}
	r.until, r.block = now.Add(back), false
	return back, false
}

// ok records a correct password: the IP's record is cleared.
func (g *guard) ok(ip string) {
	g.mu.Lock()
	delete(g.ips, ip)
	g.mu.Unlock()
}

// evict forgets the record seen longest ago (the caller holds mu).
func (g *guard) evict() {
	var oldest string
	var at time.Time
	first := true
	for ip, r := range g.ips {
		if first || r.seen.Before(at) {
			oldest, at, first = ip, r.seen, false
		}
	}
	delete(g.ips, oldest)
}

// tracked is the number of IPs with a record (tests).
func (g *guard) tracked() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.ips)
}
