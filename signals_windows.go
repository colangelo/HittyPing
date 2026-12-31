//go:build windows

package main

import "os"

// endSignals is empty on Windows: only Ctrl+C comes from outside.
func endSignals() []os.Signal { return nil }

func endBy(os.Signal) { os.Exit(1) }
