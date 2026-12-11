package audit

import (
	"errors"
	"strconv"

	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/vault"
)

// deviceRecord is the encrypted inventory row.
type deviceRecord = Device

func (r DeviceReport) validate() error {
	if !validProtocol(r.Protocol, false) {
		return errors.New("audit: protocol must be meshtastic or meshcore")
	}
	if r.Identity == "" || !printable(r.Identity, 128) {
		return errors.New("audit: device identity required")
	}
	if !printable(r.Radio, 40) || !printable(r.Model, 64) || !printable(r.Firmware, 64) || !printable(r.Transport, 32) {
		return errors.New("audit: invalid device report")
	}
	return nil
}

func (s *Store) readDevice(tx *storage.Tx, id string) (*deviceRecord, error) {
	rows, e := tx.Query(`SELECT payload FROM audit_devices WHERE id=?`, id)
	if e != nil || len(rows) == 0 {
		return nil, e
	}
	var p string
	if e = rows[0].Scan(&p); e != nil {
		return nil, e
	}
	var d deviceRecord
	if _, e = s.unseal(p, aad("device", id), &d); e != nil {
		return nil, errors.New("audit device record failed authentication")
	}
	return &d, nil
}

func (s *Store) writeDevice(tx *storage.Tx, id string, d *deviceRecord) error {
	d.ID = ""
	enc, plain, e := s.seal(d, aad("device", id))
	clear(plain)
	if e != nil {
		return e
	}
	return tx.Exec(`INSERT OR REPLACE INTO audit_devices VALUES(?,?,?,?)`, id, d.Protocol, ms(d.LastSeen), enc)
}

func (s *Store) appendFirmware(tx *storage.Tx, ev FirmwareEvent) error {
	seq := int64(1)
	if v, ok, e := queryInt(tx, `SELECT seq FROM audit_firmware ORDER BY seq DESC LIMIT 1`); e != nil {
		return e
	} else if ok {
		seq = v + 1
	}
	t := ms(ev.Time)
	dev := ev.Device
	ev.Seq, ev.Device, ev.Time = 0, "", ev.Time.UTC()
	enc, plain, e := s.seal(ev, aad("firmware", seq, dev, t))
	clear(plain)
	if e != nil {
		return e
	}
	return tx.Exec(`INSERT INTO audit_firmware VALUES(?,?,?,?)`, seq, dev, t, enc)
}

// RecordDevice updates the inventory record of a connected device (first and
// last seen, model, firmware, transport, radio session) and appends a
// firmware history event when the reported firmware version differs from the
// recorded one (or the device is new).
func (s *Store) RecordDevice(r DeviceReport) error {
	if e := r.validate(); e != nil {
		return e
	}
	id := s.DeviceID(r.Protocol, r.Identity)
	now := s.now().UTC()
	err := s.db.Transaction(func(tx *storage.Tx) error {
		d, e := s.readDevice(tx, id)
		if e != nil {
			return e
		}
		var ev *FirmwareEvent
		if d == nil {
			d = &deviceRecord{Protocol: r.Protocol, Identity: r.Identity, FirstSeen: now}
			if r.Firmware != "" {
				ev = &FirmwareEvent{To: r.Firmware, Source: SourceFirstSeen}
			}
		} else if r.Firmware != "" && r.Firmware != d.Firmware {
			ev = &FirmwareEvent{From: d.Firmware, To: r.Firmware, Source: SourceObserved}
		}
		if r.Firmware != "" {
			d.Firmware = r.Firmware
		}
		if r.Model != "" {
			d.Model = r.Model
		}
		d.Transport, d.Radio, d.LastSeen = r.Transport, r.Radio, now
		if ev != nil {
			ev.Device, ev.Protocol, ev.Identity, ev.Time = id, r.Protocol, r.Identity, now
			if e = s.appendFirmware(tx, *ev); e != nil {
				return e
			}
		}
		if e = s.writeDevice(tx, id, d); e != nil {
			return e
		}
		if e = tx.Exec(`DELETE FROM audit_devices WHERE id IN (SELECT id FROM audit_devices ORDER BY last DESC LIMIT -1 OFFSET ?)`, int64(maxDevices)); e != nil {
			return e
		}
		return capFirmware(tx)
	})
	if err != nil {
		s.setError(err)
	}
	return err
}

// RecordFirmwareFlash appends the end of a firmware flash job to the
// device's firmware history (the firmware manager calls it once per job,
// whatever the outcome). A verified flash also updates the inventory's
// firmware version, so the next connection does not report it as a change
// observed outside MeshBridge.
func (s *Store) RecordFirmwareFlash(f FlashReport) error {
	if !validProtocol(f.Protocol, false) || f.Identity == "" || !printable(f.Identity, 128) {
		return errors.New("audit: protocol and device identity required")
	}
	if !f.Outcome.Valid() || f.Outcome == Pending {
		return errors.New("audit: a final flash outcome is required")
	}
	if f.To == "" || !printable(f.To, 64) || !printable(f.From, 64) || !printable(f.Model, 64) || !printable(f.Artifact, 256) || !printable(f.Detail, 256) {
		return errors.New("audit: invalid flash report")
	}
	id := s.DeviceID(f.Protocol, f.Identity)
	now := s.now().UTC()
	return s.db.Transaction(func(tx *storage.Tx) error {
		d, e := s.readDevice(tx, id)
		if e != nil {
			return e
		}
		if d == nil {
			d = &deviceRecord{Protocol: f.Protocol, Identity: f.Identity, Model: f.Model, Firmware: f.From, FirstSeen: now}
		}
		if f.Outcome == Verified {
			d.Firmware = f.To
		}
		d.LastSeen = now
		if e = s.appendFirmware(tx, FirmwareEvent{Device: id, Protocol: f.Protocol, Identity: f.Identity, Time: now, From: f.From, To: f.To,
			Source: SourceFlash, Outcome: f.Outcome, Artifact: f.Artifact, Detail: f.Detail}); e != nil {
			return e
		}
		if e = s.writeDevice(tx, id, d); e != nil {
			return e
		}
		return capFirmware(tx)
	})
}

// RetireDevice ends the inventory record of a device that was factory reset
// (reason names the operation): the record and its firmware history move to
// a new opaque ID with Retired set, and a "reset" event is appended, so the
// next RecordDevice for the same protocol and identity starts a new record.
// Receipts keep the device ID of protocol and identity. A device without a
// record is not an error.
func (s *Store) RetireDevice(protocol, identity, reason string) error {
	if !validProtocol(protocol, false) || identity == "" || !printable(identity, 128) || !printable(reason, 64) {
		return errors.New("audit: protocol, identity and reason required")
	}
	id := s.DeviceID(protocol, identity)
	now := s.now().UTC()
	retired := vault.Index(s.indexKey, "retired-device", protocol+"\x00"+identity+"\x00"+strconv.FormatInt(now.UnixNano(), 10))
	err := s.db.Transaction(func(tx *storage.Tx) error {
		d, e := s.readDevice(tx, id)
		if e != nil || d == nil {
			return e
		}
		rows, e := tx.Query(`SELECT seq,t,payload FROM audit_firmware WHERE device=?`, id)
		if e != nil {
			return e
		}
		for _, row := range rows {
			var seq, t int
			var p string
			if e = row.Scan(&seq, &t, &p); e != nil {
				return e
			}
			var ev FirmwareEvent
			if _, e = s.unseal(p, aad("firmware", int64(seq), id, int64(t)), &ev); e != nil {
				return errors.New("audit firmware record failed authentication")
			}
			enc, plain, e := s.seal(ev, aad("firmware", int64(seq), retired, int64(t)))
			clear(plain)
			if e != nil {
				return e
			}
			if e = tx.Exec(`UPDATE audit_firmware SET device=?,payload=? WHERE seq=?`, retired, enc, int64(seq)); e != nil {
				return e
			}
		}
		if e = s.appendFirmware(tx, FirmwareEvent{Device: retired, Protocol: protocol, Identity: identity, Time: now, From: d.Firmware, To: d.Firmware,
			Source: SourceReset, Detail: reason}); e != nil {
			return e
		}
		d.Retired, d.RetiredBy = &now, reason
		if e = s.writeDevice(tx, retired, d); e != nil {
			return e
		}
		return tx.Exec(`DELETE FROM audit_devices WHERE id=?`, id)
	})
	if err != nil {
		s.setError(err)
	}
	return err
}
