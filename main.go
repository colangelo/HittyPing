package main

import (
	_ "embed"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	flag "github.com/spf13/pflag"
)

const version = "0.16.0"

//go:embed skills/hp/SKILL.md
var skillText string

// exitLoss is the exit code when more was lost than --max-loss allows. 1 and 2
// are wrong use, or output that cannot be written, so that a script can tell them
// from an outage.
const exitLoss = 3

// minLookup is how long the lookup of the names at the start may take, or -t when
// that is longer. It is the first one, with nothing cached, so a short -t is not
// about it.
const minLookup = 5 * time.Second

func main() {
	// Silence quic-go UDP buffer warnings that corrupt terminal display
	log.SetOutput(io.Discard)

	o := defineFlags(flag.CommandLine)
	flag.Parse()

	if *o.showVersion {
		fmt.Printf("hp (hittyping) version %s\n", version)
		os.Exit(0)
	}
	if *o.showSkill {
		fmt.Print(skillText)
		os.Exit(0)
	}

	if err := o.apply(); err != nil {
		refuse("Error: " + err.Error())
	}
	proto, ok := o.protocol()
	if !ok {
		refuse("Cannot combine -1/--http, -2/--http2, and -3/--http3")
	}
	args := flag.Args()
	if len(args) == 0 {
		args = []string{"1.1.1.1"}
	}
	o.several = len(args) > 1
	targets, err := newTargets(args, proto)
	if err != nil {
		refuse("Error: " + err.Error())
	}
	targets, errs := resolveAll(targets, max(*o.timeout, minLookup))
	for _, err := range errs {
		fmt.Fprintln(os.Stderr, "Error: "+err.Error())
	}
	if len(targets) == 0 {
		os.Exit(1)
	}
	m := newMonitor(o, o.newView(len(targets)), targets...)
	m.run()
	if stdout.err != nil {
		fmt.Fprintln(os.Stderr, "Error: cannot write the output: "+stdout.err.Error())
		os.Exit(1)
	}
	if len(errs) > 0 {
		os.Exit(1)
	}
	for _, w := range m.watches {
		if w.stats.lossPercent() > *o.maxLoss {
			os.Exit(exitLoss)
		}
	}
}

// refuse ends hp for wrong use, before it draws or sends anything.
func refuse(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
