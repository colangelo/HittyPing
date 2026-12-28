package main

import (
	"cmp"
	"fmt"
	"os"
	"strings"
	"time"

	flag "github.com/spf13/pflag"
)

func parseFailStyle(name string) (failStyle, error) {
	if fs, ok := failStyleNames[strings.ToLower(name)]; ok {
		return fs, nil
	}
	return 0, fmt.Errorf("invalid fail style %q (want dots or bang)", name)
}

type options struct {
	interval, jitter, timeout        *time.Duration
	count                            *int
	showLegend, noHeader, useBraille *bool
	quiet, silent, insecure          *bool
	useHTTP1, useHTTP2, useHTTP3     *bool
	downgrade, downgradeInsecure     *bool
	showVersion, showSkill           *bool
	minFlag, greenFlag, yellowFlag   *int64
	failStyle                        *string
	json, timing                     *bool
	maxLoss                          *float64
}

func defineFlags(fs *flag.FlagSet) *options {
	return &options{
		interval:          fs.DurationP("interval", "i", time.Second, "interval between requests"),
		jitter:            fs.DurationP("jitter", "j", 0, "max random jitter to add to interval (e.g., 200ms, 3s)"),
		timeout:           fs.DurationP("timeout", "t", 5*time.Second, "request timeout"),
		count:             fs.IntP("count", "c", 0, "number of requests (0 = unlimited)"),
		showLegend:        fs.Bool("legend", false, "show the legend line"),
		noHeader:          fs.Bool("noheader", false, "hide the header line"),
		useBraille:        fs.BoolP("braille", "b", false, "use braille visualization (2x density)"),
		failStyle:         fs.String("fail-style", "", "braille failure marker: bang (red !, default) or dots (purple ⣿) (env: HP_FAIL_STYLE)"),
		quiet:             fs.BoolP("quiet", "q", false, "hide header and legend"),
		silent:            fs.BoolP("silent", "Q", false, "hide header, legend, and final stats"),
		minFlag:           fs.Int64P("min", "m", 0, "min latency baseline in ms (env: HP_MIN)"),
		greenFlag:         fs.Int64P("green", "g", 0, "green threshold in ms (env: HP_GREEN)"),
		yellowFlag:        fs.Int64P("yellow", "y", 0, "yellow threshold in ms (env: HP_YELLOW)"),
		insecure:          fs.BoolP("insecure", "k", false, "skip TLS certificate verification"),
		useHTTP1:          fs.BoolP("http", "1", false, "use plain HTTP/1.1"),
		useHTTP2:          fs.BoolP("http2", "2", false, "force HTTP/2 (fail if not negotiated)"),
		useHTTP3:          fs.BoolP("http3", "3", false, "use HTTP/3 (QUIC)"),
		downgrade:         fs.BoolP("downgrade", "d", false, "auto-downgrade protocol on failures (secure only)"),
		downgradeInsecure: fs.BoolP("downgrade-insecure", "D", false, "auto-downgrade including plain HTTP"),
		json:              fs.Bool("json", false, "write JSON Lines: one object per request, then the summary"),
		timing:            fs.Bool("timing", false, "show in the summary where the time goes: DNS, connect, TLS, first byte"),
		maxLoss:           fs.Float64("max-loss", 100, "exit with 3 when more than this percentage of the requests was lost"),
		showVersion:       fs.BoolP("version", "v", false, "show version and exit"),
		showSkill:         fs.Bool("skill", false, "print the agent skill (how to use hp) and exit"),
	}
}

// apply checks the flags, the HP_* variables and the number of targets, and
// sets how results are drawn.
func (o *options) apply(targets []string) error {
	for _, step := range []func() error{o.checkNumbers, o.setThresholds, o.setFailStyle} {
		if err := step(); err != nil {
			return err
		}
	}
	if len(targets) > 1 {
		return fmt.Errorf("hp watches one target at a time, got %d: %s", len(targets), strings.Join(targets, " "))
	}
	return nil
}

func (o *options) setFailStyle() error {
	name := cmp.Or(*o.failStyle, os.Getenv("HP_FAIL_STYLE"))
	if name == "" {
		return nil
	}
	fs, err := parseFailStyle(name)
	if err != nil {
		return err
	}
	brailleFail = fs
	return nil
}

// protocol returns the protocol to start with. ok is false for two flags at once.
func (o *options) protocol() (proto int, ok bool) {
	proto = protoHTTPS
	chosen := 0
	for _, f := range []struct {
		set   bool
		proto int
	}{
		{*o.useHTTP1, protoHTTP1},
		{*o.useHTTP2, protoHTTP2},
		{*o.useHTTP3, protoHTTP3},
	} {
		if f.set {
			proto = f.proto
			chosen++
		}
	}
	return proto, chosen <= 1
}

// minProto is the lowest protocol that a downgrade may reach.
func (o *options) minProto() int {
	switch {
	case *o.downgradeInsecure:
		return protoHTTP1
	case *o.downgrade:
		return protoHTTPS // secure only
	default:
		return protoHTTP3 // no downgrade
	}
}

func (o *options) showsHeader() bool { return !*o.noHeader && !*o.quiet && !*o.silent }

func (o *options) showsLegend() bool { return *o.showLegend && !*o.quiet && !*o.silent }
