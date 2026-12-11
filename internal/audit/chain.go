package audit

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/vault"
)

// Entry kinds. A receipt is a begin entry (outcome pending) and, once the
// outcome is known, a final entry. Both are appended to the chain; neither
// is ever updated, except that operator deletion replaces an entry's content
// with an authenticated tombstone (kind deleted) that keeps its link.
const (
	kindBegin   = "begin"
	kindFinal   = "final"
	kindDeleted = "deleted"
)

// ErrChainState is returned when the chain state record fails
// authentication: appends are refused until the operator verifies the chain
// and, if needed, deletes all receipts to start a new chain.
var ErrChainState = errors.New("audit chain state record failed authentication; verify the audit chain (delete all receipts to start a new chain)")

type beginRecord struct {
	Radio        string   `json:"radio,omitempty"`
	Protocol     string   `json:"protocol"`
	Identity     string   `json:"identity,omitempty"`
	Target       string   `json:"target,omitempty"`
	Subject      string   `json:"subject,omitempty"`
	Risk         string   `json:"risk"`
	Changes      []string `json:"changes,omitempty"`
	Acknowledged []string `json:"acknowledged,omitempty"`
	Approved     bool     `json:"approved,omitempty"`
	AppVersion   string   `json:"appVersion"`
}

type finalRecord struct {
	ErrorClass string `json:"errorClass,omitempty"`
	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
	Plan       *Plan  `json:"plan,omitempty"`
}

type entryPayload struct {
	Begin *beginRecord `json:"begin,omitempty"`
	Final *finalRecord `json:"final,omitempty"`
}

// entryColumns are the plaintext (indexed) columns of an entry, all bound into
// its digest and its encryption's associated data.
type entryColumns struct {
	seq       int64
	receipt   string
	kind      string
	t         int64
	device    string
	operation string
	outcome   string
}

func (c entryColumns) aad() []byte {
	return aad("entry", c.seq, c.receipt, c.kind, c.t, c.device, c.operation, c.outcome)
}

// digest is the keyed digest of an entry's columns and plaintext payload.
func (s *Store) digest(c entryColumns, plain []byte) string {
	b, _ := json.Marshal([]any{c.seq, c.receipt, c.kind, c.t, c.device, c.operation, c.outcome, string(plain)})
	return vault.Index(s.digestKey, "entry", string(b))
}

// link chains an entry to its predecessor's link.
func (s *Store) link(seq int64, digest, prev string) string {
	return vault.Index(s.chainKey, "link", strconv.FormatInt(seq, 10)+"|"+digest+"|"+prev)
}

func (s *Store) genesis() string { return vault.Index(s.chainKey, "genesis", "") }

// tombstone authenticates an operator deletion: without the key an entry
// cannot be turned into a tombstone that verifies.
func (s *Store) tombstone(seq int64, digest string) string {
	return vault.Index(s.chainKey, "tombstone", strconv.FormatInt(seq, 10)+"|"+digest)
}

type chainState struct {
	anchorSeq int64
	anchorMAC string
	headSeq   int64
	headMAC   string
	pruned    int64
}

func (s *Store) chainMAC(c chainState) string {
	return vault.Index(s.chainKey, "state", fmt.Sprintf("%d|%s|%d|%s|%d", c.anchorSeq, c.anchorMAC, c.headSeq, c.headMAC, c.pruned))
}

// readChainRaw returns the chain state and whether it authenticates.
func (s *Store) readChainRaw(tx *storage.Tx) (chainState, bool, error) {
	rows, e := tx.Query(`SELECT anchor_seq,anchor_mac,head_seq,head_mac,pruned,mac FROM audit_chain WHERE id=1`)
	if e != nil {
		return chainState{}, false, e
	}
	var c chainState
	var as, hs, pr int
	var mac string
	if len(rows) != 1 || rows[0].Scan(&as, &c.anchorMAC, &hs, &c.headMAC, &pr, &mac) != nil {
		return chainState{}, false, nil
	}
	c.anchorSeq, c.headSeq, c.pruned = int64(as), int64(hs), int64(pr)
	return c, subtle.ConstantTimeCompare([]byte(mac), []byte(s.chainMAC(c))) == 1, nil
}

func (s *Store) readChain(tx *storage.Tx) (chainState, error) {
	c, ok, e := s.readChainRaw(tx)
	if e != nil {
		return c, e
	}
	if !ok {
		return c, ErrChainState
	}
	return c, nil
}

func (s *Store) writeChain(tx *storage.Tx, c chainState) error {
	return tx.Exec(`INSERT OR REPLACE INTO audit_chain VALUES(1,?,?,?,?,?,?)`, c.anchorSeq, c.anchorMAC, c.headSeq, c.headMAC, c.pruned, s.chainMAC(c))
}

// appendEntry encrypts and chains one entry at the head.
func (s *Store) appendEntry(tx *storage.Tx, c *chainState, cols entryColumns, p entryPayload) error {
	cols.seq = c.headSeq + 1
	plain, e := json.Marshal(p)
	if e != nil {
		return e
	}
	defer clear(plain)
	enc, e := vault.Seal(s.aead, plain, cols.aad())
	if e != nil {
		return e
	}
	digest := s.digest(cols, plain)
	mac := s.link(cols.seq, digest, c.headMAC)
	if e = tx.Exec(`INSERT INTO audit_entries VALUES(?,?,?,?,?,?,?,?,?,?)`, cols.seq, cols.receipt, cols.kind, cols.t, cols.device, cols.operation, cols.outcome, enc, digest, mac); e != nil {
		return e
	}
	c.headSeq, c.headMAC = cols.seq, mac
	return s.writeChain(tx, *c)
}

// prune removes every entry up to and including through, which must exist,
// and moves the anchor there.
func (s *Store) prune(tx *storage.Tx, c *chainState, through int64) (int, error) {
	rows, e := tx.Query(`SELECT mac FROM audit_entries WHERE seq=?`, through)
	if e != nil {
		return 0, e
	}
	var mac string
	if len(rows) != 1 || rows[0].Scan(&mac) != nil {
		return 0, errors.New("audit: prune point missing")
	}
	n, _, e := queryInt(tx, `SELECT COUNT(*) FROM audit_entries WHERE seq<=?`, through)
	if e != nil {
		return 0, e
	}
	if e = tx.Exec(`DELETE FROM audit_entries WHERE seq<=?`, through); e != nil {
		return 0, e
	}
	c.anchorSeq, c.anchorMAC, c.pruned = through, mac, c.pruned+n
	return int(n), s.writeChain(tx, *c)
}

func newReceiptID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Begin records a pending receipt and returns its ID. Callers must not send
// anything to the radio unless Begin succeeds.
func (s *Store) Begin(b Begin) (string, error) {
	if e := b.validate(); e != nil {
		return "", e
	}
	s.maybeEnforce()
	id := newReceiptID()
	device := ""
	if b.Identity != "" {
		device = s.DeviceID(b.Protocol, b.Identity)
	}
	rec := &beginRecord{Radio: b.Radio, Protocol: b.Protocol, Identity: b.Identity, Target: b.Target, Subject: b.Subject, Risk: b.Risk,
		Changes: b.Changes, Acknowledged: b.Acknowledged, Approved: b.Approved, AppVersion: s.version}
	err := s.db.Transaction(func(tx *storage.Tx) error {
		c, e := s.readChain(tx)
		if e != nil {
			return e
		}
		return s.appendEntry(tx, &c, entryColumns{receipt: id, kind: kindBegin, t: ms(s.now()), device: device, operation: b.Operation, outcome: string(Pending)}, entryPayload{Begin: rec})
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// stateDigest is the keyed digest of a redacted state, or "" for none.
func (s *Store) stateDigest(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", errors.New("audit: state cannot be encoded")
	}
	if string(b) == "null" {
		return "", nil
	}
	return vault.Index(s.digestKey, "state", string(b)), nil
}

// Finish appends the outcome of receipt id. A receipt is finalised once.
func (s *Store) Finish(id string, f Final) error {
	if len(id) != 32 {
		return errors.New("audit: invalid receipt ID")
	}
	if !f.Outcome.Valid() || f.Outcome == Pending {
		return errors.New("audit: a final outcome is required")
	}
	if f.ErrorClass != "" && !classPattern.MatchString(f.ErrorClass) {
		return errors.New("audit: invalid error class")
	}
	if f.Plan != nil && !printable(f.Plan.Reason, 512) || f.Plan != nil && !printable(f.Plan.Strategy, 32) {
		return errors.New("audit: invalid plan")
	}
	before, e := s.stateDigest(f.Before)
	if e != nil {
		return e
	}
	after, e := s.stateDigest(f.After)
	if e != nil {
		return e
	}
	rec := &finalRecord{ErrorClass: f.ErrorClass, Before: before, After: after, Plan: f.Plan}
	return s.db.Transaction(func(tx *storage.Tx) error {
		c, e := s.readChain(tx)
		if e != nil {
			return e
		}
		rows, e := tx.Query(`SELECT kind,device,operation FROM audit_entries WHERE receipt=?`, id)
		if e != nil {
			return e
		}
		var device, operation string
		begun := false
		for _, r := range rows {
			var kind, d, op string
			if e = r.Scan(&kind, &d, &op); e != nil {
				return e
			}
			switch kind {
			case kindFinal:
				return errors.New("audit: receipt already finalised")
			case kindBegin:
				begun, device, operation = true, d, op
			}
		}
		if !begun {
			return errors.New("audit: unknown receipt")
		}
		return s.appendEntry(tx, &c, entryColumns{receipt: id, kind: kindFinal, t: ms(s.now()), device: device, operation: operation, outcome: string(f.Outcome)}, entryPayload{Final: rec})
	})
}

// systemReceipt records an action of the store itself (deletion, retention)
// as a verified receipt inside tx.
func (s *Store) systemReceipt(tx *storage.Tx, operation, target string, changes []string) error {
	c, e := s.readChain(tx)
	if e != nil {
		return e
	}
	id := newReceiptID()
	t := ms(s.now())
	if e = s.appendEntry(tx, &c, entryColumns{receipt: id, kind: kindBegin, t: t, operation: operation, outcome: string(Pending)},
		entryPayload{Begin: &beginRecord{Protocol: systemProtocol, Target: target, Risk: "write", Changes: changes, AppVersion: s.version}}); e != nil {
		return e
	}
	return s.appendEntry(tx, &c, entryColumns{receipt: id, kind: kindFinal, t: t, operation: operation, outcome: string(Verified)}, entryPayload{Final: &finalRecord{}})
}

const verifyPage = 500

// Verify checks the whole chain: the chain state record, every entry's
// encryption and digest, every link from the anchor to the recorded head,
// and every tombstone. It reports the first break. It cannot detect the
// replacement of the whole database by an older copy (see docs/ADMIN-AUDIT.md).
func (s *Store) Verify() (VerifyReport, error) {
	var rep VerifyReport
	err := s.db.Transaction(func(tx *storage.Tx) error {
		c, ok, e := s.readChainRaw(tx)
		if e != nil {
			return e
		}
		rep = VerifyReport{Pruned: c.pruned, AnchorSeq: c.anchorSeq, HeadSeq: c.headSeq}
		fail := func(seq int64, reason string) error { rep.Break = &Break{Seq: seq, Reason: reason}; return nil }
		if !ok {
			return fail(0, "chain state record is missing or was modified")
		}
		if n, _, e := queryInt(tx, `SELECT COUNT(*) FROM audit_entries WHERE seq<=?`, c.anchorSeq); e != nil {
			return e
		} else if n > 0 {
			return fail(c.anchorSeq, "entries exist before the chain anchor")
		}
		prev, last := c.anchorMAC, c.anchorSeq
		for {
			rows, e := tx.Query(`SELECT seq,receipt,kind,t,device,operation,outcome,payload,digest,mac FROM audit_entries WHERE seq>? ORDER BY seq LIMIT ?`, last, int64(verifyPage))
			if e != nil {
				return e
			}
			for _, row := range rows {
				var cols entryColumns
				var seq, t int
				var payload, digest, mac string
				if row.Scan(&seq, &cols.receipt, &cols.kind, &t, &cols.device, &cols.operation, &cols.outcome, &payload, &digest, &mac) != nil {
					return fail(last+1, "entry has invalid column types")
				}
				cols.seq, cols.t = int64(seq), int64(t)
				if cols.seq > c.headSeq {
					return fail(cols.seq, "entries exist after the recorded head")
				}
				switch cols.kind {
				case kindDeleted:
					if subtle.ConstantTimeCompare([]byte(payload), []byte(s.tombstone(cols.seq, digest))) != 1 {
						return fail(cols.seq, "deleted entry has an invalid tombstone (not deleted by MeshBridge)")
					}
					rep.Deleted++
				case kindBegin, kindFinal:
					plain, e := s.unseal(payload, cols.aad(), nil)
					if e != nil {
						return fail(cols.seq, "entry failed authentication (modified content or columns)")
					}
					same := subtle.ConstantTimeCompare([]byte(digest), []byte(s.digest(cols, plain))) == 1
					clear(plain)
					if !same {
						return fail(cols.seq, "entry does not match its digest")
					}
				default:
					return fail(cols.seq, "entry has an unknown kind")
				}
				if subtle.ConstantTimeCompare([]byte(mac), []byte(s.link(cols.seq, digest, prev))) != 1 {
					return fail(cols.seq, "chain link broken: an earlier entry was removed, reordered or modified")
				}
				prev, last = mac, cols.seq
				rep.Entries++
			}
			if len(rows) < verifyPage {
				break
			}
		}
		switch {
		case last < c.headSeq:
			return fail(last+1, "chain ends before the recorded head: entries were removed from the end")
		case last > c.headSeq:
			return fail(c.headSeq+1, "entries exist after the recorded head")
		case subtle.ConstantTimeCompare([]byte(prev), []byte(c.headMAC)) != 1:
			return fail(last, "the last entry does not match the recorded head")
		}
		rep.OK = true
		return nil
	})
	return rep, err
}
