//go:build !windows

package main

import "time"

var clockStart = time.Now()

// clock is a time to subtract another clock from.
func clock() time.Duration { return time.Since(clockStart) }
