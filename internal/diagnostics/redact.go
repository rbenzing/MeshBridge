package diagnostics

import (
	"regexp"
	"sort"
	"strings"
)

// RedactOptions selects what a report may contain.
//
// Identifiers (MAC addresses, mesh node identifiers, public keys, device
// names and USB serial numbers) are removed unless IncludeIdentifiers is set.
// Coordinates, Wi-Fi details (SSIDs, passwords, IP addresses), user names and
// file-system paths are always removed. Identifiers lists known identifier
// strings (for example radio names); Private lists strings that are always
// removed (for example the OS user name).
type RedactOptions struct {
	IncludeIdentifiers bool
	Identifiers        []string
	Private            []string
}

// Redactor removes private data from free text. It is safe for concurrent use.
type Redactor struct {
	include     bool
	identifiers []string
	private     []string
}

// Redaction markers. They contain no characters the patterns below match,
// so redaction is idempotent.
const (
	markMAC    = "<mac>"
	markNode   = "<node>"
	markKey    = "<key>"
	markName   = "<name>"
	markSerial = "<serial>"
	markCoord  = "<coordinates>"
	markWiFi   = "<wifi>"
	markIP     = "<ip>"
	markUser   = "<user>"
	markPath   = "<path>"
	markPriv   = "<redacted>"
)

func NewRedactor(o RedactOptions) *Redactor {
	return &Redactor{include: o.IncludeIdentifiers, identifiers: literals(o.Identifiers), private: literals(o.Private)}
}

// IncludesIdentifiers reports whether identifiers are kept.
func (r *Redactor) IncludesIdentifiers() bool { return r.include }

// literals keeps distinct strings of at least 3 bytes, longest first so a
// longer name is replaced before any shorter one it contains.
func literals(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if len(s) >= 3 && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

type pattern struct {
	re      *regexp.Regexp
	replace func(m []string) string
}

func fixed(s string) func([]string) string { return func([]string) string { return s } }

// keyValue keeps the key and separator, replacing the value.
func keyValue(mark string) func([]string) string {
	return func(m []string) string { return m[1] + mark }
}

// Always-removed classes. Order matters: user directories before generic
// paths, Wi-Fi secrets before generic key/value names.
var privatePatterns = []pattern{
	{regexp.MustCompile(`(?i)\b((?:wifi_?)?(?:ssid|psk|pass(?:word)?|pwd|passphrase)\s*[=:]\s*)("[^"]*"\S*|'[^']*'\S*|\S+)`), keyValue(markWiFi)},
	{regexp.MustCompile(`(?i)(WiFi access point\s+)("[^"]*"\S*|\S+)`), keyValue(markWiFi)},
	{regexp.MustCompile(`(?i)\b(lat(?:itude)?|lon(?:gitude)?|lng|alt(?:itude)?)(_?i)?(\s*[=:]\s*)[-+]?\d+(?:\.\d+)?`), func(m []string) string { return m[1] + m[2] + m[3] + markCoord }},
	{regexp.MustCompile(`[-+]?\b\d{1,3}\.\d{4,}\s*,\s*[-+]?\d{1,3}\.\d{4,}\b`), fixed(markCoord)},
	{regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`), fixed(markIP)},
	{regexp.MustCompile(`(?i)\b[a-z]:[\\/]+(?:users|documents and settings)[\\/]+[^\\/\s"'<>|]+`), fixed(markPath)},
	{regexp.MustCompile(`(?:/home|/Users|/root)(?:/[^/\s"':]+)+`), basenameOnly},
	{regexp.MustCompile(`(?i)\b[a-z]:[\\/]+(?:[^\\/\s"'<>|:*?]+[\\/]+)+`), fixed(markPath + `\`)},
	{regexp.MustCompile(`\\\\[^\\\s"']+\\[^\s"']*`), fixed(markPath)},
}

// Identifier classes, removed unless the caller opts in.
var identifierPatterns = []pattern{
	{regexp.MustCompile(`\b[0-9A-Fa-f]{2}(?:[:-][0-9A-Fa-f]{2}){5}\b`), fixed(markMAC)},
	{regexp.MustCompile(`(/dev/serial/by-id/)\S+`), keyValue(markSerial)},
	{regexp.MustCompile(`(?i)((?:VID_[0-9A-F]{4}[&+]PID_[0-9A-F]{4}(?:&MI_[0-9A-F]{2})?[\\+]))[^\\\s"']+`), keyValue(markSerial)},
	{regexp.MustCompile(`![0-9A-Fa-f]{8}\b`), fixed("!" + markNode)},
	{regexp.MustCompile(`(?i)\b((?:from|fr|to|dest|src|sender|node|nodenum|node_?num|node_?id|my_?node_?num|num|id)\s*[=:]\s*)(?:0x[0-9a-f]{1,8}|\d{5,10})\b`), keyValue(markNode)},
	{regexp.MustCompile(`\b[0-9A-Fa-f]{64}\b`), nil}, // replaced in String: keeps an ELF build hash
	{regexp.MustCompile(`(?:^|[^A-Za-z0-9+/])([A-Za-z0-9+/]{43}=)`), func(m []string) string { return strings.Replace(m[0], m[1], markKey, 1) }},
	{regexp.MustCompile(`(?i)\b((?:long_?name|short_?name|owner|node_?name|device_?name|ble_?name|name)\s*[=:]\s*)("[^"]*"\S*|'[^']*'\S*|\S+)`), keyValue(markName)},
	{regexp.MustCompile(`\bMeshtastic_[0-9A-Fa-f]{4}\b`), fixed(markName)},
	{regexp.MustCompile(`\bMeshCore-[^\s"',;)]+`), fixed(markName)},
}

var reELFHash = regexp.MustCompile(`(?i)ELF file SHA256:\s*$`)

func basenameOnly(m []string) string {
	parts := strings.Split(m[0], "/")
	// /home/<user> or /Users/<user> alone, or deeper: keep only the last element.
	if len(parts) <= 3 {
		return markPath
	}
	return markPath + "/" + parts[len(parts)-1]
}

func apply(s string, p pattern) string {
	return p.re.ReplaceAllStringFunc(s, func(match string) string {
		return p.replace(p.re.FindStringSubmatch(match))
	})
}

// String returns s with private data replaced by markers. Replacing one
// value can expose a neighbour to a pattern (word boundaries change), so
// passes repeat until the text is stable; the result is idempotent.
func (r *Redactor) String(s string) string {
	for i := 0; i < 8 && s != ""; i++ {
		next := r.pass(s)
		if next == s {
			break
		}
		s = next
	}
	return s
}

func (r *Redactor) pass(s string) string {
	for _, l := range r.private {
		s = replaceFold(s, l, markPriv)
	}
	if !r.include {
		for _, l := range r.identifiers {
			s = replaceFold(s, l, markName)
		}
	}
	for _, p := range privatePatterns {
		s = apply(s, p)
	}
	if r.include {
		return s
	}
	for _, p := range identifierPatterns {
		if p.replace == nil {
			s = replaceHexKeys(s, p)
			continue
		}
		s = apply(s, p)
	}
	return s
}

// replaceHexKeys removes 32-byte hex values (public keys) except an ELF
// build hash printed by the ESP-IDF panic handler, which is needed to match
// a crash to its firmware build and identifies no person or device.
func replaceHexKeys(s string, p pattern) string {
	idx := p.re.FindAllStringIndex(s, -1)
	if idx == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range idx {
		b.WriteString(s[last:m[0]])
		if reELFHash.MatchString(s[:m[0]]) {
			b.WriteString(s[m[0]:m[1]])
		} else {
			b.WriteString(markKey)
		}
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// replaceFold replaces every case-insensitive occurrence of old that is not
// part of a longer word (no letter or digit immediately before or after).
func replaceFold(s, old, repl string) string {
	lower, lowOld := strings.ToLower(s), strings.ToLower(old)
	if len(lower) != len(s) || len(lowOld) != len(old) {
		lower, lowOld = s, old // non-ASCII case mapping changed lengths: match exactly
	}
	var b strings.Builder
	from := 0
	for {
		i := strings.Index(lower[from:], lowOld)
		if i < 0 {
			b.WriteString(s[from:])
			return b.String()
		}
		i += from
		end := i + len(old)
		if wordByte(s, i-1) || wordByte(s, end) {
			b.WriteString(s[from : i+1])
			from = i + 1
			continue
		}
		b.WriteString(s[from:i])
		b.WriteString(repl)
		from = end
	}
}

func wordByte(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}
