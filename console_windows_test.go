//go:build windows

package main

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// needsConsole skips a test when the tests run without a console.
func needsConsole(t *testing.T) *os.File {
	t.Helper()
	console, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no console here: %v", err)
	}
	t.Cleanup(func() { _ = console.Close() })
	return console
}

// Ctrl+Break reaches one program with its group, Ctrl+C would reach the tests as
// well. Go turns both into os.Interrupt.
func TestInterrupt_Windows(t *testing.T) {
	needsConsole(t)
	for _, tc := range []struct {
		name  string
		args  []string
		check func(t *testing.T, stdout string)
	}{
		{"lines", nil, func(t *testing.T, stdout string) {
			if strings.Count(stdout, "hp statistics ---") != 1 || !strings.Contains(stdout, "100% loss") {
				t.Errorf("want one summary, got:\n%s", stdout)
			}
		}},
		{"json", []string{"--json"}, func(t *testing.T, stdout string) { readJSON(t, stdout) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hp := &runningHP{cmd: hpCommand(nil, append(tc.args, "-1", "-i", "50ms", closedPort(t))...), ended: func() {}}
			hp.cmd.Stdout, hp.cmd.Stderr = &hp.out, &hp.errOut
			hp.cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
			hp.out.drawn = make(chan struct{})
			hp.start(t)
			if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(hp.cmd.Process.Pid)); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code := hp.wait()
			if code != 0 {
				t.Fatalf("exit %d, stderr:\n%s", code, stderr)
			}
			tc.check(t, stdout)
		})
	}
}

// screen returns the text in the window of the console, one line per row.
func screen(t *testing.T, console windows.Handle) string {
	t.Helper()
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(console, &info); err != nil {
		t.Fatal(err)
	}
	read := windows.NewLazySystemDLL("kernel32.dll").NewProc("ReadConsoleOutputCharacterW")
	var text strings.Builder
	row := make([]uint16, info.Size.X)
	for y := info.Window.Top; y <= info.Window.Bottom; y++ {
		var n uint32
		at := uintptr(uint32(uint16(y)) << 16) // a COORD by value: column 0, row y
		if ok, _, err := read.Call(uintptr(console), uintptr(unsafe.Pointer(&row[0])), uintptr(len(row)), at, uintptr(unsafe.Pointer(&n))); ok == 0 {
			t.Fatal(err)
		}
		text.WriteString(strings.TrimRight(windows.UTF16ToString(row[:n]), " ") + "\n")
	}
	return text.String()
}

// In a console that does not act on escape codes by itself, as the old one, hp
// switches them on, draws the bar, and leaves the console as it was.
func TestConsole_Bar(t *testing.T) {
	out := needsConsole(t)
	console := windows.Handle(out.Fd())
	var found uint32
	if err := windows.GetConsoleMode(console, &found); err != nil {
		t.Skipf("no console here: %v", err)
	}
	t.Cleanup(func() { _ = windows.SetConsoleMode(console, found) })
	off := found &^ windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if err := windows.SetConsoleMode(console, off); err != nil {
		t.Fatal(err)
	}

	cmd := hpCommand(nil, "-1", "-c", "5", "-i", "50ms", "127.0.0.1:1")
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	var after uint32
	if err := windows.GetConsoleMode(console, &after); err != nil || after != off {
		t.Errorf("console mode %#x after hp (%v); want %#x as before", after, err, off)
	}
	text := screen(t, console)
	text = text[max(0, strings.LastIndex(text, "HittyPing (v")):]
	if !strings.Contains(text, "\n!!!!!\n") || !strings.Contains(text, "5/5 (100%) lost;") || strings.Contains(text, "[0m") {
		t.Errorf("want the bar and the stats line without codes, the console shows:\n%s", text)
	}
}
