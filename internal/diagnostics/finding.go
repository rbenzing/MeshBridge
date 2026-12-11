// Package diagnostics decodes radio boot and crash logs, classifies
// connection failures, inspects the host's serial and Bluetooth environment
// (read-only) and builds a redacted diagnostic report.
//
// Every recognised message format is cited to a pinned upstream source in
// the catalogue below and in docs/DIAGNOSTICS.md. Decoders are pure functions
// over bounded input; they never contact a radio. Guidance describes what a
// log line shows and what an operator can check; it never claims a repair.
package diagnostics

import (
	"sort"
)

// Severity orders findings from least to most serious.
type Severity string

const (
	Information Severity = "information"
	Warning     Severity = "warning"
	Error       Severity = "error"
	Critical    Severity = "critical"
)

func (s Severity) rank() int {
	switch s {
	case Warning:
		return 1
	case Error:
		return 2
	case Critical:
		return 3
	}
	return 0
}

// Max returns the more serious of a and b.
func (s Severity) Max(o Severity) Severity {
	if o.rank() > s.rank() {
		return o
	}
	if s == "" {
		return Information
	}
	return s
}

// Finding is one decoded fact with plain-language guidance. Evidence is the
// first supporting input line after redaction; Count is how many input lines
// produced the same code.
type Finding struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	Guidance string   `json:"guidance"`
	Detail   string   `json:"detail,omitempty"`
	Evidence string   `json:"evidence,omitempty"`
	Line     int      `json:"line,omitempty"`
	Count    int      `json:"count"`
	Sources  []string `json:"sources"`
}

// Definition is the catalogue entry behind a finding or classification code.
type Definition struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	Guidance string   `json:"guidance"`
	Sources  []string `json:"sources"`
}

var catalogue = map[string]Definition{}

func define(d Definition) string {
	if _, dup := catalogue[d.Code]; dup {
		panic("diagnostics: duplicate code " + d.Code)
	}
	catalogue[d.Code] = d
	return d.Code
}

// Catalogue lists every finding and classification code, sorted by code.
func Catalogue() []Definition {
	out := make([]Definition, 0, len(catalogue))
	for _, d := range catalogue {
		d.Sources = append([]string(nil), d.Sources...)
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Lookup returns the catalogue entry for code.
func Lookup(code string) (Definition, bool) {
	d, ok := catalogue[code]
	return d, ok
}

func (d Definition) finding() Finding {
	return Finding{Code: d.Code, Severity: d.Severity, Title: d.Title, Guidance: d.Guidance, Sources: append([]string(nil), d.Sources...)}
}

// sortFindings orders by severity (most serious first), then first line.
func sortFindings(f []Finding) {
	sort.SliceStable(f, func(i, j int) bool {
		if f[i].Severity.rank() != f[j].Severity.rank() {
			return f[i].Severity.rank() > f[j].Severity.rank()
		}
		if f[i].Line != f[j].Line {
			return f[i].Line < f[j].Line
		}
		return f[i].Code < f[j].Code
	})
}
