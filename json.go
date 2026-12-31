package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"
	"unicode"
	"unicode/utf8"
)

// The lines of --json. The skill documents the names, and scripts depend on them.
type jsonRequest struct {
	Type     string   `json:"type"`
	Target   string   `json:"target"`
	Time     string   `json:"time"`
	Protocol string   `json:"protocol"`
	MS       *float64 `json:"ms,omitempty"`
	Status   int      `json:"status,omitempty"`
	DNS      *float64 `json:"dns_ms,omitempty"`
	Connect  *float64 `json:"connect_ms,omitempty"`
	TLS      *float64 `json:"tls_ms,omitempty"`
	First    *float64 `json:"first_byte_ms,omitempty"`
	Error    string   `json:"error,omitempty"`
	Message  string   `json:"message,omitempty"`
}

type jsonSummary struct {
	Type        string       `json:"type"`
	Target      string       `json:"target"`
	Requests    int          `json:"requests"`
	OK          int          `json:"ok"`
	Failed      int          `json:"failed"`
	LossPercent float64      `json:"loss_percent"`
	MinMS       *float64     `json:"min_ms,omitempty"`
	AvgMS       *float64     `json:"avg_ms,omitempty"`
	MaxMS       *float64     `json:"max_ms,omitempty"`
	Periods     []jsonPeriod `json:"periods"`
}

type jsonPeriod struct {
	State    string `json:"state"`
	Start    string `json:"start"`
	Requests int    `json:"requests"`
}

// jsonView writes JSON Lines, on a terminal too. The encoder writes each line
// at once, so what a reader has is whole lines whenever hp ends.
type jsonView struct {
	o   *options
	out *json.Encoder
	ws  []*watch
}

func newJSONView(o *options) *jsonView {
	out := json.NewEncoder(noControls{os.Stdout})
	out.SetEscapeHTML(false)
	return &jsonView{o: o, out: out}
}

func (v *jsonView) start(ws []*watch) { v.ws = ws }

func (v *jsonView) result(w *watch, r result) {
	line := jsonRequest{Type: "request", Target: w.target.name(), Time: jsonTime(r.sentAt), Protocol: protoNames[r.proto]}
	if r.err == nil {
		line.MS, line.Status = jsonMS(r.rtt), r.status
		line.DNS, line.Connect = jsonStep(r.timing.dns), jsonStep(r.timing.connect)
		line.TLS, line.First = jsonStep(r.timing.tls), jsonStep(r.timing.firstByte)
	} else {
		line.Error, line.Message = failOther, r.err.Error()
		if f, ok := errors.AsType[*failure](r.err); ok {
			line.Error = f.kind
		}
	}
	_ = v.out.Encode(line)
}

func (v *jsonView) finish(bool) {
	if *v.o.silent {
		return
	}
	for _, w := range v.ws {
		_ = v.out.Encode(summaryOf(w.target.name(), w.stats))
	}
}

func summaryOf(name string, s *stats) jsonSummary {
	line := jsonSummary{Type: "summary", Target: name, Requests: s.count + s.failures, OK: s.count, Failed: s.failures, LossPercent: rounded(s.lossPercent(), 2), Periods: []jsonPeriod{}}
	if s.count > 0 {
		line.MinMS, line.AvgMS, line.MaxMS = jsonMS(s.min), jsonMS(s.total/time.Duration(s.count)), jsonMS(s.max)
	}
	for _, p := range s.periods {
		state := "down"
		if p.up {
			state = "up"
		}
		line.Periods = append(line.Periods, jsonPeriod{state, jsonTime(p.start), p.count})
	}
	return line
}

// Each request names its protocol, so a downgrade needs no line.
func (v *jsonView) downgraded(*watch) {}
func (v *jsonView) pause()            {}
func (v *jsonView) unpause()          {}
func (v *jsonView) redraw()           {}

func jsonTime(t time.Time) string { return t.Format("2006-01-02T15:04:05.000Z07:00") }

func jsonMS(d time.Duration) *float64 {
	ms := rounded(float64(d)/float64(time.Millisecond), 3)
	return &ms
}

// jsonStep is nil for a step that did not happen.
func jsonStep(d time.Duration) *float64 {
	if d == 0 {
		return nil
	}
	return jsonMS(d)
}

func rounded(x float64, decimals int) float64 {
	p := math.Pow10(decimals)
	return math.Round(x*p) / p
}

// noControls escapes the control characters that encoding/json leaves in a string:
// DEL and U+0080 to U+009F, of which U+009B does what ESC [ does. The text of a
// server or a proxy must not steer the terminal. Each write is whole JSON lines.
type noControls struct{ w io.Writer }

func (n noControls) Write(line []byte) (int, error) {
	out := make([]byte, 0, len(line))
	for _, r := range string(line) {
		if unicode.IsControl(r) && r != '\n' {
			out = fmt.Appendf(out, `\u%04x`, r)
		} else {
			out = utf8.AppendRune(out, r)
		}
	}
	if _, err := n.w.Write(out); err != nil {
		return 0, err
	}
	return len(line), nil
}
