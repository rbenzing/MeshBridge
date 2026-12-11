package radios

// MeshCore maintenance and identity operations at the hub
// (docs/MESHCORE-ADMIN.md, docs/ADMIN-AUDIT.md).
//
// Registered privileged operations: meshcore.reboot (disruptive),
// meshcore.factory-reset and meshcore.identity-import (destructive, typed
// acknowledgement) and meshcore.remote-reboot (disruptive; the approval
// stands for the strand-risk acknowledgement). Write-class operations with
// the confirm contract: the BLE pairing PIN and a remote node's statistics
// reset. The identity key export (risk "secret") returns the key only sealed
// with the operator's passphrase.
//
// A local reboot, factory reset or identity import ends the session; the
// hub keeps the operation's reconnect expectation and, when the radio is
// next synchronised, runs CoreCheckReconnect once and records its result as
// a meshcore.reconnect-check receipt. A fresh identity after a factory reset
// retires the old inventory record.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/vault"
)

// Typed acknowledgements of the destructive MeshCore operations.
const (
	AckCoreFactoryReset   = "FACTORY RESET"
	AckCoreIdentityImport = "REPLACE IDENTITY"
)

// CoreReconnectStatus is the pending or last reconnect check of a radio.
type CoreReconnectStatus struct {
	Pending *mc.ReconnectExpectation `json:"pending,omitempty"`
	Last    *mc.ReconnectCheck       `json:"last,omitempty"`
	Error   string                   `json:"error,omitempty"`
	At      *time.Time               `json:"at,omitempty"`
}

// CoreReconnectStatus reports the reconnect expectation left by a reboot,
// factory reset or identity import, and the last check.
func (h *Hub) CoreReconnectStatus(e *Entry) CoreReconnectStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.coreCheck
}

// expectReconnect stores the expectation of an operation that ended the session.
func (e *Entry) expectReconnect(x mc.ReconnectExpectation) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.coreCheck = CoreReconnectStatus{Pending: &x}
}

// checkCoreReconnect runs the pending reconnect check of a ready MeshCore
// session (called by the hub loop without the entry lock).
func (h *Hub) checkCoreReconnect(e *Entry) {
	e.mu.Lock()
	x := e.coreCheck.Pending
	e.coreCheck.Pending = nil
	e.mu.Unlock()
	if x == nil {
		return
	}
	b := audit.Begin{Protocol: "meshcore", Operation: "meshcore.reconnect-check", Target: x.Operation, Risk: "write"}
	check, err := audited(h, e, b, func() (mc.ReconnectCheck, error) { return e.Manager.CoreCheckReconnect(*x) }, nil)
	now := time.Now().UTC()
	status := CoreReconnectStatus{Last: &check, At: &now}
	if err != nil {
		status.Error = err.Error()
	}
	if err == nil && check.Fresh {
		if s := h.Audit(); s != nil {
			_ = s.RetireDevice("meshcore", check.PreviousIdentity, x.Operation)
		}
	}
	e.mu.Lock()
	e.coreCheck = status
	e.inventory = ""
	e.mu.Unlock()
}

// endedFinal describes a command that ended the session: its effect is
// checked at the next connection, so the receipt says unverified.
func endedFinal(v any) audit.Final {
	return audit.Final{Outcome: audit.Unverified, ErrorClass: "pending-reconnect"}
}

type coreIdentityParams struct {
	Identity string `json:"identity"`
}

type coreImportParams struct {
	Identity   string `json:"identity"`
	Bundle     string `json:"bundle"`     // base64 of the sealed key (meshcore/identity/export)
	Passphrase string `json:"passphrase"` // never stored; bound to the approval by digest only
}

type coreRemoteParams struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
}

func coreAvailable(gate func(mc.Capabilities) bool, what string) func(OperationContext) (bool, string) {
	return func(ctx OperationContext) (bool, string) {
		caps, err := ctx.Hub.CoreCapabilities(ctx.Entry)
		if err != nil {
			return false, err.Error()
		}
		if !gate(caps) {
			return false, what + " is not validated for this companion protocol version"
		}
		return true, ""
	}
}

func checkIdentity(ctx OperationContext, identity string) error {
	if ctx.Session.MeshCore == nil || identity != ctx.Session.MeshCore.Self.Key {
		return errors.New("radio identity changed; refresh before planning")
	}
	return nil
}

func openBundle(p coreImportParams) (mc.IdentityKey, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(p.Bundle)
	if err != nil || len(b) > vault.MaxSettingsPayload+64 {
		return mc.IdentityKey{}, errors.New("invalid identity key bundle")
	}
	defer clear(b)
	pass := []byte(p.Passphrase)
	defer clear(pass)
	return mc.OpenIdentityKey(b, pass)
}

func coreOperations() []AdminOperation {
	short := func(k string) string {
		if len(k) > 12 {
			return k[:12] + "…"
		}
		return k
	}
	reboot := AdminOperation{ID: "meshcore.reboot", Protocol: "meshcore", Area: "maintenance", Risk: approval.Disruptive,
		Available: coreAvailable(func(c mc.Capabilities) bool { return c.Reboot }, "reboot"),
		Plan: func(ctx OperationContext, p json.RawMessage) (string, error) {
			var v coreIdentityParams
			if err := decodeStrict(p, &v); err != nil {
				return "", err
			}
			if err := checkIdentity(ctx, v.Identity); err != nil {
				return "", err
			}
			return "The companion radio restarts immediately and the session ends (no reply is possible). Reconnect it; MeshBridge then checks that the same identity answers. Messages in transit are lost.", nil
		},
		Execute: func(ctx OperationContext, p json.RawMessage) (any, error) {
			var v coreIdentityParams
			if err := decodeStrict(p, &v); err != nil {
				return nil, err
			}
			res, err := coreLocked(ctx.Entry, func(m *session.Manager) (mc.MaintenanceResult, error) {
				return m.CoreReboot(mc.RebootRequest{Identity: v.Identity, Confirm: true})
			})
			if err == nil && res.SessionEnded {
				ctx.Entry.expectReconnect(res.Reconnect)
			}
			return res, err
		},
		Describe: endedFinal,
	}
	reset := AdminOperation{ID: "meshcore.factory-reset", Protocol: "meshcore", Area: "maintenance", Risk: approval.Destructive, Acknowledgement: AckCoreFactoryReset,
		Available: coreAvailable(func(c mc.Capabilities) bool { return c.FactoryReset }, "factory reset"),
		Plan: func(ctx OperationContext, p json.RawMessage) (string, error) {
			var v coreIdentityParams
			if err := decodeStrict(p, &v); err != nil {
				return "", err
			}
			if err := checkIdentity(ctx, v.Identity); err != nil {
				return "", err
			}
			return "Formats the companion's storage: contacts, channels and their keys, settings and its identity (private key) are erased, and the radio restarts with a new random identity. Other nodes will not recognise it; export the identity key first if it must survive. The session ends; after reconnecting, MeshBridge checks that a new identity answers and records the radio as a new device.", nil
		},
		Execute: func(ctx OperationContext, p json.RawMessage) (any, error) {
			var v coreIdentityParams
			if err := decodeStrict(p, &v); err != nil {
				return nil, err
			}
			res, err := coreLocked(ctx.Entry, func(m *session.Manager) (mc.MaintenanceResult, error) {
				return m.CoreFactoryReset(mc.FactoryResetRequest{Identity: v.Identity, Confirm: true, AcceptDataLoss: true})
			})
			if err == nil && res.SessionEnded {
				ctx.Entry.expectReconnect(res.Reconnect)
			}
			return res, err
		},
		Describe: endedFinal,
	}
	imp := AdminOperation{ID: "meshcore.identity-import", Protocol: "meshcore", Area: "maintenance", Risk: approval.Destructive, Acknowledgement: AckCoreIdentityImport,
		Available: coreAvailable(func(c mc.Capabilities) bool { return c.IdentityImport }, "identity import"),
		Plan: func(ctx OperationContext, p json.RawMessage) (string, error) {
			var v coreImportParams
			if err := decodeStrict(p, &v); err != nil {
				return "", err
			}
			if err := checkIdentity(ctx, v.Identity); err != nil {
				return "", err
			}
			k, err := openBundle(v)
			if err != nil {
				return "", err
			}
			defer k.Destroy()
			return fmt.Sprintf("Replaces the companion's identity %s with %s from the sealed key. The current private key is overwritten (export it first if it must survive); other nodes see the imported identity. The session ends; after reconnecting, MeshBridge checks that the imported identity answers.",
				short(v.Identity), short(k.PublicKey())), nil
		},
		Execute: func(ctx OperationContext, p json.RawMessage) (any, error) {
			var v coreImportParams
			if err := decodeStrict(p, &v); err != nil {
				return nil, err
			}
			k, err := openBundle(v)
			if err != nil {
				return nil, err
			}
			defer k.Destroy()
			res, err := coreLocked(ctx.Entry, func(m *session.Manager) (mc.IdentityImportResult, error) {
				return m.CoreImportIdentityKey(mc.IdentityImportRequest{Identity: v.Identity, Key: k, Confirm: true, AcceptIdentityReplace: true})
			})
			if err == nil && res.SessionEnded {
				ctx.Entry.expectReconnect(res.Reconnect)
			}
			return res, err
		},
		Describe: endedFinal,
	}
	remote := AdminOperation{ID: "meshcore.remote-reboot", Protocol: "meshcore", Area: "remote-admin", Risk: approval.Disruptive,
		Available: coreAvailable(func(c mc.Capabilities) bool { return c.RemoteCLI }, "remote administration"),
		Plan: func(ctx OperationContext, p json.RawMessage) (string, error) {
			var v coreRemoteParams
			if err := decodeStrict(p, &v); err != nil {
				return "", err
			}
			if err := checkIdentity(ctx, v.Identity); err != nil {
				return "", err
			}
			rc, err := ctx.Hub.CoreRemoteCapabilities(ctx.Entry, v.Key)
			if err != nil {
				return "", err
			}
			if !rc.Reboot {
				return "", fmt.Errorf("remote reboot unavailable: %s", rc.Reason)
			}
			return fmt.Sprintf("Remote node %s restarts and cannot be reached while it restarts. A pending radio change takes effect at this restart, so the node may come back on parameters this radio does not use (strand risk). MeshBridge cannot confirm the restart; it only reports that the command was sent.", short(v.Key)), nil
		},
		Execute: func(ctx OperationContext, p json.RawMessage) (any, error) {
			var v coreRemoteParams
			if err := decodeStrict(p, &v); err != nil {
				return nil, err
			}
			return coreRemote(ctx.Entry, func(m *session.Manager) (mc.RemoteRebootResult, error) {
				return m.CoreRemoteReboot(mc.RemoteRebootRequest{Identity: v.Identity, Key: v.Key, Confirm: true, AcceptStrandRisk: true})
			})
		},
		Subject: func(p json.RawMessage) string {
			var v coreRemoteParams
			if decodeStrict(p, &v) == nil {
				return v.Key
			}
			return ""
		},
		Describe: func(any) audit.Final { return audit.Final{Outcome: audit.Unverified, ErrorClass: "not-confirmable"} },
	}
	return []AdminOperation{reboot, reset, imp, remote}
}

// CoreSetDevicePIN stores the BLE pairing PIN (risk write). The receipt names
// the change only; the PIN never appears in receipts, results or errors.
func (h *Hub) CoreSetDevicePIN(e *Entry, r mc.DevicePINRequest) (mc.DevicePINResult, error) {
	target := "pin"
	if r.ResetToDefault {
		target = "default"
	}
	return coreWrite(h, e, audit.Begin{Operation: "meshcore.device-pin", Target: target, Changes: []string{"pin"}},
		func(m *session.Manager) (mc.DevicePINResult, error) { return m.CoreSetDevicePIN(r) }, nil)
}

// CoreRemoteClearStats resets a remote node's statistics (risk write).
func (h *Hub) CoreRemoteClearStats(e *Entry, r mc.RemoteClearStatsRequest) (mc.RemoteClearStatsResult, error) {
	return coreRemoteWrite(h, e, audit.Begin{Operation: "meshcore.remote.clear-stats", Subject: r.Key},
		func(m *session.Manager) (mc.RemoteClearStatsResult, error) { return m.CoreRemoteClearStats(r) },
		func(v mc.RemoteClearStatsResult) audit.Final {
			if !v.Confirmed {
				return audit.Final{Outcome: audit.Unverified, ErrorClass: "not-confirmable"}
			}
			return audit.Final{}
		})
}

// IdentityExportRequest asks for the companion's identity key sealed with
// a passphrase (at least 16 bytes).
type IdentityExportRequest struct {
	Identity   string `json:"identity"`
	Confirm    bool   `json:"confirm"`
	Passphrase string `json:"passphrase"`
}

// SealedIdentity is the sealed key (base64) for the operator to save.
type SealedIdentity struct {
	Bundle   string `json:"bundle"`
	Identity string `json:"identity"`
}

// CoreExportIdentityKey exports the identity key sealed with the passphrase
// (risk "secret"; the plaintext key never leaves the process).
func (h *Hub) CoreExportIdentityKey(e *Entry, r IdentityExportRequest) (SealedIdentity, error) {
	if len(r.Passphrase) < 16 || len(r.Passphrase) > 1024 {
		return SealedIdentity{}, errors.New("identity key passphrase must contain 16–1024 bytes")
	}
	b := audit.Begin{Protocol: "meshcore", Operation: "meshcore.identity-export", Risk: "secret"}
	return coreLocked(e, func(m *session.Manager) (SealedIdentity, error) {
		return audited(h, e, b, func() (SealedIdentity, error) {
			k, err := m.CoreExportIdentityKey(mc.IdentityExportRequest{Identity: r.Identity, Confirm: r.Confirm})
			if err != nil {
				return SealedIdentity{}, err
			}
			defer k.Destroy()
			pass := []byte(r.Passphrase)
			defer clear(pass)
			sealed, err := k.Seal(pass)
			if err != nil {
				return SealedIdentity{}, err
			}
			defer clear(sealed)
			return SealedIdentity{Bundle: base64.StdEncoding.EncodeToString(sealed), Identity: k.PublicKey()}, nil
		}, nil)
	})
}
