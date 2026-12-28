package main

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
)

// wait lasts at least d by clock. On Windows time.Sleep can end up to one step
// of its own clock too early.
func wait(d time.Duration) {
	start := clock()
	if runtime.GOOS != "windows" {
		time.Sleep(d)
	}
	for clock()-start < d {
		runtime.Gosched()
	}
}

// A request that takes 5 ms shows 5 ms. With the clock of time.Now it showed 0
// or 15 on Windows (#29). The fastest of 20 counts, as a busy machine makes
// some slower. Not parallel, for the same reason.
func TestClock_FastAnswer(t *testing.T) {
	const delay, limit = 5 * time.Millisecond, 8 * time.Millisecond
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { wait(delay) }))
	defer s.Close()
	c := createClient(protoHTTP1, 5*time.Second, false)
	fastest := time.Hour
	for range 20 {
		r := measureRTT(c, s.URL, protoHTTP1)
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.rtt < delay {
			t.Errorf("an answer after %v took %v", delay, r.rtt)
		}
		fastest = min(fastest, r.rtt)
	}
	if fastest > limit {
		t.Errorf("the fastest answer took %v; want %v to %v", fastest, delay, limit)
	}
}

func TestClock(t *testing.T) {
	// Fine: it moves on within much less than a millisecond.
	smallest := time.Hour
	for range 100 {
		start, now := clock(), clock()
		for now == start {
			now = clock()
		}
		if now < start {
			t.Fatalf("the clock went back from %v to %v", start, now)
		}
		smallest = min(smallest, now-start)
	}
	if smallest > 100*time.Microsecond {
		t.Errorf("the clock moves in steps of %v; want at most 100 µs", smallest)
	}
	// Right: it runs as fast as the clock of the system, whose steps on Windows
	// are up to 15.6 ms.
	wall, start := time.Now(), clock()
	time.Sleep(300 * time.Millisecond)
	if got, want := clock()-start, time.Since(wall); (got - want).Abs() > 20*time.Millisecond {
		t.Errorf("%v went by; the clock says %v", want, got)
	}
}
