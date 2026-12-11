package radios

// Administration receipts (docs/ADMIN-AUDIT.md). Every administrative write
// made through the hub records a pending receipt before anything is sent to
// the radio and finalises it with the outcome. If the pending receipt cannot
// be written the operation is refused and nothing is sent; if finalising
// fails, the caller gets the radio result together with a ReceiptError.

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	"github.com/rbenzing/meshbridge/internal/session"
)

// SetAudit records receipts, the device inventory and firmware history in s.
// Call it before radios connect. Without a store (nil, as in unit tests and
// the legacy webapp.Handler constructor) writes run without receipts; the
// application always attaches one and refuses to start without it.
func (h *Hub) SetAudit(s *audit.Store) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.audit = s
}

// Audit returns the audit store, or nil when none is attached.
func (h *Hub) Audit() *audit.Store {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.audit
}

// ReceiptError reports an operation whose receipt could not be finalised:
// the receipt remains pending (an unknown outcome) while Outcome states what
// actually happened. Op is the operation's own error (nil when it
// succeeded); errors.Is and errors.As see both Op and Err.
type ReceiptError struct {
	Receipt string
	Outcome audit.Outcome
	Op      error
	Err     error
}

func (e *ReceiptError) Error() string {
	if e.Op == nil {
		return fmt.Sprintf("the radio operation completed (outcome %s), but its audit receipt could not be finalised and remains pending: %v", e.Outcome, e.Err)
	}
	return fmt.Sprintf("%v (outcome %s); additionally its audit receipt could not be finalised and remains pending: %v", e.Op, e.Outcome, e.Err)
}

func (e *ReceiptError) Unwrap() []error {
	if e.Op == nil {
		return []error{e.Err}
	}
	return []error{e.Op, e.Err}
}

// ErrNoReceipt prefixes the refusal of a write whose pending receipt could
// not be recorded.
var ErrNoReceipt = errors.New("audit receipt could not be recorded, so nothing was sent to the radio")

// rule maps a message fragment to an outcome and error class.
type rule struct {
	needle  string
	outcome audit.Outcome
	class   string
}

// sentRules classify MeshCore errors raised after a write may have been
// sent. The MeshCore client does not export typed errors, so its documented
// messages are matched (classify tests pin each class).
var sentRules = []rule{
	// The write was sent and the readback differs.
	{"readback mismatch", audit.Failed, "readback-mismatch"},
	// Sent, outcome unknown.
	{"uncertain", audit.Unverified, "unverified"},
	{"readback failed", audit.Unverified, "unverified"},
	{"did not confirm", audit.Unverified, "unverified"},
	{"reconnect and verify", audit.Unverified, "unverified"},
	{"interrupted", audit.Unverified, "unverified"},
	{"response", audit.Unverified, "unverified"},
	{"timeout", audit.Unverified, "unverified"},
	{"timed out", audit.Unverified, "unverified"},
	{"closed", audit.Unverified, "unverified"},
	{"broken pipe", audit.Unverified, "unverified"},
	{"eof", audit.Unverified, "unverified"},
	// The radio refused the write.
	{"rejected", audit.Failed, "radio-rejected"},
}

// refusalRules classify errors raised before anything was written.
var refusalRules = []rule{
	{"confirm", audit.Refused, "confirmation"},
	{"allowsecrets", audit.Refused, "confirmation"},
	{"strand", audit.Refused, "confirmation"},
	{"identity", audit.Refused, "identity"},
	{"different radio", audit.Refused, "identity"},
	{"refresh", audit.Refused, "stale"},
	{"changed", audit.Refused, "stale"},
	{"preview", audit.Refused, "stale"},
	{"expired", audit.Refused, "stale"},
	{"not synchronized", audit.Refused, "unavailable"},
	{"not connected", audit.Refused, "unavailable"},
	{"synchronize", audit.Refused, "unavailable"},
	{"removed", audit.Refused, "unavailable"},
	{"busy", audit.Refused, "unavailable"},
	{"blocked", audit.Refused, "unavailable"},
	{"waiting for the radio", audit.Refused, "unavailable"},
	{"automatic reconnect", audit.Refused, "unavailable"},
	{"use usb", audit.Refused, "unavailable"},
	{"login", audit.Refused, "unavailable"},
	{"logged in", audit.Refused, "unavailable"},
	{"not validated", audit.Refused, "unsupported"},
	{"allowlisted", audit.Refused, "unsupported"},
	{"unsupported", audit.Refused, "unsupported"},
	{"not supported", audit.Refused, "unsupported"},
	{"require", audit.Refused, "unsupported"},
	{"invalid", audit.Refused, "validation"},
	{"must", audit.Refused, "validation"},
	{"unknown", audit.Refused, "validation"},
	{"ambiguous", audit.Refused, "validation"},
	{"undefined", audit.Refused, "validation"},
	{"too large", audit.Refused, "validation"},
	{"too long", audit.Refused, "validation"},
	{"exceed", audit.Refused, "validation"},
	{"out of range", audit.Refused, "validation"},
	{"outside", audit.Refused, "validation"},
	{"nothing to write", audit.Refused, "validation"},
	{"unchanged", audit.Refused, "validation"},
	{"not writable", audit.Refused, "validation"},
	{"read-only", audit.Refused, "validation"},
	{"not exactly representable", audit.Refused, "validation"},
	{"not reported", audit.Refused, "validation"},
	{"not an allowed", audit.Refused, "validation"},
	{"not saved", audit.Refused, "validation"},
	{"already saved", audit.Refused, "validation"},
	{"this radio", audit.Refused, "validation"},
}

func match(msg string, rules []rule) (rule, bool) {
	for _, r := range rules {
		if strings.Contains(msg, r.needle) {
			return r, true
		}
	}
	return rule{}, false
}

// refreshError is a failed read after a verified write: the write itself is
// verified. Its message is the read error's.
type refreshError struct{ err error }

func (e *refreshError) Error() string { return e.err.Error() }
func (e *refreshError) Unwrap() error { return e.err }

// classify maps an operation error to a receipt outcome and error class.
//
// Meshtastic: session.ErrUnverified prefixes every settings-write error
// after which the radio may hold the new settings (meshtastic_settings.go);
// the remaining post-send errors are the named "not written", "not
// committed", "commit was rejected" and "reports a different" cases, so
// every other error is a refusal before sending.
//
// MeshCore: errors are matched against the client's post-send messages,
// then its refusals. Anything unmatched is "unverified": when MeshBridge
// cannot show that nothing reached the radio, the receipt does not claim it.
func classify(err error, protocol string) (audit.Outcome, string) {
	if err == nil {
		return audit.Verified, ""
	}
	if errors.Is(err, session.ErrUnverified) {
		return audit.Unverified, "unverified"
	}
	var refresh *refreshError
	if errors.As(err, &refresh) {
		return audit.Verified, "refresh-failed"
	}
	if errors.Is(err, ErrNoReceipt) {
		return audit.Refused, "audit"
	}
	for _, a := range []error{approval.ErrUnknown, approval.ErrExpired, approval.ErrMismatch, approval.ErrAcknowledgement} {
		if errors.Is(err, a) {
			return audit.Refused, "approval"
		}
	}
	msg := strings.ToLower(err.Error())
	if protocol == "meshtastic" {
		switch {
		case strings.Contains(msg, "commit was rejected"):
			return audit.Unverified, "unverified"
		case strings.Contains(msg, "reports a different"):
			return audit.Failed, "readback-mismatch"
		case strings.Contains(msg, "not written"), strings.Contains(msg, "not committed"), strings.Contains(msg, "not executed"):
			return audit.Failed, "radio-rejected"
		}
		if r, ok := match(msg, refusalRules); ok {
			return r.outcome, r.class
		}
		return audit.Refused, "validation"
	}
	if r, ok := match(msg, sentRules); ok {
		return r.outcome, r.class
	}
	if r, ok := match(msg, refusalRules); ok {
		return r.outcome, r.class
	}
	return audit.Unverified, "unclassified"
}

// identityOf is the device identity of a synchronized session of protocol.
func identityOf(s session.Snapshot, protocol string) string {
	t := target(s)
	if t.Protocol != protocol {
		return ""
	}
	return t.Identity
}

// audited runs one administrative write with a receipt. The caller holds
// whatever lock run needs. b.Protocol, Operation and Risk are set by the
// caller; the radio and device identity are filled in here.
func audited[T any](h *Hub, e *Entry, b audit.Begin, run func() (T, error), describe func(T) audit.Final) (T, error) {
	store := h.Audit()
	if store == nil {
		return run()
	}
	b.Radio = e.ID
	if b.Identity == "" {
		b.Identity = identityOf(e.Manager.Snapshot(0), b.Protocol)
	}
	id, err := store.Begin(b)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("%w: %v", ErrNoReceipt, err)
	}
	v, opErr := run()
	var f audit.Final
	if opErr == nil && describe != nil {
		f = describe(v)
	}
	// A successful call is verified unless describe says otherwise (for
	// example a command whose effect cannot be read back).
	if opErr != nil || f.Outcome == "" {
		f.Outcome, f.ErrorClass = classify(opErr, b.Protocol)
	}
	if ferr := store.Finish(id, f); ferr != nil {
		return v, &ReceiptError{Receipt: id, Outcome: f.Outcome, Op: opErr, Err: ferr}
	}
	return v, opErr
}

// acks lists the acknowledgement flags set on a request, by name.
func acks(flags ...any) []string {
	var out []string
	for i := 0; i+1 < len(flags); i += 2 {
		if set, _ := flags[i+1].(bool); set {
			out = append(out, flags[i].(string))
		}
	}
	return out
}

// changedKeys returns the sorted keys of a change map (names, never values).
func changedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// meshtasticFinal describes a verified Meshtastic section write: digests of
// the redacted before and after sections and the executed plan.
func meshtasticFinal(r session.MeshtasticEditResult) audit.Final {
	return audit.Final{Before: r.Before.SectionView, After: r.After.SectionView,
		Plan: &audit.Plan{Strategy: r.Plan.Strategy, Reboot: r.Plan.Reboot, Rebooted: r.Rebooted, Reason: r.Plan.Reason}}
}

// CurrentDevice returns the opaque audit device ID of the device connected
// to radio e.
func (h *Hub) CurrentDevice(e *Entry) (string, error) {
	store := h.Audit()
	if store == nil {
		return "", errors.New("audit store unavailable")
	}
	s := e.Manager.Snapshot(0)
	id := identityOf(s, s.Spec.Protocol)
	if id == "" {
		return "", errors.New("no synchronized radio: connect it, or choose a device from the inventory")
	}
	return store.DeviceID(s.Spec.Protocol, id), nil
}

// recordInventory updates the inventory for a ready session; failures are
// kept by the store (LastError) and never affect the radio session.
func (h *Hub) recordInventory(r audit.DeviceReport) {
	if s := h.Audit(); s != nil {
		_ = s.RecordDevice(r)
	}
}

// inventoryDue returns the inventory report of a ready session when the
// connection, identity, model or firmware changed since the last record.
// The caller holds e.mu.
func (h *Hub) inventoryDue(e *Entry, s session.Snapshot) (audit.DeviceReport, bool) {
	if !s.Ready || !s.Connected || h.Audit() == nil {
		return audit.DeviceReport{}, false
	}
	r := audit.DeviceReport{Radio: e.ID, Protocol: s.Spec.Protocol, Identity: identityOf(s, s.Spec.Protocol), Transport: s.Spec.Kind}
	switch {
	case r.Identity == "":
		return r, false
	case r.Protocol == "meshtastic":
		_, model, firmware, _, err := e.Manager.MeshtasticIdentity()
		if err != nil {
			return r, false
		}
		r.Model, r.Firmware = model, firmware
	case r.Protocol == "meshcore" && s.MeshCore != nil:
		r.Model, r.Firmware = s.MeshCore.Device.Model, s.MeshCore.Device.Firmware
	default:
		return r, false
	}
	k := fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%s", e.epoch, r.Identity, r.Model, r.Firmware, r.Transport)
	if k == e.inventory {
		return r, false
	}
	e.inventory = k
	return r, true
}
