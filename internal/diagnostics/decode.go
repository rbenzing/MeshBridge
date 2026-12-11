package diagnostics

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Input and output bounds. Larger input is decoded from its last
// MaxInputBytes (the most recent output) and the result is marked truncated.
const (
	MaxInputBytes   = 256 << 10
	MaxLineBytes    = 512
	MaxFindings     = 64
	MaxResets       = 64
	MaxPanics       = 8
	MaxBacktrace    = 32
	bootLoopResets  = 3
	unreadableRatio = 25 // percent of non-text bytes that triggers SERIAL_UNREADABLE
	minUnreadable   = 32 // bytes; shorter input is not judged
)

// Reset is one ESP32-family ROM reset line ("rst:0xN (REASON),boot:0xN (MODE)").
type Reset struct {
	Line     int    `json:"line"`
	Code     int    `json:"code"`
	Reason   string `json:"reason"`
	BootCode int    `json:"bootCode"`
	BootMode string `json:"bootMode"`
}

// Panic is one crash report. Backtrace holds program-counter addresses as
// printed; MeshBridge has no firmware ELF and does not symbolise them.
type Panic struct {
	Line               int      `json:"line"`
	Kind               string   `json:"kind"` // exception, abort, assert, stack-overflow, stack-smashing
	Reason             string   `json:"reason,omitempty"`
	Core               *int     `json:"core,omitempty"`
	RegisterDump       bool     `json:"registerDump"`
	Backtrace          []string `json:"backtrace"`
	BacktraceCorrupted bool     `json:"backtraceCorrupted,omitempty"`
	ELFSHA256          string   `json:"elfSha256,omitempty"`
	Symbolised         bool     `json:"symbolised"`
}

// Result is the decoded view of one log.
type Result struct {
	Bytes             int       `json:"bytes"`
	Lines             int       `json:"lines"`
	Truncated         bool      `json:"truncated"`
	UnreadablePercent int       `json:"unreadablePercent"`
	WindowSeconds     float64   `json:"windowSeconds,omitempty"`
	Severity          Severity  `json:"severity"`
	Resets            []Reset   `json:"resets"`
	Panics            []Panic   `json:"panics"`
	Findings          []Finding `json:"findings"`
}

// DecodeOptions control redaction and the capture window used to describe
// a boot loop. A nil Redactor redacts every identifier class.
type DecodeOptions struct {
	Redactor *Redactor
	Window   time.Duration
}

type state struct {
	red      *Redactor
	res      *Result
	byCode   map[string]int
	open     int    // index into res.Panics of the report still collecting lines, or -1
	restarts int    // "Rebooting..." and brownout lines
	text     string // the line being decoded
	dropped  int
}

func (st *state) add(code string, line int, evidence, detail string) {
	if i, ok := st.byCode[code]; ok {
		st.res.Findings[i].Count++
		return
	}
	if len(st.res.Findings) >= MaxFindings {
		st.dropped++
		return
	}
	d := catalogue[code]
	f := d.finding()
	f.Line, f.Count = line, 1
	f.Evidence = st.red.String(evidence)
	f.Detail = st.red.String(detail)
	st.byCode[code] = len(st.res.Findings)
	st.res.Findings = append(st.res.Findings, f)
}

func (st *state) openPanic(p Panic) {
	p.Backtrace = []string{}
	if len(st.res.Panics) >= MaxPanics {
		st.open = -1
		return
	}
	st.res.Panics = append(st.res.Panics, p)
	st.open = len(st.res.Panics) - 1
}

func (st *state) current() *Panic {
	if st.open < 0 {
		return nil
	}
	return &st.res.Panics[st.open]
}

// Decode recognises boot, crash and startup messages in raw device output.
// It is a pure function: input may be arbitrary bytes, partial lines or
// garbage, and the result is bounded regardless of input size.
func Decode(input []byte, opts DecodeOptions) Result {
	red := opts.Redactor
	if red == nil {
		red = NewRedactor(RedactOptions{})
	}
	res := Result{Resets: []Reset{}, Panics: []Panic{}, Findings: []Finding{}}
	if opts.Window > 0 {
		res.WindowSeconds = opts.Window.Round(time.Millisecond).Seconds()
	}
	res.Bytes = len(input)
	if len(input) > MaxInputBytes {
		input = input[len(input)-MaxInputBytes:]
		res.Truncated = true
	}
	st := &state{red: red, res: &res, byCode: map[string]int{}, open: -1}
	if len(bytes.TrimSpace(input)) == 0 {
		st.add(codeEmpty, 0, "", "")
		res.Severity = Information
		return res
	}
	frames := bytes.Count(input, []byte{0x94, 0xc3})
	lines, unreadable := splitLines(input)
	res.Lines = len(lines)
	res.UnreadablePercent = unreadable * 100 / len(input)
	for i, text := range lines {
		decodeLine(st, text, i+1)
	}
	if frames >= 2 {
		st.add(codeMeshtasticAPI, 0, "", fmt.Sprintf("%d frame markers", frames))
	} else if len(input) >= minUnreadable && res.UnreadablePercent >= unreadableRatio {
		st.add(codeUnreadable, 0, "", fmt.Sprintf("%d%% of %d bytes are not text", res.UnreadablePercent, len(input)))
	}
	bootLoop(st, opts.Window)
	if len(res.Findings) == 0 {
		st.add(codeNothing, 0, "", "")
	}
	if st.dropped > 0 {
		res.Truncated = true
	}
	sortFindings(res.Findings)
	res.Severity = Information
	for _, f := range res.Findings {
		res.Severity = res.Severity.Max(f.Severity)
	}
	return res
}

func decodeLine(st *state, text string, line int) {
	st.text = text
	if m := reReset.FindStringSubmatch(text); m != nil {
		st.open = -1 // a reset ends any crash report
		code, _ := strconv.ParseUint(m[1], 16, 8)
		boot, _ := strconv.ParseUint(m[3], 16, 8)
		if len(st.res.Resets) < MaxResets {
			st.res.Resets = append(st.res.Resets, Reset{Line: line, Code: int(code), Reason: m[2], BootCode: int(boot), BootMode: m[4]})
		}
		st.add(resetCategory(m[2]), line, text, m[2])
		switch mode := m[4]; {
		case strings.HasPrefix(mode, "DOWNLOAD"):
			st.add(codeBootDownload, line, text, mode)
		case mode != "SPI_FAST_FLASH_BOOT":
			st.add(codeBootUnsupported, line, text, mode)
		}
		return
	}
	if strings.Contains(text, "Rebooting...") {
		st.restarts++
	}
	if p := st.current(); p != nil {
		if reRegDump.MatchString(text) {
			p.RegisterDump = true
		}
		if m := reELF.FindStringSubmatch(text); m != nil {
			p.ELFSHA256 = strings.ToLower(m[1])
		}
		if m := reBacktrace.FindStringSubmatch(text); m != nil {
			for _, pair := range rePair.FindAllStringSubmatch(m[1], MaxBacktrace-len(p.Backtrace)) {
				p.Backtrace = append(p.Backtrace, "0x"+strings.ToLower(pair[1]))
			}
			p.BacktraceCorrupted = p.BacktraceCorrupted || m[2] != ""
			if len(p.Backtrace) > 0 {
				st.add(codeBacktrace, line, "", fmt.Sprintf("%d addresses", len(p.Backtrace)))
			}
		}
	}
	for _, r := range rules {
		m := r.re.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		detail, keep := "", true
		if r.apply != nil {
			detail, keep = r.apply(st, m, line)
		}
		if keep && r.code != "" {
			st.add(r.code, line, text, detail)
		}
	}
}

func bootLoop(st *state, window time.Duration) {
	restarts := 0
	for i, r := range st.res.Resets {
		if i == 0 && r.Reason == "POWERON_RESET" {
			continue // the first power-on (often caused by opening the port) is not a restart
		}
		restarts++
	}
	if st.restarts > restarts {
		restarts = st.restarts
	}
	if restarts < bootLoopResets {
		return
	}
	detail := fmt.Sprintf("%d restarts", restarts)
	if window > 0 {
		detail += fmt.Sprintf(" in %.1f s", window.Seconds())
	}
	st.add(codeBootLoop, 0, "", detail)
}

// splitLines normalises device output into printable lines: CR/LF and lone
// CR end lines, ANSI colour sequences are removed, other control bytes and
// invalid UTF-8 are dropped (and counted as unreadable), and each line is
// capped at MaxLineBytes.
func splitLines(in []byte) ([]string, int) {
	var lines []string
	var b strings.Builder
	unreadable := 0
	flush := func() {
		lines = append(lines, b.String())
		b.Reset()
	}
	for i := 0; i < len(in); {
		c := in[i]
		switch {
		case c == '\n':
			flush()
			i++
			if i < len(in) && in[i] == '\r' {
				i++
			}
			continue
		case c == '\r':
			if i+1 < len(in) && in[i+1] == '\n' {
				i++
				continue
			}
			flush()
			i++
			continue
		case c == 0x1b:
			i += escapeLength(in[i:])
			continue
		case c == '\t':
			c = ' '
		case c < 0x20 || c == 0x7f:
			unreadable++
			i++
			continue
		case c >= 0x80:
			r, n := utf8.DecodeRune(in[i:])
			if r == utf8.RuneError || n == 0 {
				unreadable++
				i++
				continue
			}
			if b.Len()+n <= MaxLineBytes {
				b.Write(in[i : i+n])
			}
			i += n
			continue
		}
		if b.Len() < MaxLineBytes {
			b.WriteByte(c)
		}
		i++
	}
	if b.Len() > 0 {
		flush()
	}
	return lines, unreadable
}

// escapeLength returns the length of an ANSI CSI sequence (ESC '[' params
// final) at the start of p, or 1 for a lone ESC.
func escapeLength(p []byte) int {
	if len(p) < 2 || p[1] != '[' {
		return 1
	}
	for i := 2; i < len(p) && i < 32; i++ {
		if p[i] >= 0x40 && p[i] <= 0x7e {
			return i + 1
		}
	}
	return 1
}
