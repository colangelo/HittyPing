package main

import (
	_ "embed"
	"fmt"
	"io"
	"log"
	"os"

	flag "github.com/spf13/pflag"
)

const version = "0.14.2"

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

	if err := o.apply(flag.Args()); err != nil {
		refuse("Error: " + err.Error())
	}
	proto, ok := o.protocol()
	if !ok {
		refuse("Cannot combine -1/--http, -2/--http2, and -3/--http3")
	}
	host := "1.1.1.1"
	if flag.NArg() > 0 {
		host = flag.Arg(0)
	}
	t, err := newTarget(host, proto)
	if err != nil {
		refuse("Error: " + err.Error())
	}
	m := newMonitor(o, t, o.newView())
	m.run()
	if m.stats.lossPercent() > *o.maxLoss {
		os.Exit(exitLoss)
	}
}

// refuse ends hp for wrong use, before it draws or sends anything.
func refuse(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
