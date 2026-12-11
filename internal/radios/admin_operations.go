package radios

// Registry and execution of privileged (disruptive and destructive)
// operations implemented outside the hub's built-in write paths, such as a
// device reboot, a factory reset or a firmware flash (docs/ADMIN-AUDIT.md).
//
// A package that implements such an operation registers it once with
// Hub.RegisterOperation. The operation then appears in the capability API
// and runs in two steps:
//   - PlanOperation checks the session, asks the operation for its impact
//     statement and issues a single-use approval bound to the radio, the
//     session identity and generation, the operation, the exact parameters
//     and the risk class;
//   - ExecuteOperation writes a pending receipt, consumes the approval (and
//     the typed acknowledgement of a destructive operation), runs the
//     operation and finalises the receipt.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	"github.com/rbenzing/meshbridge/internal/session"
)

// AdminOperation describes one privileged operation.
type AdminOperation struct {
	// ID is a lower-case dotted operation ID, for example "meshtastic.reboot".
	ID string
	// Protocol is the firmware the operation applies to: meshtastic or meshcore.
	Protocol string
	// Area groups the operation in the capability API, for example
	// "maintenance" or "firmware".
	Area string
	// Risk is approval.Disruptive or approval.Destructive.
	Risk approval.Risk
	// Acknowledgement is the exact text the operator must type to execute a
	// destructive operation (required for Destructive, empty otherwise).
	Acknowledgement string
	// Available reports whether the operation can run on the radio now and,
	// if not, why. It must not send anything to the radio.
	Available func(OperationContext) (bool, string)
	// Plan validates the parameters against fresh state without changing
	// anything and returns the plain-language impact statement shown to the
	// operator.
	Plan func(OperationContext, json.RawMessage) (string, error)
	// Execute performs the operation. It runs only after the pending receipt
	// was written and the approval consumed. Errors after which the radio's
	// state is unknown must wrap session.ErrUnverified; errors returned before
	// anything was sent should say so plainly (see classify).
	Execute func(OperationContext, json.RawMessage) (any, error)
	// Target optionally names the receipt target (a partition, a slot) from
	// the parameters. It must not return identifiers or secret values.
	Target func(json.RawMessage) string
	// Subject optionally names another node the operation addresses (a
	// remote node); receipts keep it encrypted and return it only on request.
	Subject func(json.RawMessage) string
	// Describe optionally describes a successful result for the receipt;
	// a non-empty Outcome there replaces "verified" (for example "unverified"
	// for a command whose effect cannot be read back).
	Describe func(any) audit.Final
}

// OperationContext is what an operation's functions receive. None of them is
// called with the entry lock held: an operation that restarts the radio or
// replaces its firmware must let the hub reconnect, and may use the hub's
// own methods (Disconnect, Connect) for the entry.
type OperationContext struct {
	Hub     *Hub
	Entry   *Entry
	Session session.Snapshot
}

var areaPattern = regexp.MustCompile(`^[a-z][a-z-]{0,31}$`)

// builtinOperations are the operation IDs of the hub's own write paths;
// registered operations may not reuse them.
var builtinOperations = map[string]bool{
	"meshtastic.section.set": true, "meshtastic.display.set": true, "meshtastic.config.set": true, "meshtastic.restore": true,
	"settings.restore": true, "meshcore.channel.set": true, "meshcore.device.set": true, "meshcore.contacts.set": true,
	"meshcore.tuning.set": true, "meshcore.autoadd.set": true, "meshcore.customvar.set": true, "meshcore.radio-options.set": true,
	"meshcore.advert": true, "meshcore.contact.operation": true, "meshcore.remote.set": true, "meshcore.remote.password": true,
	"meshtastic.remote.set": true, "meshtastic.remove-node": true, "meshtastic.set-favorite-node": true, "meshtastic.remove-favorite-node": true,
	"meshtastic.set-ignored-node": true, "meshtastic.remove-ignored-node": true, "meshtastic.set-fixed-position": true, "meshtastic.remove-fixed-position": true,
	"meshcore.device-pin": true, "meshcore.remote.clear-stats": true, "meshcore.identity-export": true, "meshcore.reconnect-check": true,
}

// RegisterOperation adds op to the registry. It refuses incomplete or
// duplicate definitions.
func (h *Hub) RegisterOperation(op AdminOperation) error {
	switch {
	case !audit.ValidOperation(op.ID) || builtinOperations[op.ID]:
		return fmt.Errorf("invalid or reserved operation ID %q", op.ID)
	case op.Protocol != "meshtastic" && op.Protocol != "meshcore":
		return errors.New("operation protocol must be meshtastic or meshcore")
	case !areaPattern.MatchString(op.Area):
		return errors.New("operation area must be a short lower-case word")
	case op.Risk != approval.Disruptive && op.Risk != approval.Destructive:
		return errors.New("registered operations are disruptive or destructive; writes use their own routes")
	case (op.Risk == approval.Destructive) != (op.Acknowledgement != ""):
		return errors.New("a destructive operation, and only a destructive one, defines an acknowledgement")
	case op.Available == nil || op.Plan == nil || op.Execute == nil:
		return errors.New("operation needs Available, Plan and Execute")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, dup := h.ops[op.ID]; dup {
		return fmt.Errorf("operation %q already registered", op.ID)
	}
	h.ops[op.ID] = op
	return nil
}

// Operations returns the registered operations, sorted by ID.
func (h *Hub) Operations() []AdminOperation {
	h.mu.Lock()
	out := make([]AdminOperation, 0, len(h.ops))
	for _, op := range h.ops {
		out = append(out, op)
	}
	h.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (h *Hub) operation(id string) (AdminOperation, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	op, ok := h.ops[id]
	if !ok {
		return AdminOperation{}, fmt.Errorf("unknown operation %q", id)
	}
	return op, nil
}

// canonicalParams returns the compact JSON encoding of params with object
// keys sorted, so equal parameters always bind to the same approval. Empty
// parameters are {}.
func canonicalParams(params json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(params)) == 0 {
		return json.RawMessage("{}"), nil
	}
	d := json.NewDecoder(bytes.NewReader(params))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, errors.New("operation parameters must be a JSON object")
	}
	if _, ok := v.(map[string]any); !ok || d.More() {
		return nil, errors.New("operation parameters must be a JSON object")
	}
	return approval.Params(v)
}

// operationSession reads the session an operation would run in and its
// approval binding (protocol, identity and connection epoch).
func (h *Hub) operationSession(e *Entry, op AdminOperation) (OperationContext, string, error) {
	e.mu.Lock()
	removed, epoch := e.removed, e.epoch
	e.mu.Unlock()
	if removed {
		return OperationContext{}, "", errors.New("radio removed")
	}
	s := e.Manager.Snapshot(0)
	id := identityOf(s, op.Protocol)
	if id == "" {
		return OperationContext{}, "", fmt.Errorf("%s requires a synchronized %s radio", op.ID, op.Protocol)
	}
	return OperationContext{Hub: h, Entry: e, Session: s}, fmt.Sprintf("%s|%s|%d", op.Protocol, id, epoch), nil
}

// PlanOperation validates a registered operation on the radio and issues
// its approval, which carries the impact statement and, for a destructive
// operation, the acknowledgement text to type. Nothing is sent to the radio
// except what the operation's Plan reads.
func (h *Hub) PlanOperation(e *Entry, id string, params json.RawMessage) (approval.Approval, error) {
	op, err := h.operation(id)
	if err != nil {
		return approval.Approval{}, err
	}
	p, err := canonicalParams(params)
	if err != nil {
		return approval.Approval{}, err
	}
	ctx, sess, err := h.operationSession(e, op)
	if err != nil {
		return approval.Approval{}, err
	}
	if ok, why := op.Available(ctx); !ok {
		return approval.Approval{}, fmt.Errorf("%s unavailable: %s", op.ID, why)
	}
	impact, err := op.Plan(ctx, p)
	if err != nil {
		return approval.Approval{}, err
	}
	return h.approvals.Issue(approval.Binding{Radio: e.ID, Session: sess, Operation: op.ID, Params: p},
		approval.Request{Risk: op.Risk, Impact: impact, Acknowledgement: op.Acknowledgement})
}

// ExecuteOperation runs a planned operation with its approval token and,
// for a destructive operation, the typed acknowledgement. A receipt is
// written for every attempt, including refused approvals.
func (h *Hub) ExecuteOperation(e *Entry, id string, params json.RawMessage, token, acknowledgement string) (any, error) {
	op, err := h.operation(id)
	if err != nil {
		return nil, err
	}
	if h.Audit() == nil {
		return nil, fmt.Errorf("%w: privileged operations require the audit store", ErrNoReceipt)
	}
	p, err := canonicalParams(params)
	if err != nil {
		return nil, err
	}
	target := ""
	if op.Target != nil {
		target = op.Target(p)
	}
	b := audit.Begin{Protocol: op.Protocol, Operation: op.ID, Target: target, Risk: string(op.Risk), Approved: token != ""}
	if op.Subject != nil {
		b.Subject = op.Subject(p)
	}
	if acknowledgement != "" {
		b.Acknowledged = []string{"typedAcknowledgement"}
	}
	return audited(h, e, b, func() (any, error) {
		ctx, sess, err := h.operationSession(e, op)
		if err != nil {
			return nil, err
		}
		if _, err = h.approvals.Consume(approval.Binding{Radio: e.ID, Session: sess, Operation: op.ID, Params: p}, token, acknowledgement); err != nil {
			return nil, err
		}
		return op.Execute(ctx, p)
	}, op.Describe)
}
