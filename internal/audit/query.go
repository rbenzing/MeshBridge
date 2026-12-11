package audit

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/internal/storage"
)

func limit(n, def, max int) int {
	if n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// ParseTime accepts RFC 3339 or Unix milliseconds; empty is the zero time.
func ParseTime(v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	if n, e := strconv.ParseInt(v, 10, 64); e == nil {
		return time.UnixMilli(n).UTC(), nil
	}
	t, e := time.Parse(time.RFC3339Nano, v)
	if e != nil {
		return time.Time{}, errors.New("times must be RFC 3339 or Unix milliseconds")
	}
	return t.UTC(), nil
}

func (q Query) validate() (from, to, before int64, err error) {
	if q.Device != "" && !devicePattern.MatchString(q.Device) {
		return 0, 0, 0, errors.New("invalid device")
	}
	if q.Operation != "" && (len(q.Operation) > 64 || !operationPattern.MatchString(q.Operation)) {
		return 0, 0, 0, errors.New("invalid operation")
	}
	if q.Outcome != "" && !q.Outcome.Valid() {
		return 0, 0, 0, errors.New("outcome must be pending, verified, unverified, refused or failed")
	}
	if q.Before < 0 {
		return 0, 0, 0, errors.New("invalid cursor")
	}
	from, to, before = math.MinInt64, math.MaxInt64, math.MaxInt64
	if !q.From.IsZero() {
		from = ms(q.From)
	}
	if !q.To.IsZero() {
		to = ms(q.To)
	}
	if from > to {
		return 0, 0, 0, errors.New("from must not be after to")
	}
	if q.Before > 0 {
		before = q.Before
	}
	return from, to, before, nil
}

// List returns receipts matching q, newest first.
func (s *Store) List(q Query) (Page, error) {
	from, to, before, err := q.validate()
	if err != nil {
		return Page{}, err
	}
	n := limit(q.Limit, DefaultLimit, MaxLimit)
	page := Page{Receipts: []Receipt{}}
	err = s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT b.seq,b.receipt,b.t,b.device,b.operation,b.payload,`+
			`COALESCE(f.seq,0),COALESCE(f.t,0),COALESCE(f.outcome,''),COALESCE(f.payload,'') `+
			`FROM audit_entries b LEFT JOIN audit_entries f ON f.receipt=b.receipt AND f.kind='final' `+
			`WHERE b.kind='begin' AND b.seq<? AND (?='' OR b.device=?) AND (?='' OR b.operation=?) AND b.t>=? AND b.t<=? `+
			`AND (?='' OR COALESCE(f.outcome,'pending')=?) ORDER BY b.seq DESC LIMIT ?`,
			before, q.Device, q.Device, q.Operation, q.Operation, from, to, string(q.Outcome), string(q.Outcome), int64(n+1))
		if e != nil {
			return e
		}
		for i, row := range rows {
			if i == n {
				page.Next = page.Receipts[n-1].Seq
				break
			}
			r, e := s.receipt(row, q.Identifiers)
			if e != nil {
				return e
			}
			page.Receipts = append(page.Receipts, r)
		}
		return nil
	})
	if err != nil {
		return Page{}, err
	}
	return page, nil
}

// receipt decrypts a joined begin/final row.
func (s *Store) receipt(row storage.Row, identifiers bool) (Receipt, error) {
	var bseq, bt, fseq, ft int
	var id, device, operation, bp, outcome, fp string
	if e := row.Scan(&bseq, &id, &bt, &device, &operation, &bp, &fseq, &ft, &outcome, &fp); e != nil {
		return Receipt{}, e
	}
	var p entryPayload
	bc := entryColumns{seq: int64(bseq), receipt: id, kind: kindBegin, t: int64(bt), device: device, operation: operation, outcome: string(Pending)}
	if _, e := s.unseal(bp, bc.aad(), &p); e != nil || p.Begin == nil {
		return Receipt{}, fmt.Errorf("audit receipt %d failed authentication; run verify", bseq)
	}
	b := p.Begin
	r := Receipt{ID: id, Seq: int64(bseq), Time: time.UnixMilli(int64(bt)).UTC(), Device: device, Radio: b.Radio, Protocol: b.Protocol,
		Operation: operation, Target: b.Target, Risk: b.Risk, Outcome: Pending, Changes: nonNil(b.Changes), Acknowledged: nonNil(b.Acknowledged),
		Approved: b.Approved, AppVersion: b.AppVersion}
	if identifiers {
		r.Identity, r.Subject = b.Identity, b.Subject
	}
	if fseq != 0 {
		var fpay entryPayload
		fc := entryColumns{seq: int64(fseq), receipt: id, kind: kindFinal, t: int64(ft), device: device, operation: operation, outcome: outcome}
		if _, e := s.unseal(fp, fc.aad(), &fpay); e != nil || fpay.Final == nil || !Outcome(outcome).Valid() {
			return Receipt{}, fmt.Errorf("audit receipt %d failed authentication; run verify", fseq)
		}
		f := fpay.Final
		done := time.UnixMilli(int64(ft)).UTC()
		r.Finished, r.Outcome, r.ErrorClass, r.Before, r.After, r.Plan = &done, Outcome(outcome), f.ErrorClass, f.Before, f.After, f.Plan
	}
	return r, nil
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// Inventory bounds.
const (
	DefaultDevices  = 100
	MaxDeviceList   = 500
	DefaultFirmware = 100
	MaxFirmware     = 1000
)

// Devices lists the inventory, most recently seen first. offset pages
// through it (bounded by the inventory cap).
func (s *Store) Devices(n, offset int, identifiers bool) ([]Device, error) {
	if offset < 0 || offset > maxDevices {
		return nil, errors.New("invalid offset")
	}
	n = limit(n, DefaultDevices, MaxDeviceList)
	out := []Device{}
	err := s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT id,payload FROM audit_devices ORDER BY last DESC, id LIMIT ? OFFSET ?`, int64(n), int64(offset))
		if e != nil {
			return e
		}
		for _, row := range rows {
			var id, p string
			if e = row.Scan(&id, &p); e != nil {
				return e
			}
			var d Device
			if _, e = s.unseal(p, aad("device", id), &d); e != nil {
				return errors.New("audit device record failed authentication")
			}
			d.ID = id
			if !identifiers {
				d.Identity = ""
			}
			out = append(out, d)
		}
		return nil
	})
	return out, err
}

// Firmware lists firmware history, newest first, for one device ("" for
// all), with Seq < before when before > 0.
func (s *Store) Firmware(device string, before int64, n int, identifiers bool) ([]FirmwareEvent, error) {
	if device != "" && !devicePattern.MatchString(device) {
		return nil, errors.New("invalid device")
	}
	if before < 0 {
		return nil, errors.New("invalid cursor")
	}
	if before == 0 {
		before = math.MaxInt64
	}
	n = limit(n, DefaultFirmware, MaxFirmware)
	out := []FirmwareEvent{}
	err := s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT seq,device,t,payload FROM audit_firmware WHERE seq<? AND (?='' OR device=?) ORDER BY seq DESC LIMIT ?`, before, device, device, int64(n))
		if e != nil {
			return e
		}
		for _, row := range rows {
			var seq, t int
			var dev, p string
			if e = row.Scan(&seq, &dev, &t, &p); e != nil {
				return e
			}
			var ev FirmwareEvent
			if _, e = s.unseal(p, aad("firmware", int64(seq), dev, int64(t)), &ev); e != nil {
				return errors.New("audit firmware record failed authentication")
			}
			ev.Seq, ev.Device, ev.Time = int64(seq), dev, time.UnixMilli(int64(t)).UTC()
			if !identifiers {
				ev.Identity = ""
			}
			out = append(out, ev)
		}
		return nil
	})
	return out, err
}

// Export bounds.
const (
	MaxExportBytes    = 8 << 20
	MaxExportReceipts = 20000
)

// ExportFormat identifies the JSON export layout.
const ExportFormat = "meshbridge-audit-export-v1"

type exportDoc struct {
	Format      string       `json:"format"`
	Generated   time.Time    `json:"generated"`
	Identifiers bool         `json:"identifiers"`
	Chain       VerifyReport `json:"chain"`
	Receipts    []Receipt    `json:"receipts"`
}

var csvHeader = []string{"seq", "id", "time", "finished", "protocol", "operation", "target", "risk", "outcome", "errorClass", "changes",
	"acknowledged", "approved", "planStrategy", "planReboot", "planRebooted", "before", "after", "appVersion", "device"}

// Export builds a redacted JSON or CSV export of the receipts selected by r.
// Device identities, the addressed nodes and the radio session names are
// included only with IncludeIdentifiers; the opaque device ID and keyed
// state digests are always included. The JSON export carries the result of a
// chain verification made at export time.
func (s *Store) Export(r ExportRequest) (Export, error) {
	if r.Format != "json" && r.Format != "csv" {
		return Export{}, errors.New("format must be json or csv")
	}
	from, e := ParseTime(r.From)
	if e != nil {
		return Export{}, e
	}
	to, e := ParseTime(r.To)
	if e != nil {
		return Export{}, e
	}
	q := Query{Device: r.Device, Operation: r.Operation, Outcome: Outcome(r.Outcome), From: from, To: to, Limit: MaxLimit, Identifiers: true}
	if _, _, _, e = q.validate(); e != nil {
		return Export{}, e
	}
	var all []Receipt
	for {
		p, e := s.List(q)
		if e != nil {
			return Export{}, e
		}
		all = append(all, p.Receipts...)
		if len(all) > MaxExportReceipts {
			return Export{}, fmt.Errorf("export exceeds %d receipts; narrow the time window or filters", MaxExportReceipts)
		}
		if p.Next == 0 {
			break
		}
		q.Before = p.Next
	}
	for i := range all {
		if !r.IncludeIdentifiers {
			all[i].Identity, all[i].Subject, all[i].Radio = "", "", ""
		}
	}
	now := s.now().UTC()
	var content []byte
	if r.Format == "json" {
		rep, e := s.Verify()
		if e != nil {
			return Export{}, e
		}
		if all == nil {
			all = []Receipt{}
		}
		content, e = json.MarshalIndent(exportDoc{Format: ExportFormat, Generated: now, Identifiers: r.IncludeIdentifiers, Chain: rep, Receipts: all}, "", "  ")
		if e != nil {
			return Export{}, e
		}
	} else {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		header := csvHeader
		if r.IncludeIdentifiers {
			header = append(append([]string(nil), csvHeader...), "radio", "identity", "subject")
		}
		_ = w.Write(header)
		for _, x := range all {
			finished, strategy, reboot, rebooted := "", "", "", ""
			if x.Finished != nil {
				finished = x.Finished.Format(time.RFC3339Nano)
			}
			if x.Plan != nil {
				strategy, reboot, rebooted = x.Plan.Strategy, strconv.FormatBool(x.Plan.Reboot), strconv.FormatBool(x.Plan.Rebooted)
			}
			rec := []string{strconv.FormatInt(x.Seq, 10), x.ID, x.Time.Format(time.RFC3339Nano), finished, x.Protocol, x.Operation, x.Target, x.Risk,
				string(x.Outcome), x.ErrorClass, strings.Join(x.Changes, ";"), strings.Join(x.Acknowledged, ";"), strconv.FormatBool(x.Approved),
				strategy, reboot, rebooted, x.Before, x.After, x.AppVersion, x.Device}
			if r.IncludeIdentifiers {
				rec = append(rec, x.Radio, x.Identity, x.Subject)
			}
			for i := range rec {
				rec[i] = csvCell(rec[i])
			}
			_ = w.Write(rec)
		}
		w.Flush()
		if e = w.Error(); e != nil {
			return Export{}, e
		}
		content = buf.Bytes()
	}
	if len(content) > MaxExportBytes {
		return Export{}, errors.New("export exceeds 8 MiB; narrow the time window or filters")
	}
	return Export{Filename: "meshbridge-audit-" + now.Format("20060102-150405") + "." + r.Format, Mime: map[string]string{"json": "application/json", "csv": "text/csv"}[r.Format], Content: string(content)}, nil
}

// csvCell neutralises spreadsheet formula injection: a cell starting with a
// formula character is prefixed with an apostrophe.
func csvCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
