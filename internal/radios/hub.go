// Package radios coordinates independent radio sessions and exclusive endpoints.
package radios

import (
	"context"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/observe"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
	"net"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxRadios = 16

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

type Entry struct {
	ID        string
	Manager   *session.Manager
	mu        sync.Mutex
	spec      transport.Spec
	auto      bool
	desired   bool
	key       string
	next      time.Time
	delay     time.Duration
	lastError string
	// ble is read lock-free by the browser lease pump (BLE), because admin
	// operations hold mu for a whole device round trip that the pump must carry.
	// Writes still happen under mu.
	ble       atomic.Pointer[transport.BLELink]
	removed   bool
	backupKey [32]byte
	// epoch counts connections opened by the hub; approvals bind to it so a
	// reconnect invalidates them. inventory is the last inventoried
	// connection state (audit.go). Both are guarded by mu.
	epoch     uint64
	inventory string
	// coreCheck is the MeshCore reconnect expectation and last check
	// (meshcore_operations.go), guarded by mu.
	coreCheck CoreReconnectStatus
}
type Summary struct {
	ID        string         `json:"id"`
	Spec      transport.Spec `json:"spec"`
	Connected bool           `json:"connected"`
	Ready     bool           `json:"ready"`
	Asleep    bool           `json:"asleep,omitempty"` // see session.Snapshot
	Auto      bool           `json:"auto"`
	Retrying  bool           `json:"retrying"`
	LastError string         `json:"lastError,omitempty"`
}
type Hub struct {
	history *chat.Store
	obs     *observe.Store // optional observation histories; see observe.go
	audit   *audit.Store   // optional administration receipts; see audit.go
	// approvals issues approvals for registered privileged operations
	// (admin_operations.go); ops is the registry, guarded by mu.
	approvals *approval.Authority
	ops       map[string]AdminOperation
	mu        sync.Mutex
	entries   map[string]*Entry
	owners    map[string]string
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	closed    bool
	workers   sync.WaitGroup
	dial      func(context.Context, transport.Spec) (transport.Link, error)
}

func New(initial *session.Manager) *Hub { return NewWithHistory(initial, nil) }
func NewWithHistory(initial *session.Manager, history *chat.Store) *Hub {
	if initial == nil {
		initial = new(session.Manager)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &Hub{history: history, entries: map[string]*Entry{"default": {ID: "default", Manager: initial}}, owners: map[string]string{}, ctx: ctx, cancel: cancel, done: make(chan struct{}), dial: transport.Open,
		approvals: approval.New(), ops: map[string]AdminOperation{}}
	if err := h.registerMeshtasticOperations(); err != nil {
		panic("radios: built-in operation registration: " + err.Error()) // a programming error, caught by tests
	}
	for _, op := range coreOperations() {
		if err := h.RegisterOperation(op); err != nil {
			panic("radios: built-in operation registration: " + err.Error())
		}
	}
	if history != nil {
		initial.SetHistory("default", history.Observe)
		initial.SetNetworkKey(history.NetworkKey())
	}
	go h.loop()
	return h
}
func (h *Hub) Get(id string) (*Entry, error) {
	if id == "" {
		id = "default"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	e := h.entries[id]
	if e == nil || h.closed {
		return nil, errors.New("unknown radio session")
	}
	return e, nil
}
func (h *Hub) Add(id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("radio ID must be 1–40 letters, digits, underscores or hyphens")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("hub closed")
	}
	if len(h.entries) >= maxRadios {
		return errors.New("radio session limit reached")
	}
	if h.entries[id] != nil {
		return errors.New("radio ID already exists")
	}
	m := new(session.Manager)
	if h.history != nil {
		m.SetHistory(id, h.history.Observe)
		m.SetNetworkKey(h.history.NetworkKey())
	}
	if h.obs != nil {
		m.SetObservations(id, h.obs.Ingest)
	}
	h.entries[id] = &Entry{ID: id, Manager: m}
	return nil
}
func (h *Hub) entriesCopy() []*Entry {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*Entry, 0, len(h.entries))
	for _, e := range h.entries {
		out = append(out, e)
	}
	return out
}
func (h *Hub) List() []Summary {
	out := []Summary{}
	for _, e := range h.entriesCopy() {
		e.mu.Lock()
		s := e.Manager.Snapshot(0)
		if !e.removed {
			out = append(out, Summary{ID: e.ID, Spec: e.spec, Connected: s.Connected, Ready: s.Ready, Asleep: s.Asleep, Auto: e.auto,
				Retrying: e.desired && !s.Connected && e.auto, LastError: e.lastError})
		}
		e.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func key(s transport.Spec) string {
	switch s.Kind {
	case "serial":
		a := strings.TrimSpace(s.Address)
		if runtime.GOOS == "windows" {
			a = strings.ToUpper(a)
		}
		return "serial:" + a
	case "tcp":
		host, p, err := net.SplitHostPort(s.Address)
		if err == nil {
			return "tcp:" + net.JoinHostPort(strings.ToLower(host), p)
		}
		return "tcp:" + strings.ToLower(s.Address)
	case "ble":
		return "ble:" + s.Address
	case transport.KindNativeBLE:
		a, _ := transport.NormalizeBLEAddress(s.Address)
		return transport.KindNativeBLE + ":" + a
	}
	return ""
}
func (h *Hub) reserve(e *Entry, k string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("hub closed")
	}
	if k != "" && h.owners[k] != "" && h.owners[k] != e.ID {
		return fmt.Errorf("endpoint already reserved by radio %s", h.owners[k])
	}
	if e.key != "" && h.owners[e.key] == e.ID {
		delete(h.owners, e.key)
	}
	if k != "" {
		h.owners[k] = e.ID
	}
	e.key = k
	return nil
}
func (h *Hub) release(e *Entry) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if e.key != "" && h.owners[e.key] == e.ID {
		delete(h.owners, e.key)
	}
	e.key = ""
}
func validate(s transport.Spec, auto bool) error {
	if len(s.Address) > 512 {
		return errors.New("address too long")
	}
	if s.Protocol != "" && s.Protocol != "raw" && s.Protocol != "meshtastic" && s.Protocol != "meshcore" {
		return errors.New("unknown protocol")
	}
	switch s.Kind {
	case "serial", "tcp", "simulator", "ble":
	case transport.KindNativeBLE:
		if _, err := transport.NormalizeBLEAddress(s.Address); err != nil {
			return err
		}
	default:
		return errors.New("unknown transport")
	}
	if s.Kind != "simulator" && strings.TrimSpace(s.Address) == "" {
		return errors.New("address required")
	}
	if transport.IsBLE(s.Kind) && (s.Protocol == "raw" || s.Protocol == "") {
		return errors.New("BLE requires mesh firmware")
	}
	if s.Kind == "tcp" && s.Protocol == "meshcore" {
		return errors.New("MeshCore TCP not supported")
	}
	if auto && s.Kind != "serial" && s.Kind != "tcp" && s.Kind != transport.KindNativeBLE && s.Kind != "simulator" {
		return errors.New("automatic reconnect supports serial, TCP, native Bluetooth and the simulator only")
	}
	return nil
}
func (h *Hub) Connect(ctx context.Context, e *Entry, s transport.Spec, auto bool) error {
	if err := validate(s, auto); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return errors.New("radio removed")
	}
	if e.Manager.Snapshot(0).Connected {
		return errors.New("disconnect current radio first")
	}
	if err := h.reserve(e, key(s)); err != nil {
		return err
	}
	e.spec = s
	e.auto = auto
	e.desired = true
	e.delay = time.Second
	e.lastError = ""
	e.next = time.Time{}
	err := h.open(ctx, e)
	if err != nil {
		h.failed(e, err)
	}
	return err
}
func (h *Hub) open(ctx context.Context, e *Entry) error {
	clear(e.backupKey[:])
	e.epoch++
	if e.spec.Kind == "ble" {
		b, err := transport.NewBLELink(e.spec.Protocol)
		if err != nil {
			return err
		}
		e.ble.Store(b)
		err = e.Manager.ConnectUsing(ctx, e.spec, func(context.Context, transport.Spec) (transport.Link, error) { return b, nil })
		if err != nil {
			b.Close()
			e.ble.Store(nil)
		}
		return err
	}
	e.ble.Store(nil)
	return e.Manager.ConnectUsing(ctx, e.spec, h.dial)
}
func (h *Hub) failed(e *Entry, err error) {
	e.lastError = err.Error()
	if !e.auto {
		e.desired = false
		h.release(e)
		return
	}
	e.next = time.Now().Add(e.delay)
	e.delay *= 2
	if e.delay > 30*time.Second {
		e.delay = 30 * time.Second
	}
}
func (h *Hub) Disconnect(e *Entry) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	clear(e.backupKey[:])
	e.desired = false
	e.auto = false
	e.lastError = ""
	if b := e.ble.Swap(nil); b != nil {
		b.Close()
	}
	err := e.Manager.Disconnect()
	h.release(e)
	return err
}
func (h *Hub) Remove(e *Entry) error {
	if e.ID == "default" {
		return errors.New("default session cannot be removed")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return errors.New("radio removed")
	}
	e.removed = true
	clear(e.backupKey[:])
	e.desired = false
	e.auto = false
	if b := e.ble.Load(); b != nil {
		b.Close()
	}
	err := e.Manager.Disconnect()
	h.release(e)
	h.mu.Lock()
	delete(h.entries, e.ID)
	h.mu.Unlock()
	return err
}
func (e *Entry) BLE() (*transport.BLELink, error) {
	b := e.ble.Load()
	if b == nil || b.Closed() {
		return nil, errors.New("BLE session closed")
	}
	return b, nil
}
func (h *Hub) loop() {
	defer close(h.done)
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			for _, e := range h.entriesCopy() {
				if !e.mu.TryLock() {
					continue
				}
				if !e.desired || e.removed {
					e.mu.Unlock()
					continue
				}
				if s := e.Manager.Snapshot(0); s.Connected {
					if s.Ready {
						e.delay = time.Second
						e.lastError = ""
					}
					report, due := h.inventoryDue(e, s)
					check := s.Ready && s.Spec.Protocol == "meshcore" && e.coreCheck.Pending != nil
					e.mu.Unlock()
					if due {
						h.recordInventory(report)
					}
					if check {
						h.workers.Add(1)
						go func(e *Entry) { defer h.workers.Done(); h.checkCoreReconnect(e) }(e)
					}
					continue
				}
				if !e.auto {
					e.desired = false
					h.release(e)
					e.mu.Unlock()
					continue
				}
				if time.Now().Before(e.next) {
					e.mu.Unlock()
					continue
				}
				h.workers.Add(1)
				go func(e *Entry) {
					defer h.workers.Done()
					defer e.mu.Unlock()
					ctx, cancel := context.WithTimeout(h.ctx, transport.OpenTimeout(e.spec.Kind))
					defer cancel()
					if err := h.open(ctx, e); err != nil {
						h.failed(e, err)
					} else {
						e.next = time.Now().Add(e.delay)
						e.delay *= 2
						if e.delay > 30*time.Second {
							e.delay = 30 * time.Second
						}
					}
				}(e)
			}
		}
	}
}
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	h.cancel()
	<-h.done
	h.workers.Wait()
	for _, e := range h.entriesCopy() {
		h.Disconnect(e)
	}
}
