// Package audit is the encrypted administration audit store: tamper-evident
// receipts for every administrative write, the device inventory and firmware
// history (docs/ADMIN-AUDIT.md, docs/ENCRYPTION.md, docs/STORAGE.md).
//
// Receipts are written before anything is sent to a radio (Begin, outcome
// "pending") and finalised afterwards (Finish). Both steps append an entry to
// a hash chain keyed with a store-derived key; Verify reports where the chain
// breaks. Secret values are never stored: callers pass redacted states, of
// which only keyed digests are kept, and changed field names without values.
package audit

import (
	"errors"
	"regexp"
	"time"
	"unicode/utf8"
)

// Outcome is a receipt's result.
type Outcome string

const (
	// Pending: written before the operation; a pending receipt that is never
	// finalised records an unknown outcome (crash, power loss, store failure).
	Pending Outcome = "pending"
	// Verified: the radio accepted the change and a readback matched.
	Verified Outcome = "verified"
	// Unverified: something may have been sent but the result is unknown.
	Unverified Outcome = "unverified"
	// Refused: rejected before anything was written (validation,
	// confirmation, stale state, identity, approval).
	Refused Outcome = "refused"
	// Failed: the radio rejected the write, or the readback differs.
	Failed Outcome = "failed"
)

// Valid reports whether o is a defined outcome.
func (o Outcome) Valid() bool {
	switch o {
	case Pending, Verified, Unverified, Refused, Failed:
		return true
	}
	return false
}

// Begin describes an administrative write before it is attempted. Identity
// and Subject are device identifiers: they are stored encrypted and returned
// only when identifiers are requested. Nothing here may hold a secret value.
type Begin struct {
	Radio     string   // MeshBridge radio session ID ("default", ...)
	Protocol  string   // meshtastic, meshcore (meshbridge for the store's own entries)
	Identity  string   // local device identity (node number or public key)
	Operation string   // operation ID, for example "meshtastic.section.set"
	Target    string   // section, setting or slot; never an identifier or value
	Subject   string   // another node the operation addresses (contact or remote node key)
	Risk      string   // write, disruptive or destructive
	Changes   []string // names of the changed fields, never their values
	// Acknowledged lists the operator acknowledgements the request carried
	// (confirmReboot, allowSecrets, acceptStrandRisk, ...).
	Acknowledged []string
	// Approved: a server-issued approval was presented (disruptive and
	// destructive operations).
	Approved bool
}

// Plan is the restart plan of a write as executed.
type Plan struct {
	Strategy string `json:"strategy,omitempty"` // direct or transaction (Meshtastic)
	Reboot   bool   `json:"reboot"`
	Rebooted bool   `json:"rebooted"`
	Reason   string `json:"reason,omitempty"`
}

// Final is a receipt's result. Before and After are redacted states (no
// secrets); only their keyed digests are stored.
type Final struct {
	Outcome    Outcome
	ErrorClass string
	Before     any
	After      any
	Plan       *Plan
}

// Receipt is one administrative write as listed or exported.
type Receipt struct {
	ID           string     `json:"id"`
	Seq          int64      `json:"seq"`
	Time         time.Time  `json:"time"`
	Finished     *time.Time `json:"finished,omitempty"`
	Device       string     `json:"device,omitempty"` // opaque per-installation device ID
	Radio        string     `json:"radio,omitempty"`
	Identity     string     `json:"identity,omitempty"` // only with identifiers
	Subject      string     `json:"subject,omitempty"`  // only with identifiers
	Protocol     string     `json:"protocol"`
	Operation    string     `json:"operation"`
	Target       string     `json:"target,omitempty"`
	Risk         string     `json:"risk"`
	Outcome      Outcome    `json:"outcome"`
	ErrorClass   string     `json:"errorClass,omitempty"`
	Changes      []string   `json:"changes"`
	Acknowledged []string   `json:"acknowledged"`
	Approved     bool       `json:"approved"`
	Before       string     `json:"before,omitempty"` // keyed digest of the redacted state
	After        string     `json:"after,omitempty"`
	Plan         *Plan      `json:"plan,omitempty"`
	AppVersion   string     `json:"appVersion"`
}

// Query selects receipts, newest first. Zero values do not filter.
type Query struct {
	Device      string
	Operation   string
	Outcome     Outcome
	From, To    time.Time
	Before      int64 // return receipts with Seq < Before (paging cursor)
	Limit       int   // DefaultLimit when 0, at most MaxLimit
	Identifiers bool  // include identity, subject (and radio in exports)
}

// Page is one page of receipts; Next is the cursor for the following page
// (0 when there are no more).
type Page struct {
	Receipts []Receipt `json:"receipts"`
	Next     int64     `json:"next,omitempty"`
}

// Query bounds.
const (
	DefaultLimit = 100
	MaxLimit     = 500
)

// Retention bounds the store. Receipts older than ReceiptDays and the oldest
// beyond MaxReceipts are removed from the start of the chain; devices not seen
// for DeviceDays are removed with their firmware history.
type Retention struct {
	ReceiptDays int `json:"receiptDays"`
	MaxReceipts int `json:"maxReceipts"`
	DeviceDays  int `json:"deviceDays"`
}

// DefaultRetention applies until the operator changes it.
var DefaultRetention = Retention{ReceiptDays: 365, MaxReceipts: 100000, DeviceDays: 730}

func (r Retention) validate() error {
	if r.ReceiptDays < 1 || r.ReceiptDays > 3650 || r.DeviceDays < 1 || r.DeviceDays > 3650 {
		return errors.New("retention days must be 1–3650")
	}
	if r.MaxReceipts < 1000 || r.MaxReceipts > 1000000 {
		return errors.New("maxReceipts must be 1000–1000000")
	}
	return nil
}

// DeviceReport is what the hub knows about a connected device.
type DeviceReport struct {
	Radio     string
	Protocol  string
	Identity  string
	Model     string
	Firmware  string
	Transport string
}

// Device is one inventory record.
type Device struct {
	ID        string    `json:"id"`
	Protocol  string    `json:"protocol"`
	Identity  string    `json:"identity,omitempty"` // only with identifiers
	Model     string    `json:"model,omitempty"`
	Firmware  string    `json:"firmware,omitempty"`
	Transport string    `json:"transport,omitempty"`
	Radio     string    `json:"radio,omitempty"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
	// Retired is set when the device was factory reset (RetireDevice): the
	// record is kept under its own ID and the radio is inventoried anew.
	Retired   *time.Time `json:"retired,omitempty"`
	RetiredBy string     `json:"retiredBy,omitempty"`
}

// Firmware history sources.
const (
	SourceFirstSeen = "first-seen" // version reported when the device was first inventoried
	SourceObserved  = "observed"   // the device reported a different version on connect
	SourceFlash     = "flash"      // a firmware flash job ended (RecordFirmwareFlash)
	SourceReset     = "reset"      // the device was factory reset and retired (RetireDevice)
)

// FlashReport is what the firmware manager reports when a flash job ends.
// Artifact identifies the image (name and digest), never a local path.
type FlashReport struct {
	Protocol string
	Identity string
	Model    string
	From     string
	To       string
	Outcome  Outcome // verified, unverified, failed or refused
	Artifact string
	Detail   string // short, non-secret explanation
}

// FirmwareEvent is one firmware history entry.
type FirmwareEvent struct {
	Seq      int64     `json:"seq"`
	Device   string    `json:"device"`
	Identity string    `json:"identity,omitempty"` // only with identifiers
	Protocol string    `json:"protocol"`
	Time     time.Time `json:"time"`
	From     string    `json:"from,omitempty"`
	To       string    `json:"to"`
	Source   string    `json:"source"`
	Outcome  Outcome   `json:"outcome,omitempty"`
	Artifact string    `json:"artifact,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}

// VerifyReport is the result of a chain verification.
type VerifyReport struct {
	OK        bool   `json:"ok"`
	Entries   int    `json:"entries"`   // entries checked (begin, final and deleted)
	Deleted   int    `json:"deleted"`   // entries deleted by the operator (tombstones)
	Pruned    int64  `json:"pruned"`    // entries removed from the start by retention or delete-all
	AnchorSeq int64  `json:"anchorSeq"` // the chain starts after this sequence number
	HeadSeq   int64  `json:"headSeq"`   // the recorded last sequence number
	Break     *Break `json:"break,omitempty"`
}

// Break locates the first inconsistency.
type Break struct {
	Seq    int64  `json:"seq"`
	Reason string `json:"reason"`
}

// DeleteRequest removes one device's receipts, inventory and firmware history
// (Device, from the inventory or a receipt), or everything (All).
type DeleteRequest struct {
	Device string `json:"device,omitempty"`
	All    bool   `json:"all,omitempty"`
}

// Deleted counts what Delete removed.
type Deleted struct {
	Entries        int `json:"entries"`
	Devices        int `json:"devices"`
	FirmwareEvents int `json:"firmwareEvents"`
}

// ExportRequest is the body of an audit export.
type ExportRequest struct {
	Format             string `json:"format"` // json or csv
	IncludeIdentifiers bool   `json:"includeIdentifiers"`
	Device             string `json:"device,omitempty"`
	Operation          string `json:"operation,omitempty"`
	Outcome            string `json:"outcome,omitempty"`
	From               string `json:"from,omitempty"`
	To                 string `json:"to,omitempty"`
}

// Export is a generated file for the operator to save.
type Export struct {
	Filename string `json:"filename"`
	Mime     string `json:"mime"`
	Content  string `json:"content"`
}

var (
	operationPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z0-9][a-z0-9-]*){0,5}$`)
	classPattern     = regexp.MustCompile(`^[a-z][a-z-]{0,31}$`)
	ackPattern       = regexp.MustCompile(`^[a-zA-Z]{1,32}$`)
	devicePattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidOperation reports whether id is a valid operation ID: lower-case
// dot-separated words, at most 64 bytes (for example "meshtastic.reboot").
func ValidOperation(id string) bool { return len(id) <= 64 && operationPattern.MatchString(id) }

// printable accepts valid UTF-8 without control characters, up to max bytes.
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

func validProtocol(p string, system bool) bool {
	return p == "meshtastic" || p == "meshcore" || (system && p == systemProtocol)
}

// validRisk: write, disruptive, destructive, or secret (an operation that
// releases secret material, such as a sealed identity key export).
func validRisk(r string) bool {
	return r == "write" || r == "disruptive" || r == "destructive" || r == "secret"
}

func (b Begin) validate() error {
	if !validProtocol(b.Protocol, false) {
		return errors.New("audit: protocol must be meshtastic or meshcore")
	}
	if len(b.Operation) > 64 || !operationPattern.MatchString(b.Operation) {
		return errors.New("audit: invalid operation ID")
	}
	if !validRisk(b.Risk) {
		return errors.New("audit: invalid risk class")
	}
	if !printable(b.Radio, 40) || !printable(b.Identity, 128) || !printable(b.Target, 128) || !printable(b.Subject, 128) {
		return errors.New("audit: invalid radio, identity, target or subject")
	}
	if len(b.Changes) > 64 || len(b.Acknowledged) > 8 {
		return errors.New("audit: too many changes or acknowledgements")
	}
	for _, c := range b.Changes {
		if c == "" || !printable(c, 128) {
			return errors.New("audit: invalid changed field name")
		}
	}
	for _, a := range b.Acknowledged {
		if !ackPattern.MatchString(a) {
			return errors.New("audit: invalid acknowledgement name")
		}
	}
	return nil
}
