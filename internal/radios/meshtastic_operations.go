package radios

// Meshtastic maintenance operations and remote node administration at the
// hub (docs/MESHTASTIC-ADMIN.md for the session contract, docs/ADMIN-AUDIT.md
// for authorisation and receipts).
//
// Disruptive and destructive operations (reboot, shutdown, factory resets,
// node database reset, remote reboot) are registered privileged operations:
// they run through PlanOperation/ExecuteOperation with a single-use approval
// and, when destructive, a typed acknowledgement. Write-class operations
// (remove a node, favourite/ignored flags, fixed position) use the confirm +
// revision contract through MeshtasticNodeOperation. Every attempt records a
// receipt.

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
)

// MeshtasticDeviceState reads the state maintenance commands bind to
// (identity, firmware support, revision, operations, regions).
func (h *Hub) MeshtasticDeviceState(e *Entry) (session.MeshtasticDeviceState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return session.MeshtasticDeviceState{}, errors.New("radio removed")
	}
	return e.Manager.MeshtasticDeviceState()
}

// runMeshtasticOperation runs one maintenance operation with the hub's lock
// rules: the command is sent under the entry lock, which is released while
// waiting for a restart (the reconnect needs it), as for settings writes.
func (h *Hub) runMeshtasticOperation(e *Entry, op string, c session.MeshtasticCommand) (session.MeshtasticOperationResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return session.MeshtasticOperationResult{}, errors.New("radio removed")
	}
	start, err := e.Manager.MeshtasticOperation(op, c, e.auto)
	if err != nil {
		return session.MeshtasticOperationResult{}, err
	}
	var res session.MeshtasticOperationResult
	if start.Result != nil {
		res = *start.Result
	} else {
		if err = h.awaitReboot(e, start.Pending); err != nil {
			return session.MeshtasticOperationResult{}, err
		}
		if res, err = e.Manager.VerifyMeshtasticOperation(start.Pending); err != nil {
			return res, err
		}
	}
	if res.StopReconnect {
		// The radio is powering off: the session already disconnected; the
		// hub must not reconnect (a serial adapter stays present).
		e.desired, e.auto, e.lastError = false, false, ""
		clear(e.backupKey[:])
		if b := e.ble.Swap(nil); b != nil {
			b.Close()
		}
		h.release(e)
	}
	if res.NewDevice {
		// A factory reset ends the device's inventory record; the next
		// inventory pass records the radio as a new device. A failure is kept
		// by the store (LastError) and does not change the radio result.
		if s := h.Audit(); s != nil {
			_ = s.RetireDevice("meshtastic", fmt.Sprintf("%08x", res.Local), op)
		}
		e.inventory = ""
	}
	return res, nil
}

// MeshtasticNodeOperation runs a write-class maintenance operation (node
// database flags, node removal, fixed position) under the confirm + revision
// contract, with a receipt. Disruptive and destructive operations are
// refused here: plan them with PlanOperation.
func (h *Hub) MeshtasticNodeOperation(e *Entry, op string, c session.MeshtasticCommand) (session.MeshtasticOperationResult, error) {
	info, err := mt.OperationOf(op)
	if err != nil {
		return session.MeshtasticOperationResult{}, err
	}
	if info.Risk != mt.RiskWrite {
		return session.MeshtasticOperationResult{}, fmt.Errorf("%s is %s: plan it with admin/plan (operation meshtastic.%s) and execute it with its approval", op, info.Risk, op)
	}
	b := audit.Begin{Protocol: "meshtastic", Operation: "meshtastic." + op, Risk: "write"}
	switch {
	case c.Position != nil:
		b.Target, b.Changes = "fixed-position", []string{"position"}
	case op == mt.OpRemoveFixedPosition:
		b.Target = "fixed-position"
	case c.Node != 0:
		b.Subject = fmt.Sprintf("%08x", c.Node)
	}
	return audited(h, e, b, func() (session.MeshtasticOperationResult, error) { return h.runMeshtasticOperation(e, op, c) }, nil)
}

// Typed acknowledgements of the destructive Meshtastic operations.
const (
	AckFactoryResetConfig = "RESET CONFIGURATION"
	AckFactoryResetDevice = "ERASE DEVICE"
	AckNodeDBReset        = "RESET NODE DATABASE"
)

// meshtasticImpact is the plain-language statement shown before execution.
func meshtasticImpact(op string, keepFavorites bool) string {
	switch op {
	case mt.OpReboot:
		return "The radio restarts in about 7 seconds. The link drops; MeshBridge reconnects automatically and confirms the restart. Messages sent or received during the restart are lost."
	case mt.OpShutdown:
		return "The radio powers off about 7 seconds after it acknowledges and stays off until it is power-cycled or its button is pressed. MeshBridge closes the session and will not reconnect automatically; nobody can reach the radio over the mesh while it is off."
	case mt.OpFactoryResetConfig:
		return "Erases the radio's settings, channels (and their keys), owner name and node database and restores factory defaults; its private key and Bluetooth pairings are kept. The region becomes UNSET, so the radio stops transmitting until a region is set. The radio restarts and MeshBridge treats it as a new device; nothing is written back automatically. Back up its settings first if you may need them."
	case mt.OpFactoryResetDevice:
		return "Erases everything a configuration reset erases and also the radio's private key and, on ESP32 boards, its Bluetooth pairings and restart counter. Other nodes must learn its new key before they can exchange direct messages with it. The region becomes UNSET, so the radio stops transmitting until a region is set. The radio restarts and MeshBridge treats it as a new device; nothing is written back automatically. Back up its settings first if you may need them."
	case mt.OpNodeDBReset:
		s := "Erases the radio's node database except this node"
		if keepFavorites {
			s += " and favourite nodes"
		}
		return s + ". The radio restarts and must hear other nodes again before they reappear; direct messages to forgotten nodes cannot be encrypted until their keys are learned again."
	}
	return ""
}

// decodeStrict decodes operation parameters, refusing unknown fields.
func decodeStrict(p json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(p))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("invalid operation parameters: %w", err)
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("invalid operation parameters: trailing data")
	}
	return nil
}

// meshtasticOpParams are the parameters of a local maintenance operation:
// the node number and device revision from MeshtasticDeviceState.
type meshtasticOpParams struct {
	Local         uint32 `json:"local"`
	Revision      string `json:"revision"`
	KeepFavorites bool   `json:"keepFavorites,omitempty"`
}

// meshtasticAvailable reports whether a local maintenance operation can run.
func meshtasticAvailable(ctx OperationContext, info mt.OperationInfo) (session.MeshtasticDeviceState, bool, string) {
	st, err := ctx.Hub.MeshtasticDeviceState(ctx.Entry)
	if err != nil {
		return st, false, err.Error()
	}
	if !st.Support.InRange {
		return st, false, st.Support.Reason
	}
	if info.Reboots {
		ctx.Entry.mu.Lock()
		auto := ctx.Entry.auto
		ctx.Entry.mu.Unlock()
		if !auto {
			return st, false, "the radio restarts; connect with automatic reconnect so the restart can be verified"
		}
	}
	return st, true, ""
}

func localOperation(info mt.OperationInfo, ack string) AdminOperation {
	decode := func(p json.RawMessage) (meshtasticOpParams, error) {
		var v meshtasticOpParams
		if err := decodeStrict(p, &v); err != nil {
			return v, err
		}
		if v.KeepFavorites && info.ID != mt.OpNodeDBReset {
			return v, errors.New("keepFavorites applies only to nodedb-reset")
		}
		return v, nil
	}
	op := AdminOperation{ID: "meshtastic." + info.ID, Protocol: "meshtastic", Area: "maintenance", Risk: approval.Risk(info.Risk), Acknowledgement: ack,
		Available: func(ctx OperationContext) (bool, string) {
			_, ok, why := meshtasticAvailable(ctx, info)
			return ok, why
		},
		Plan: func(ctx OperationContext, p json.RawMessage) (string, error) {
			v, err := decode(p)
			if err != nil {
				return "", err
			}
			st, ok, why := meshtasticAvailable(ctx, info)
			if !ok {
				return "", errors.New(why)
			}
			if v.Local != st.Local || subtle.ConstantTimeCompare([]byte(v.Revision), []byte(st.Revision)) != 1 {
				return "", errors.New("radio state changed or radio reconnected; refresh the device state before planning")
			}
			return meshtasticImpact(info.ID, v.KeepFavorites), nil
		},
		Execute: func(ctx OperationContext, p json.RawMessage) (any, error) {
			v, err := decode(p)
			if err != nil {
				return nil, err
			}
			return ctx.Hub.runMeshtasticOperation(ctx.Entry, info.ID, session.MeshtasticCommand{Local: v.Local, Revision: v.Revision, Confirm: true,
				Acknowledge: info.Risk, KeepFavorites: v.KeepFavorites})
		},
	}
	if info.ID == mt.OpNodeDBReset {
		op.Target = func(p json.RawMessage) string {
			if v, err := decode(p); err == nil && v.KeepFavorites {
				return "keep-favorites"
			}
			return "all"
		}
	}
	return op
}

// remoteRebootParams are the parameters of meshtastic.remote-reboot.
type remoteRebootParams struct {
	Local  uint32          `json:"local"`
	Target mt.RemoteTarget `json:"target"`
}

func remoteRebootOperation() AdminOperation {
	decode := func(p json.RawMessage) (remoteRebootParams, error) {
		var v remoteRebootParams
		err := decodeStrict(p, &v)
		return v, err
	}
	available := func(ctx OperationContext) (bool, string) {
		st, err := ctx.Hub.MeshtasticDeviceState(ctx.Entry)
		if err != nil {
			return false, err.Error()
		}
		if !st.Support.InRange {
			return false, st.Support.Reason
		}
		return true, ""
	}
	return AdminOperation{ID: "meshtastic.remote-reboot", Protocol: "meshtastic", Area: "remote-admin", Risk: approval.Disruptive,
		Available: available,
		Plan: func(ctx OperationContext, p json.RawMessage) (string, error) {
			v, err := decode(p)
			if err != nil {
				return "", err
			}
			if ok, why := available(ctx); !ok {
				return "", errors.New(why)
			}
			if v.Local != ctx.Session.Local {
				return "", errors.New("radio identity changed; refresh before planning")
			}
			if err = v.Target.Validate(v.Local); err != nil {
				return "", err
			}
			return fmt.Sprintf("Node %08x restarts about 7 seconds after it acknowledges and cannot be reached while it restarts. MeshBridge then checks that it answers again; a remote restart itself cannot be proven.", v.Target.Node), nil
		},
		Execute: func(ctx OperationContext, p json.RawMessage) (any, error) {
			v, err := decode(p)
			if err != nil {
				return nil, err
			}
			return coreRemote(ctx.Entry, func(m *session.Manager) (session.MeshtasticRemoteResult, error) {
				return m.RebootMeshtasticRemote(session.MeshtasticRemoteCommand{Local: v.Local, Target: v.Target, Confirm: true, Acknowledge: mt.RiskDisruptive})
			})
		},
		Subject: func(p json.RawMessage) string {
			if v, err := decode(p); err == nil && v.Target.Node != 0 {
				return fmt.Sprintf("%08x", v.Target.Node)
			}
			return ""
		},
	}
}

// registerMeshtasticOperations registers the disruptive and destructive
// Meshtastic operations of mt.Operations() and the remote reboot.
func (h *Hub) registerMeshtasticOperations() error {
	acks := map[string]string{mt.OpFactoryResetConfig: AckFactoryResetConfig, mt.OpFactoryResetDevice: AckFactoryResetDevice, mt.OpNodeDBReset: AckNodeDBReset}
	for _, info := range mt.Operations() {
		if info.Risk != mt.RiskDisruptive && info.Risk != mt.RiskDestructive {
			continue
		}
		if err := h.RegisterOperation(localOperation(info, acks[info.ID])); err != nil {
			return err
		}
	}
	return h.RegisterOperation(remoteRebootOperation())
}

// Remote node administration. These calls hold the session's admin slot
// for up to several remote round trips, so the entry lock is not held (see
// coreRemote); the session rechecks the radio identity itself.

// MeshtasticRemoteState reads a remote node's firmware and write gate.
func (h *Hub) MeshtasticRemoteState(e *Entry, t mt.RemoteTarget) (session.MeshtasticRemoteState, error) {
	return coreRemote(e, func(m *session.Manager) (session.MeshtasticRemoteState, error) { return m.MeshtasticRemoteState(t) })
}

// MeshtasticRemoteSection reads one section of a remote node (secrets redacted).
func (h *Hub) MeshtasticRemoteSection(e *Entry, t mt.RemoteTarget, section string) (session.MeshtasticSection, error) {
	return coreRemote(e, func(m *session.Manager) (session.MeshtasticSection, error) {
		return m.MeshtasticRemoteSection(t, section)
	})
}

// PlanMeshtasticRemote plans a remote edit (reads only).
func (h *Hub) PlanMeshtasticRemote(e *Entry, edit session.MeshtasticRemoteEdit) (session.MeshtasticRemotePlan, error) {
	return coreRemote(e, func(m *session.Manager) (session.MeshtasticRemotePlan, error) { return m.PlanMeshtasticRemote(edit) })
}

// WriteMeshtasticRemote writes one section of a remote node, with a receipt.
func (h *Hub) WriteMeshtasticRemote(e *Entry, edit session.MeshtasticRemoteEdit) (session.MeshtasticRemoteResult, error) {
	b := audit.Begin{Protocol: "meshtastic", Operation: "meshtastic.remote.set", Target: edit.Section, Subject: fmt.Sprintf("%08x", edit.Target.Node), Risk: "write",
		Changes: changedKeys(edit.Changes), Acknowledged: acks("confirmReboot", edit.ConfirmReboot, "confirmStrandRisk", edit.ConfirmStrandRisk, "allowSecrets", edit.AllowSecrets)}
	return audited(h, e, b, func() (session.MeshtasticRemoteResult, error) {
		return coreRemote(e, func(m *session.Manager) (session.MeshtasticRemoteResult, error) { return m.WriteMeshtasticRemote(edit) })
	}, func(r session.MeshtasticRemoteResult) audit.Final {
		f := audit.Final{}
		if r.Before != nil {
			f.Before = r.Before.SectionView
		}
		if r.After != nil {
			f.After = r.After.SectionView
		}
		if r.Plan != nil {
			f.Plan = &audit.Plan{Strategy: r.Plan.Strategy, Reboot: r.Plan.Reboot, Rebooted: r.Rebooted, Reason: r.Plan.Reason}
		}
		return f
	})
}
