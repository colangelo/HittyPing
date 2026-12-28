//go:build windows

package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32        = windows.NewLazySystemDLL("kernel32.dll")
	queryCounter    = kernel32.NewProc("QueryPerformanceCounter")
	queryFrequency  = kernel32.NewProc("QueryPerformanceFrequency")
	countsPerSecond = query(queryFrequency)
)

// clock is a time to subtract another clock from. The clock of time.Now moves
// in steps of up to 15.6 ms on Windows, so a fast answer would take 0 or 15 ms
// (#29). This one moves in steps of at most 1 µs.
func clock() time.Duration {
	n := query(queryCounter)
	// The seconds apart, so that n*time.Second does not overflow.
	return time.Duration(n/countsPerSecond*int64(time.Second) + n%countsPerSecond*int64(time.Second)/countsPerSecond)
}

// query reads a number that Windows always has: since XP neither call fails.
func query(p *windows.LazyProc) (n int64) {
	_, _, _ = p.Call(uintptr(unsafe.Pointer(&n)))
	return n
}
