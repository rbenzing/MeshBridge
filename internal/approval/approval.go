// Package approval issues and verifies server-side approvals for disruptive
// and destructive radio operations (docs/ADMIN-AUDIT.md).
//
// A "plan" step calls Issue and returns the Approval to the client; the
// "execute" step calls Consume with the token (and, for destructive
// operations, the acknowledgement the operator typed). An approval is:
//   - single use: the first Consume removes it, whether or not it succeeds;
//   - short lived: TTL after issue;
//   - bound to the radio, the session identity and generation, the operation,
//     a digest of the exact parameters and the risk class.
//
// The token is a random identifier plus a keyed digest
// (networkproof.Digest) over that binding under a per-process key, so a token
// cannot be moved to another radio, session, operation or parameter set, and
// does not survive a restart. Verification compares in constant time. Nothing
// here talks to a radio, logs, or stores the parameters themselves.
package approval

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rbenzing/meshbridge/internal/networkproof"
)

// Risk classifies an administrative operation.
type Risk string

const (
	// Write changes settings under the existing confirm + revision contract;
	// it needs no approval token.
	Write Risk = "write"
	// Disruptive operations drop the link or restart the radio (reboot,
	// shutdown).
	Disruptive Risk = "disruptive"
	// Destructive operations lose data or identity (factory reset, node
	// database reset, identity key import, firmware flash or erase). They
	// additionally require a typed acknowledgement.
	Destructive Risk = "destructive"
)

// Valid reports whether r is a defined risk class.
func (r Risk) Valid() bool { return r == Write || r == Disruptive || r == Destructive }

// TTL is how long an issued approval remains valid.
const TTL = 120 * time.Second

// Bounds.
const (
	MaxPending    = 64      // outstanding approvals per Authority
	MaxImpact     = 1000    // bytes of impact statement
	MaxAckLength  = 64      // bytes of acknowledgement phrase
	MaxParamBytes = 1 << 16 // encoded parameters
	maxField      = 256     // radio, session and operation identifiers
)

// Errors returned by Consume. Every failure consumes the approval.
var (
	ErrUnknown         = errors.New("approval unknown, already used or issued before a restart; plan the operation again")
	ErrExpired         = errors.New("approval expired; plan the operation again")
	ErrMismatch        = errors.New("approval does not match this radio, session, operation or parameters; plan the operation again")
	ErrAcknowledgement = errors.New("acknowledgement text does not match; plan the operation again")
)

// Binding names exactly what an approval authorises.
type Binding struct {
	Radio     string // hub radio key (radio session ID)
	Session   string // session identity and generation, opaque, supplied by the hub
	Operation string // operation ID, for example "meshtastic.reboot"
	Params    []byte // canonical encoding of the exact parameters (see Params)
}

// Request is what an operation's plan step supplies.
type Request struct {
	Risk Risk
	// Impact is a plain-language statement of what will happen, shown to the
	// operator before execution. Required.
	Impact string
	// Acknowledgement is the exact text the operator must type to execute a
	// destructive operation. Required for Destructive, refused otherwise.
	Acknowledgement string
}

// Approval is the plan response. The UI shows Impact, and for a destructive
// operation asks the operator to type Acknowledgement, then sends Token (and
// the typed text) with the execute request before ExpiresAt.
type Approval struct {
	Token           string    `json:"token"`
	Operation       string    `json:"operation"`
	Risk            Risk      `json:"risk"`
	Impact          string    `json:"impact"`
	Acknowledgement string    `json:"acknowledgement,omitempty"`
	ExpiresAt       time.Time `json:"expiresAt"`
}

type pending struct {
	risk    Risk
	ack     string
	expires time.Time
}

// Authority issues and consumes approvals. Its key lives only in memory.
// All methods are safe for concurrent use.
type Authority struct {
	key     [32]byte
	now     func() time.Time
	mu      sync.Mutex
	pending map[string]pending
}

// New returns an Authority with a fresh random key.
func New() *Authority {
	a := &Authority{now: time.Now, pending: map[string]pending{}}
	// crypto/rand.Read never returns an error (it aborts the program if the
	// operating system's generator fails), and a zero key is impossible to
	// produce by chance.
	_, _ = rand.Read(a.key[:])
	return a
}

// Params returns the canonical encoding of an operation's parameters: the
// JSON encoding of v (struct fields in declaration order, map keys sorted).
func Params(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxParamBytes {
		return nil, errors.New("operation parameters too large")
	}
	return b, nil
}

func printable(s string, max int) bool {
	if len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (b Binding) validate() error {
	if b.Radio == "" || b.Session == "" || b.Operation == "" || !printable(b.Radio, maxField) || !printable(b.Session, maxField) || !printable(b.Operation, maxField) {
		return errors.New("approval requires a radio, a synchronized session and an operation")
	}
	if len(b.Params) > MaxParamBytes {
		return errors.New("operation parameters too large")
	}
	return nil
}

func (r Request) validate() error {
	switch r.Risk {
	case Disruptive:
		if r.Acknowledgement != "" {
			return errors.New("only destructive operations take an acknowledgement")
		}
	case Destructive:
		if strings.TrimSpace(r.Acknowledgement) != r.Acknowledgement || r.Acknowledgement == "" || !printable(r.Acknowledgement, MaxAckLength) {
			return errors.New("a destructive operation must define a printable acknowledgement of 1-64 bytes")
		}
	case Write:
		return errors.New("write operations use the confirm and revision contract, not an approval")
	default:
		return errors.New("unknown risk class")
	}
	if strings.TrimSpace(r.Impact) == "" || !printable(r.Impact, MaxImpact) {
		return errors.New("an approval needs a plain-language impact statement of at most 1000 bytes")
	}
	return nil
}

// digest binds id, binding, risk, acknowledgement and expiry. Every part is
// length-prefixed by networkproof.Digest, so fields cannot run into each other.
func (a *Authority) digest(id string, b Binding, p pending) string {
	var exp [8]byte
	binary.BigEndian.PutUint64(exp[:], uint64(p.expires.UnixNano()))
	return networkproof.Digest(a.key, "MeshBridge/approval/v1", []byte(id), []byte(b.Radio), []byte(b.Session),
		[]byte(b.Operation), b.Params, []byte(p.risk), []byte(p.ack), exp[:])
}

// Issue records a new approval for b and returns it.
func (a *Authority) Issue(b Binding, r Request) (Approval, error) {
	if err := b.validate(); err != nil {
		return Approval{}, err
	}
	if err := r.validate(); err != nil {
		return Approval{}, err
	}
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for k, p := range a.pending {
		if !now.Before(p.expires) {
			delete(a.pending, k)
		}
	}
	if len(a.pending) >= MaxPending {
		return Approval{}, errors.New("too many outstanding approvals; wait for them to expire")
	}
	p := pending{risk: r.Risk, ack: r.Acknowledgement, expires: now.Add(TTL)}
	a.pending[id] = p
	return Approval{Token: id + "." + a.digest(id, b, p), Operation: b.Operation, Risk: r.Risk, Impact: r.Impact,
		Acknowledgement: r.Acknowledgement, ExpiresAt: p.expires.UTC()}, nil
}

// Consume verifies token against b and, for a destructive approval, the
// typed acknowledgement, and removes the approval whatever the result. It
// returns the approved risk class.
func (a *Authority) Consume(b Binding, token, acknowledgement string) (Risk, error) {
	id, mac, ok := strings.Cut(token, ".")
	if !ok || len(id) != 32 || len(mac) != 64 {
		return "", ErrUnknown
	}
	a.mu.Lock()
	p, found := a.pending[id]
	delete(a.pending, id)
	now := a.now()
	a.mu.Unlock()
	if !found {
		return "", ErrUnknown
	}
	if !now.Before(p.expires) {
		return "", ErrExpired
	}
	if b.validate() != nil || subtle.ConstantTimeCompare([]byte(mac), []byte(a.digest(id, b, p))) != 1 {
		return "", ErrMismatch
	}
	if p.risk == Destructive && subtle.ConstantTimeCompare([]byte(acknowledgement), []byte(p.ack)) != 1 {
		return "", ErrAcknowledgement
	}
	return p.risk, nil
}

// Outstanding returns the number of approvals not yet consumed or expired.
func (a *Authority) Outstanding() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	now := a.now()
	for _, p := range a.pending {
		if now.Before(p.expires) {
			n++
		}
	}
	return n
}
