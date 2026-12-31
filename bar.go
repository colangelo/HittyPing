package main

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// ANSI colors and bold, empty after noColors.
var (
	green  = "\033[32m"
	yellow = "\033[33m"
	red    = "\033[31m"
	purple = "\033[35m"
	gray   = "\033[90m"
	bold   = "\033[1m"
	reset  = "\033[0m"
)

func noColors() {
	green, yellow, red, purple, gray, bold, reset = "", "", "", "", "", "", ""
	// Without its color ⣿ is also what two very slow answers look like.
	brailleFail = failBang
}

const (
	clearLn    = "\033[K"
	up         = "\033[A"
	down       = "\033[B"
	col0       = "\033[0G"
	hideCur    = "\033[?25l"
	showCur    = "\033[?25h"
	steadyCur  = "\033[2 q" // DECSCUSR: steady block cursor
	defaultCur = "\033[0 q" // DECSCUSR: reset to terminal default
)

// Unicode block characters for visualization
var blocks = []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}

// Braille dot patterns for left column (dots 1,2,3,7) - 5 height levels (0-4)
var brailleLeft = []rune{0x00, 0x40, 0x44, 0x46, 0x47}

// Braille dot patterns for right column (dots 4,5,6,8) - 5 height levels (0-4)
var brailleRight = []rune{0x00, 0x80, 0xA0, 0xB0, 0xB8}

// Configurable thresholds (ms)
var (
	minLatency      int64 = 0 // baseline for smallest block
	greenThreshold  int64 = 150
	yellowThreshold int64 = 400
)

// failStyle selects how a failed request is drawn in braille mode.
// Block mode always draws a red "!".
type failStyle int

const (
	failBang failStyle = iota // red "!", as in block mode
	failDots                  // purple full cell ⣿
)

var failStyleNames = map[string]failStyle{"dots": failDots, "bang": failBang}

var brailleFail = failBang

// failMark is the braille cell for a lost request. It takes the whole cell, so
// a single loss in a pair is never hidden behind the request that answered.
func failMark() string {
	if brailleFail == failDots {
		return purple + bold + "⣿" + reset
	}
	return red + bold + "!" + reset
}

// blockCell renders one request as a block.
func blockCell(r result) string {
	if r.err != nil {
		return red + bold + "!" + reset
	}
	return getBlock(r.rtt)
}

// getBrailleHalf renders one request in the left column of a braille cell.
func getBrailleHalf(rtt time.Duration) string {
	h := getBrailleHeight(rtt)
	if h < 0 {
		return failMark()
	}
	return getColorForRTT(rtt) + string(rune(0x2800)+brailleLeft[h]) + reset
}

// getBrailleHeight returns a height level (1-4) for braille rendering
// Minimum is 1 to ensure at least one dot is always visible
func getBrailleHeight(rtt time.Duration) int {
	if rtt < 0 {
		return -1 // failure
	}
	ms := rtt.Milliseconds()

	if ms < greenThreshold {
		// Green zone: heights 1-2
		progress := ms - minLatency
		span := greenThreshold - minLatency
		if span > 0 && progress > span/2 {
			return 2
		}
		return 1
	} else if ms < yellowThreshold {
		// Yellow zone: height 3
		return 3
	} else {
		// Red zone: height 4
		return 4
	}
}

// getColorForRTT returns the ANSI color for a given RTT
func getColorForRTT(rtt time.Duration) string {
	if rtt < 0 {
		return red + bold
	}
	ms := rtt.Milliseconds()
	if ms < greenThreshold {
		return green
	} else if ms < yellowThreshold {
		return yellow
	}
	return red
}

// getBrailleChar returns a braille character combining two RTT values
// leftRTT is the first (older) reading, rightRTT is the second (newer)
// Returns the character with appropriate color
func getBrailleChar(leftRTT, rightRTT time.Duration) string {
	leftHeight := getBrailleHeight(leftRTT)
	rightHeight := getBrailleHeight(rightRTT)

	if leftHeight < 0 || rightHeight < 0 {
		return failMark()
	}

	// Build braille character
	char := rune(0x2800) + brailleLeft[leftHeight] + brailleRight[rightHeight]

	// Color based on worse (higher) latency
	color := getColorForRTT(leftRTT)
	if rightRTT > leftRTT {
		color = getColorForRTT(rightRTT)
	}

	return color + string(char) + reset
}

func getBlock(rtt time.Duration) string {
	ms := rtt.Milliseconds()

	var idx int
	var color string

	if ms < greenThreshold {
		// Green zone: blocks 0-2 (▁▂▃), scaled from minLatency
		color = green
		if ms <= minLatency {
			idx = 0
		} else {
			progress := ms - minLatency
			span := greenThreshold - minLatency
			if span > 0 {
				idx = int(progress * 3 / span)
			}
			if idx > 2 {
				idx = 2
			}
		}
	} else if ms < yellowThreshold {
		// Yellow zone: blocks 3-4 (▄▅)
		color = yellow
		progress := ms - greenThreshold
		span := yellowThreshold - greenThreshold
		if span > 0 {
			idx = 3 + int(progress*2/span)
		} else {
			idx = 3
		}
		if idx > 4 {
			idx = 4
		}
	} else {
		// Red zone: blocks 5-7 (▆▇█)
		color = red
		// Scale red from yellowThreshold to 2x yellowThreshold
		progress := ms - yellowThreshold
		span := yellowThreshold // red zone spans another yellowThreshold worth
		if span > 0 {
			idx = 5 + int(progress*3/span)
		} else {
			idx = 5
		}
		if idx > 7 {
			idx = 7
		}
	}

	if idx < 0 {
		idx = 0
	}

	return color + blocks[idx] + reset
}

// runeWidth is 2 for all that may be wide, from Hangul on. A name that takes less
// than was counted leaves a gap; one that takes more would break its row.
func runeWidth(r rune) int {
	if r >= 0x1100 {
		return 2
	}
	return 1
}

func textWidth(s string) (n int) {
	for _, r := range s {
		n += runeWidth(r)
	}
	return n
}

func padded(s string, width int) string { return s + strings.Repeat(" ", max(0, width-textWidth(s))) }

// truncateToWidth truncates s so its visible width does not exceed w columns.
// ANSI escape sequences are preserved but do not count toward width.
// If truncated, a reset sequence is appended to avoid color bleed.
func truncateToWidth(s string, w int) string {
	if w <= 0 {
		return reset
	}
	var b strings.Builder
	vis := 0
	i := 0
	for i < len(s) {
		if s[i] == '\033' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 'A' || s[j] > 'Z') && (s[j] < 'a' || s[j] > 'z') {
				j++
			}
			if j < len(s) {
				j++
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if vis += runeWidth(r); vis > w {
			b.WriteString(reset)
			return b.String()
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String()
}

func printHeader(t *target) {
	// Move to beginning of line and clear
	fmt.Print(col0 + clearLn)
	printTarget(t)
}

// printTarget prints the header line: what is watched, and how.
func printTarget(t *target) {
	if ip := t.shownIP(); ip != "" {
		fmt.Printf("%sHittyPing (v%s) %s%s%s [%s%s%s] (%s)%s\n", gray, version, reset+bold, t.name(), reset+gray, reset, ip, gray, protoNames[t.proto], reset)
	} else {
		fmt.Printf("%sHittyPing (v%s) %s%s %s(%s)%s\n", gray, version, reset+bold, t.name(), reset+gray, protoNames[t.proto], reset)
	}
}

// printTargets prints the header line of several targets.
func printTargets(ws []*watch) {
	fmt.Printf("%sHittyPing (v%s) %s%s %s(%s)%s\n", gray, version, reset+bold, numbered(len(ws), "target"), reset+gray, protoNames[ws[0].target.proto], reset)
}

func numbered(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func printDowngrade(t *target) {
	fmt.Printf("%s↓ Downgrading to %s (3 initial failures)%s\n", yellow, protoNames[t.proto], reset)
}

func printLegend(braille bool) {
	if braille {
		fmt.Printf("%sLegend: %s⡀⡄%s<%dms %s⡆%s<%dms %s⡇%s>=%dms %sfail %s(2x density)%s\n",
			gray, green, reset, greenThreshold, yellow, reset, yellowThreshold, red, reset, yellowThreshold, failMark(), gray, reset)
	} else {
		fmt.Printf("%sLegend: %s▁▂▃%s<%dms %s▄▅%s<%dms %s▆▇█%s>=%dms %s%s!%sfail%s\n",
			gray, green, reset, greenThreshold, yellow, reset, yellowThreshold, red, reset, yellowThreshold, red, bold, reset, reset)
	}
}

func printDisplay(s *stats) {
	width := getTermWidth()

	// Print new blocks since last print (incremental)
	for s.lastPrinted < len(s.blocks) {
		// The window got narrower, and the row is already past its new edge.
		if s.col >= width-1 {
			startRow(s)
		}
		fmt.Print(s.blocks[s.lastPrinted])
		s.col++
		s.lastPrinted++

		// Check if we need to wrap to next line for the NEXT block
		if s.col >= width-1 {
			startRow(s)
		}
	}

	printStats(s, width)
}

// startRow starts a new bar row on the stats line, which moves one down.
func startRow(s *stats) {
	// Move to stats line, print newline to scroll, move back up, clear line
	fmt.Print(down + "\n" + up + col0 + clearLn)
	s.col = 0
	// The full row is never drawn again, and a run may last for weeks.
	s.blocks = append(s.blocks[:0], s.blocks[s.lastPrinted:]...)
	s.lastPrinted = 0
}

// redrawDisplay reprints the visible bar tail and stats from scratch.
func redrawDisplay(s *stats) {
	width := getTermWidth()

	// Only redraw blocks that were on the current line before suspend.
	// s.col tracks how far along the current line we were.
	count := s.col
	if count > width-1 {
		count = width - 1
	}
	start := len(s.blocks) - count
	if start < 0 {
		start = 0
	}
	s.col = 0
	for i := start; i < len(s.blocks); i++ {
		fmt.Print(s.blocks[i])
		s.col++
	}
	s.lastPrinted = len(s.blocks)

	printStats(s, width)
}

// printStats prints the stats line below the bar and returns the cursor
// to its position on the bar line. Uses relative cursor movement instead
// of save/restore to avoid position corruption from terminal scrolling.
func printStats(s *stats, width int) {
	// \n moves to stats line (scrolls if at bottom), print stats, then
	// use relative up + column positioning to return to bar line.
	fmt.Printf("\n%s%s%s%s\033[%dG", col0, clearLn, statsLine(s, width), up, s.col+1)
}

// statsLine formats the live stats line. It stops one column short of the
// terminal edge, as the bar does: a line that reaches the last column wraps at
// once in some terminals, and printStats returns with a single cursor-up.
func statsLine(s *stats, width int) string {
	total := s.count + s.failures
	var lossPct int
	if total > 0 {
		lossPct = s.failures * 100 / total
	}
	var avg time.Duration
	if s.count > 0 {
		avg = s.total / time.Duration(s.count)
	}
	minMs := s.min.Milliseconds()
	if s.min == time.Hour {
		minMs = 0
	}

	statsText := fmt.Sprintf("%d/%s%d%s %s(%2d%%) lost;%s %d/%s%d%s/%d%sms; last:%s %s%d%s%sms%s",
		s.failures, bold, total, reset,
		gray, lossPct, reset,
		minMs, bold, avg.Milliseconds(), reset, s.max.Milliseconds(), gray, reset,
		bold, s.last.Milliseconds(), reset, gray, reset)

	return truncateToWidth(statsText, width-1)
}
