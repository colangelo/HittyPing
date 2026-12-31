package main

import (
	_ "embed"
	"fmt"
	"io"
	"log"
	"os"

	flag "github.com/spf13/pflag"
)

const version = "0.15.0"

//go:embed skills/hp/SKILL.md
var skillText string

// exitLoss is the exit code when more was lost than --max-loss allows. 1 and 2
// are wrong use, so that a script can tell a mistake from an outage.
const exitLoss = 3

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
	targets, errs := resolveAll(targets)
	for _, err := range errs {
		fmt.Fprintln(os.Stderr, "Error: "+err.Error())
	}
	if len(targets) == 0 {
		os.Exit(1)
	}
	m := newMonitor(o, o.newView(len(targets)), targets...)
	m.run()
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
