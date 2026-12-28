package main

import (
	"strings"
	"testing"
)

// What each output flag shows: the header, the legend, the live line, the summary.
func TestOutputFlags(t *testing.T) {
	t.Parallel()
	const (
		header  = "HittyPing (v" + version + ") 127.0.0.1:1 (HTTP/1.1)"
		legend  = "Legend: "
		live    = "last: 0ms"
		summary = "--- 127.0.0.1:1 hp statistics ---"
	)
	for _, tc := range []struct {
		flags string
		want  []string
	}{
		{"", []string{header, live, summary}},
		{"--legend", []string{header, legend + "▁▂▃<150ms ▄▅<400ms ▆▇█>=400ms !fail", live, summary}},
		{"--legend -b", []string{header, legend + "⡀⡄<150ms ⡆<400ms ⡇>=400ms !fail (2x density)", live, summary}},
		{"--legend -b --fail-style dots", []string{header, legend + "⡀⡄<150ms ⡆<400ms ⡇>=400ms ⣿fail", live, summary}},
		{"--legend -g 50 -y 90", []string{header, legend + "▁▂▃<50ms ▄▅<90ms ▆▇█>=90ms !fail", live, summary}},
		{"--noheader --legend", []string{legend, live, summary}},
		{"--legend -q", []string{live, summary}},
		{"--legend -Q", []string{live}},
	} {
		t.Run(tc.flags, func(t *testing.T) {
			stdout, stderr, code := runHPInTerminal(t, nil, append(strings.Fields(tc.flags), "-1", "-c", "1", "127.0.0.1:1")...)
			if code != 0 || stderr != "" {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			text := ansiEscape.ReplaceAllString(stdout, "")
			for _, part := range []string{header, legend, live, summary} {
				want := false
				for _, w := range tc.want {
					want = want || strings.HasPrefix(w, part)
				}
				if got := strings.Contains(text, part); got != want {
					t.Errorf("%q shown: %v; want %v, in:\n%s", part, got, want, text)
				}
			}
			for _, w := range tc.want {
				if !strings.Contains(text, w) {
					t.Errorf("no %q in:\n%s", w, text)
				}
			}
		})
	}
}

// In both modes every request is on the bar, also in a run of an odd number.
func TestBar_LostRequests(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		flags, env, mark string
		cells            int
	}{
		{"", "", "!", 5},
		{"-b", "", "!", 3},
		{"-b --fail-style dots", "", "⣿", 3},
		{"-b", "HP_FAIL_STYLE=dots", "⣿", 3},
		{"-b --fail-style bang", "HP_FAIL_STYLE=dots", "!", 3},
	} {
		stdout, _, code := runHPInTerminal(t, []string{tc.env}, append(strings.Fields(tc.flags), "-1", "-Q", "-i", "10ms", "-c", "5", "127.0.0.1:1")...)
		if n := strings.Count(stdout, tc.mark); code != 0 || n != tc.cells {
			t.Errorf("%s %s: exit %d, %d times %q; want %d", tc.env, tc.flags, code, n, tc.mark, tc.cells)
		}
	}
}

func TestOutput_WithoutARun(t *testing.T) {
	t.Parallel()
	stdout, _, code := runHP(t, nil, "--version")
	if code != 0 || stdout != "hp (hittyping) version "+version+"\n" {
		t.Errorf("--version: exit %d, %q", code, stdout)
	}
	stdout, _, code = runHP(t, nil, "--skill")
	if code != 0 || stdout != skillText {
		t.Errorf("--skill: exit %d, %d bytes; want the %d bytes of the skill", code, len(stdout), len(skillText))
	}
	for _, args := range [][]string{{"--fail-style", "blue"}, {}} {
		stdout, stderr, code := runHP(t, []string{"HP_FAIL_STYLE=red"}, append(args, "127.0.0.1:1")...)
		if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "Error: invalid fail style") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 1, invalid fail style", args, code, stdout, stderr)
		}
	}
}
