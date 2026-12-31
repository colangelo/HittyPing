package main

import (
	"fmt"
	"os"
)

// stdout is os.Stdout for the lines, --json and the summary. These go into files
// and pipes, where a write can fail.
var stdout output

// output keeps the first error of a write. After it nothing more is written, so
// that what is there has an end and no gap. A closed pipe needs no care: SIGPIPE
// ends hp.
type output struct{ err error }

func (o *output) Write(p []byte) (n int, err error) {
	if o.err == nil {
		n, o.err = os.Stdout.Write(p)
	}
	return n, o.err
}

func (o *output) printf(format string, a ...any) { _, _ = fmt.Fprintf(o, format, a...) }

func (o *output) println(a ...any) { _, _ = fmt.Fprintln(o, a...) }
