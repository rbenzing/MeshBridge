package session

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/networkproof"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/transport"
	"io"
	"sort"
	"sync"
	"time"
)

// errNotSynchronized is returned when a Meshtastic-only operation is attempted
// before the radio has finished its initial sync, or on a different protocol.
//
//lint:ignore ST1005 Meshtastic is a proper noun
var errNotSynchronized = errors.New("Meshtastic not synchronized")

const maxEvents = 1000
const maxNodes = 4096
const maxMessages = 500

type Event struct {
	Seq  uint64    `json:"seq"`
	Time time.Time `json:"time"`
	Kind string    `json:"kind"`
	Text string    `json:"text"`
	Hex  string    `json:"hex,omitempty"`
}
type Snapshot struct {
	Network        string             `json:"-"`
	HistoryError   string             `json:"historyError,omitempty"`
	Connected      bool               `json:"connected"`
	Spec           transport.Spec     `json:"spec"`
	Events         []Event            `json:"events"`
	Cursor         uint64             `json:"cursor"`
	Ready          bool               `json:"ready"`
	Asleep         bool               `json:"asleep,omitempty"` // a Meshtastic radio in power-saving sleep that has not answered yet
	Local          uint32             `json:"local"`
	Nodes          []mt.Node          `json:"nodes"`
	Messages       []mt.Message       `json:"messages"`
	Channels       []mt.ChannelInfo   `json:"channels"`
	Display        *mt.DisplayInfo    `json:"display,omitempty"`
	ConfigSections []mt.ConfigSection `json:"configSections"`
	ConfigRecords  int                `json:"configRecords"`
	MeshCore       *mc.Snapshot       `json:"meshcore,omitempty"`
}
type Manager struct {
	displayKey     [32]byte
	displayMu      sync.Mutex
	displayPending *displayPending
	mta            meshtasticAdmin // Meshtastic settings state (meshtastic_settings.go)
	networkKey     [32]byte
	networkSlots   map[uint8]string
	networkLoRa    string
	network        string
	observer       func(chat.Record) error
	historyRadio   string
	historySession string
	historyError   string
	core           *mc.Client
	mu             sync.Mutex
	writeMu        sync.Mutex
	link           transport.Link
	generation     uint64
	spec           transport.Spec
	events         []Event
	seq            uint64
	nonce, local   uint32
	ready          bool
	nodes          map[uint32]mt.Node
	messages       []mt.Message
	configRecords  int
	asleep         bool // the radio said it is in light sleep and has not answered yet
	channels       map[uint8]mt.ChannelInfo
	display        *mt.DisplayInfo
	configSections map[mt.ConfigSection]bool
	obs            observation // observation histories and traceroute (observe.go)
}

func (m *Manager) eventLocked(kind, text string, data []byte) {
	m.seq++
	m.events = append(m.events, Event{m.seq, time.Now().UTC(), kind, text, hex.EncodeToString(data)})
	if len(m.events) > maxEvents {
		copy(m.events, m.events[len(m.events)-maxEvents:])
		m.events = m.events[:maxEvents]
	}
}
func randomID() (uint32, error) {
	var b [4]byte
	for {
		if _, e := rand.Read(b[:]); e != nil {
			return 0, e
		}
		n := binary.LittleEndian.Uint32(b[:])
		if n != 0 && n != 69420 && n != 69421 {
			return n, nil
		}
	}
}
func (m *Manager) SetNetworkKey(key [32]byte) { m.mu.Lock(); defer m.mu.Unlock(); m.networkKey = key }
func (m *Manager) SetHistory(radio string, observer func(chat.Record) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.historyRadio = radio
	m.observer = observer
}
func (m *Manager) Connect(ctx context.Context, s transport.Spec) error {
	return m.ConnectUsing(ctx, s, transport.Open)
}
func (m *Manager) ConnectUsing(ctx context.Context, s transport.Spec, open func(context.Context, transport.Spec) (transport.Link, error)) error {
	if s.Protocol == "" {
		s.Protocol = "raw"
	}
	if s.Protocol != "raw" && s.Protocol != "meshtastic" && s.Protocol != "meshcore" {
		return errors.New("unsupported protocol")
	}
	if s.Protocol == "meshcore" && s.Kind != "serial" && s.Kind != "simulator" && !transport.IsBLE(s.Kind) {
		return errors.New("MeshCore requires serial, BLE or simulator in this version")
	}
	var displayKey [32]byte
	if _, e := rand.Read(displayKey[:]); e != nil {
		return e
	}
	sid, e := chat.ID()
	if e != nil {
		return e
	}
	nonce, e := randomID()
	if e != nil {
		return e
	}
	m.mu.Lock()
	if m.core != nil && !m.core.Snapshot().Connected {
		m.core = nil
		m.link = nil
	}
	if m.link != nil {
		m.mu.Unlock()
		return errors.New("disconnect current radio first")
	}
	m.generation++
	gen := m.generation
	m.mu.Unlock()
	l, e := open(ctx, s)
	if e != nil {
		return e
	}
	m.mu.Lock()
	if m.generation != gen || m.link != nil {
		m.mu.Unlock()
		l.Close()
		return errors.New("connection superseded")
	}
	m.link = l
	m.historySession = sid
	m.historyError = ""
	m.core = nil
	m.spec = s
	m.nonce = nonce
	m.displayKey = displayKey
	m.ready = s.Protocol == "raw"
	m.local = 0
	m.nodes = map[uint32]mt.Node{}
	m.messages = nil
	m.configRecords = 0
	m.asleep = false
	m.channels = make(map[uint8]mt.ChannelInfo)
	m.display = nil
	m.configSections = make(map[mt.ConfigSection]bool)
	m.networkSlots = make(map[uint8]string)
	m.networkLoRa = ""
	m.network = ""
	m.obs.trace.pending, m.obs.user.pending = nil, nil
	m.eventLocked("system", "Connected: "+s.Kind+" "+s.Address, nil)
	if s.Protocol == "meshcore" {
		observer, radio := m.observer, m.historyRadio
		m.core = mc.StartObservedWithTopology(l, m.networkKey, func(self mc.Self, msg mc.Message) error {
			if observer == nil {
				return nil
			}
			t := chat.Target{Protocol: "meshcore", Identity: self.Key, Kind: s.Kind, Address: s.Address, Network: self.Network}
			id := msg.Track
			if id == "" {
				id = fmt.Sprintf("%s-mc-%d", sid, msg.ID)
			}
			d := chat.Draft{Peer: msg.Peer, Channel: msg.Channel, Text: msg.Text}
			return observer(chat.Record{ID: id, Radio: radio, Target: t, Draft: d, Conversation: chat.Conversation(t, d), Sender: msg.Peer, RadioTimestamp: msg.Timestamp, Outgoing: msg.Outgoing, Status: msg.Status})
		}, m.meshCoreTopologyLocked())
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	go m.read(l, gen, s.Protocol)
	if s.Protocol == "meshtastic" {
		if e = m.write(gen, configRequest(s.Kind, nonce), true); e != nil {
			m.closeLost(gen) // the link refused the first write
			return e
		}
		go m.maintain(gen)
	}
	return nil
}

// How long the initial synchronisation may take. A radio in power-saving light sleep loses what arrives over USB:
// firmware 2.7.26 does not wake on serial data (src/sleep.cpp). It looks up briefly every 30 s (PowerFSM.cpp
// SLEEP_TIME), usually too short to answer, and stays awake after ls_secs (Default.h: 5 minutes unless changed).
const (
	// syncRetryAfter is how long the first configuration request may go unanswered before it is sent again.
	syncRetryAfter = 2 * time.Second
	// syncTimeout is the wait for the first record. It outlasts one 30 s sleep, so that a sleeping radio has
	// printed sleepMark by then.
	syncTimeout = 40 * time.Second
	// sleepingSyncTimeout is that wait for a radio that says it is asleep: the default sleep and a margin.
	sleepingSyncTimeout = 6 * time.Minute
	// sleepMark is in the log line a radio prints at each look-up ("Exit light sleep cause: 4").
	sleepMark = "light sleep"
)

// configRequest is the want_config frame for a session. On a byte stream it follows 32 START2 bytes, as in the
// official Python client (meshtastic/stream_interface.py connect), which make the radio's frame parser look for
// a new frame.
func configRequest(kind string, nonce uint32) []byte {
	f, _ := mt.Frame(mt.ConfigRequest(nonce))
	if transport.IsBLE(kind) {
		return f
	}
	return append(bytes.Repeat([]byte{0xc3}, 32), f...)
}

func (m *Manager) maintain(g uint64) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	start := time.Now()
	last := start
	answered := false // the first record (MyNodeInfo) has arrived
	for now := range t.C {
		m.mu.Lock()
		valid := m.generation == g && m.link != nil
		ready := m.ready
		if !answered && m.local != 0 {
			answered, start = true, now // the download itself is timed from here, however long the radio slept
		}
		if m.mta.syncGen == g && m.mta.syncStarted.After(start) {
			start = m.mta.syncStarted // a resynchronisation restarts the sync timeout
		}
		limit := syncTimeout
		if answered {
			limit = resyncTimeout
		} else if m.asleep {
			limit = sleepingSyncTimeout
		}
		timedOut := !ready && now.Sub(start) > limit
		// Until the radio answers, the same request is sent again every second; a repeat of the same id restarts the
		// same download. Bluetooth keeps its single request: this was measured on USB serial only.
		var request []byte
		if valid && !ready && !answered && !timedOut && !transport.IsBLE(m.spec.Kind) && now.Sub(start) >= syncRetryAfter {
			request = configRequest(m.spec.Kind, m.nonce)
		}
		if valid && timedOut {
			m.eventLocked("system", "Meshtastic sync timed out; verify firmware and reconnect", nil)
		}
		m.mu.Unlock()
		if !valid {
			return
		}
		if timedOut {
			m.closeGeneration(g)
			return
		}
		if request != nil && m.write(g, request, true) != nil {
			m.closeLost(g)
			return
		}
		if now.Sub(last) >= 30*time.Second {
			f, _ := mt.Frame(mt.Heartbeat())
			if m.write(g, f, true) != nil {
				m.closeLost(g)
				return
			}
			last = now
		}
	}
}

// noticeSleepLocked looks for sleepMark in the text a radio prints before it answers. tail carries the end of the
// previous read, where the mark may have been cut in two.
func (m *Manager) noticeSleepLocked(tail, data []byte) []byte {
	if m.asleep || m.local != 0 {
		return nil
	}
	tail = append(tail, data...)
	if bytes.Contains(tail, []byte(sleepMark)) {
		m.asleep = true
		m.eventLocked("system", "The radio is in power-saving sleep; asking again until it wakes", nil)
		return nil
	}
	return tail[max(0, len(tail)-len(sleepMark)+1):]
}

func (m *Manager) read(l transport.Link, g uint64, protocol string) {
	buf := make([]byte, 4096)
	dec := new(mt.Decoder)
	var tail []byte
	for {
		n, e := l.Read(buf)
		m.mu.Lock()
		if m.generation != g {
			m.mu.Unlock()
			return
		}
		if n > 0 {
			if protocol == "raw" {
				m.eventLocked("rx", string(buf[:n]), buf[:n])
			} else {
				tail = m.noticeSleepLocked(tail, buf[:n])
				dec.Feed(buf[:n], m.updateLocked)
			}
		}
		if e != nil {
			m.link = nil
			m.ready = false
			m.eventLocked("system", "Connection closed: "+e.Error(), nil)
			m.mu.Unlock()
			l.Close()
			return
		}
		m.mu.Unlock()
		if n == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
}
func (m *Manager) updateLocked(p []byte) {
	u, e := mt.Decode(p)
	if e != nil {
		m.eventLocked("protocol", "Malformed frame ignored", nil)
		return
	}
	m.receiveDisplayLocked(u)
	m.topologyLocked(u)
	if n := u.Node; n != nil && n.ID != 0 {
		old, ok := m.nodes[n.ID]
		if ok || len(m.nodes) < maxNodes {
			if n.Name != "" {
				old.Name = n.Name
			}
			if n.Short != "" {
				old.Short = n.Short
			}
			if n.Lat != nil {
				old.Lat = n.Lat
				old.Lon = n.Lon
			}
			if n.SNR != nil {
				old.SNR = n.SNR
			}
			if n.Metrics != nil && (old.Metrics == nil || old.Metrics.Time == 0 || (n.Metrics.Time != 0 && n.Metrics.Time >= old.Metrics.Time)) {
				old.Metrics = n.Metrics
			}
			old.ID = n.ID
			m.nodes[n.ID] = old
		}
	}
	if u.ChannelInfo != nil {
		if m.channels == nil {
			m.channels = make(map[uint8]mt.ChannelInfo)
		}
		m.channels[u.ChannelInfo.Index] = *u.ChannelInfo
		if m.networkSlots == nil {
			m.networkSlots = make(map[uint8]string)
		}
		// A missing/redacted active key is not evidence of network identity.
		if u.ChannelInfo.Role != 0 && (u.ChannelInfo.KeyMode == "not reported" || u.ChannelInfo.KeyMode == "none or omitted" || u.ChannelInfo.KeyMode == "unknown key format") {
			m.networkSlots[u.ChannelInfo.Index] = ""
		} else {
			m.networkSlots[u.ChannelInfo.Index] = networkproof.Digest(m.networkKey, "mt-channel", u.NetworkMaterial)
		}
		m.refreshNetworkLocked()
	}
	if u.DisplayInfo != nil {
		m.display = u.DisplayInfo
	}
	if u.ConfigSection != nil {
		if m.configSections == nil {
			m.configSections = make(map[mt.ConfigSection]bool)
		}
		m.configSections[*u.ConfigSection] = true
		if u.ConfigSection.Kind == "radio" && u.ConfigSection.Field == 6 {
			m.networkLoRa = networkproof.Digest(m.networkKey, "mt-lora", u.NetworkMaterial)
			m.refreshNetworkLocked()
		}
	}
	switch u.Type {
	case "local":
		m.local = u.Local
		m.asleep = false
	case "complete":
		if u.Nonce == m.nonce && m.local != 0 {
			m.ready = true
			m.refreshNetworkLocked()
			m.eventLocked("protocol", "Meshtastic configuration synchronized", nil)
		}
	case "text":
		if u.Message != nil {
			for _, old := range m.messages {
				if old.ID != 0 && old.ID == u.Message.ID && old.From == u.Message.From {
					return
				}
			}
			m.appendMessage(*u.Message)
		}
	case "routing":
		// Direct messages only (broadcasts are never acknowledged); labels and
		// transitions in meshtastic_delivery.go.
		for i := range m.messages {
			a := &m.messages[i]
			if a.Outgoing && a.To != mt.Broadcast && a.ID == u.RequestID && u.RequestID != 0 &&
				u.RoutingTo == m.local && uint32(a.Channel) == u.RoutingChannel {
				if next, ok := nextDelivery(a.Status, u.RoutingCode, u.RoutingFrom == a.To); ok {
					a.Status = next
					m.observeLocked(*a)
				}
			}
		}
	case "reboot":
		m.ready = false
		m.eventLocked("protocol", "Radio rebooted; reconnect required", nil)
		g := m.generation
		go m.closeGeneration(g)
	default:
		if len(u.Type) > 7 && u.Type[:7] == "config-" {
			m.configRecords++
		}
	}
}
func (m *Manager) refreshNetworkLocked() {
	m.network = ""
	if !m.ready || m.networkLoRa == "" {
		return
	}
	primary := 0
	parts := [][]byte{[]byte(m.networkLoRa)}
	for i := uint8(0); i < 8; i++ {
		if c, ok := m.channels[i]; ok {
			if c.Role == 1 {
				primary++
			}
			d := m.networkSlots[i]
			if d == "" {
				return
			}
			parts = append(parts, []byte{i}, []byte(d))
		}
	}
	if primary == 1 {
		m.network = networkproof.Digest(m.networkKey, "meshtastic", parts...)
	}
}
func (m *Manager) appendMessage(msg mt.Message) {
	if msg.Track == "" {
		id, err := chat.ID()
		if err == nil {
			msg.Track = id
		} else {
			m.historyError = err.Error()
		}
	}
	m.messages = append(m.messages, msg)
	m.observeLocked(msg)
	if len(m.messages) > maxMessages {
		m.messages = append([]mt.Message(nil), m.messages[len(m.messages)-maxMessages:]...)
	}
}
func (m *Manager) observeLocked(msg mt.Message) {
	if m.observer == nil {
		return
	}
	t := chat.Target{Protocol: "meshtastic", Identity: fmt.Sprintf("%08x", m.local), Kind: m.spec.Kind, Address: m.spec.Address, Network: m.network}
	if m.local == 0 {
		m.historyError = "message received before local identity; not archived"
		return
	}
	id := msg.Track
	if id == "" {
		id = fmt.Sprintf("%s-mt-%t-%08x-%08x", m.historySession, msg.Outgoing, msg.From, msg.ID)
		if msg.ID == 0 {
			id += fmt.Sprintf("-%d", len(m.messages))
		}
	}
	ch := byte(msg.Channel)
	d := chat.Draft{To: msg.To, Channel: &ch, Text: msg.Text}
	conv := chat.Conversation(t, d)
	if !msg.Outgoing && msg.To != mt.Broadcast {
		conv = fmt.Sprintf("node:%08x", msg.From)
	}
	if e := m.observer(chat.Record{ID: id, Radio: m.historyRadio, Target: t, Draft: d, Conversation: conv, Sender: fmt.Sprintf("%08x", msg.From), Outgoing: msg.Outgoing, Status: msg.Status}); e != nil {
		m.historyError = e.Error()
	}
}

// closeGeneration deliberately ends session generation g; a Meshtastic link
// first tells the firmware (goodbyeWhileReading).
func (m *Manager) closeGeneration(g uint64) { m.closeGen(g, true) }

// closeLost ends generation g after its link failed (no goodbye).
func (m *Manager) closeLost(g uint64) { m.closeGen(g, false) }

func (m *Manager) closeGen(g uint64, goodbye bool) {
	if goodbye {
		m.goodbyeWhileReading(func() bool { return m.generation == g })
	}
	m.mu.Lock()
	if m.generation != g {
		m.mu.Unlock()
		return
	}
	l := m.link
	m.link = nil
	m.ready = false
	m.generation++
	m.mu.Unlock()
	if l != nil {
		l.Close()
	}
}

// goodbyeWhileReading sends ToRadio.disconnect on the current Meshtastic link
// (when current reports that the session is still the one being closed)
// BEFORE the generation changes. The read loop exits on a generation change;
// keeping it running until the goodbye is written means the radio's own
// output is still drained, so the goodbye cannot queue behind a radio write
// that nobody reads.
func (m *Manager) goodbyeWhileReading(current func() bool) {
	m.mu.Lock()
	l := m.link
	ok := l != nil && m.core == nil && m.spec.Protocol == "meshtastic" && current()
	m.mu.Unlock()
	if ok {
		m.meshtasticGoodbye(l)
	}
}
func (m *Manager) Disconnect() error {
	m.goodbyeWhileReading(func() bool { return true })
	m.mu.Lock()
	core := m.core
	m.core = nil
	l := m.link
	m.link = nil
	m.ready = false
	m.generation++
	m.eventLocked("system", "Disconnected", nil)
	m.mu.Unlock()
	if core != nil {
		return core.Close()
	}
	if l != nil {
		return l.Close()
	}
	return nil
}
func (m *Manager) Send(data []byte) error {
	m.mu.Lock()
	g := m.generation
	m.mu.Unlock()
	return m.write(g, data, false)
}
func (m *Manager) write(g uint64, data []byte, structured bool) error {
	if len(data) == 0 || len(data) > 4096 {
		return errors.New("send length must be 1–4096 bytes")
	}
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	m.mu.Lock()
	l := m.link
	if m.generation != g || l == nil {
		m.mu.Unlock()
		return errors.New("not connected")
	}
	if structured != (m.spec.Protocol != "raw") || m.spec.Protocol == "meshcore" {
		m.mu.Unlock()
		return errors.New("wrong protocol mode")
	}
	m.mu.Unlock()
	if c, ok := l.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	}
	for off := 0; off < len(data); {
		n, e := l.Write(data[off:])
		if n > 0 {
			off += n
		}
		if e != nil {
			return fmt.Errorf("wrote %d bytes: %w", off, e)
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation == g && !structured {
		m.eventLocked("tx", string(data), data)
	}
	return nil
}
func (m *Manager) Chat(to uint32, channel uint8, text string) error {
	return m.ChatTracked(to, channel, text, "")
}
func (m *Manager) ChatTracked(to uint32, channel uint8, text, track string) error {
	return m.ChatTrackedVerified(to, channel, text, track, "")
}
func (m *Manager) ChatTrackedVerified(to uint32, channel uint8, text, track, proof string) error {
	id, e := randomID()
	if e != nil {
		return e
	}
	p, e := mt.TextRequest(to, id, channel, text)
	if e != nil {
		return e
	}
	f, _ := mt.Frame(p)
	m.mu.Lock()
	if !m.ready || m.spec.Protocol != "meshtastic" || m.link == nil || (proof != "" && m.network != proof) {
		m.mu.Unlock()
		return errNotSynchronized
	}
	g := m.generation
	m.appendMessage(mt.Message{Track: track, From: m.local, To: to, ID: id, Channel: channel, Text: text, Outgoing: true, Status: "submitting"})
	m.mu.Unlock()
	e = m.write(g, f, true)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation == g {
		for i := range m.messages {
			if m.messages[i].Outgoing && m.messages[i].ID == id && m.messages[i].Status == "submitting" {
				if e == nil {
					m.messages[i].Status = "submitted to transport"
				} else {
					m.messages[i].Status = "send failed or uncertain"
				}
				m.observeLocked(m.messages[i])
			}
		}
	}
	return e
}
func (m *Manager) Snapshot(after uint64) Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Snapshot{Network: m.network, HistoryError: m.historyError, Connected: m.link != nil, Spec: m.spec, Events: []Event{}, Cursor: m.seq, Ready: m.ready, Asleep: m.asleep && m.link != nil, Local: m.local, Nodes: []mt.Node{}, Messages: append([]mt.Message{}, m.messages...), ConfigRecords: m.configRecords}
	if m.core != nil {
		v := m.core.Snapshot()
		s.MeshCore = &v
		s.Connected = v.Connected
		s.Ready = v.Ready
		s.Network = v.Self.Network
	}
	if m.display != nil {
		v := *m.display
		s.Display = &v
	}
	s.Channels = []mt.ChannelInfo{}
	s.ConfigSections = []mt.ConfigSection{}
	for _, v := range m.channels {
		s.Channels = append(s.Channels, v)
	}
	sort.Slice(s.Channels, func(i, j int) bool { return s.Channels[i].Index < s.Channels[j].Index })
	for v := range m.configSections {
		s.ConfigSections = append(s.ConfigSections, v)
	}
	sort.Slice(s.ConfigSections, func(i, j int) bool {
		if s.ConfigSections[i].Kind != s.ConfigSections[j].Kind {
			return s.ConfigSections[i].Kind < s.ConfigSections[j].Kind
		}
		return s.ConfigSections[i].Field < s.ConfigSections[j].Field
	})
	for _, n := range m.nodes {
		s.Nodes = append(s.Nodes, n)
	}
	sort.Slice(s.Nodes, func(i, j int) bool { return s.Nodes[i].ID < s.Nodes[j].ID })
	for _, e := range m.events {
		if e.Seq > after {
			s.Events = append(s.Events, e)
		}
	}
	return s
}

func (m *Manager) CoreChat(peer string, channel *byte, text string) error {
	return m.CoreChatTracked(peer, channel, text, "")
}
func (m *Manager) CoreChatTracked(peer string, channel *byte, text, track string) error {
	return m.CoreChatTrackedVerified(peer, channel, text, track, "")
}
func (m *Manager) CoreChatTrackedVerified(peer string, channel *byte, text, track, proof string) error {
	m.mu.Lock()
	c := m.core
	m.mu.Unlock()
	if c == nil {
		return errors.New("MeshCore not connected")
	}
	return c.SendTrackedVerified(peer, channel, text, track, proof)
}

func (m *Manager) CoreChannel(index byte) (mc.ChannelInfo, error) {
	m.mu.Lock()
	c := m.core
	m.mu.Unlock()
	if c == nil {
		return mc.ChannelInfo{}, errors.New("MeshCore not connected")
	}
	return c.Channel(index)
}
func (m *Manager) CoreChannelBackup(index byte, identity string) (mc.ChannelInfo, [16]byte, error) {
	m.mu.Lock()
	c := m.core
	m.mu.Unlock()
	if c == nil {
		return mc.ChannelInfo{}, [16]byte{}, errors.New("MeshCore not connected")
	}
	return c.ReadChannelForBackup(index, identity)
}
func (m *Manager) CoreSetChannel(change mc.ChannelChange) (mc.ChannelInfo, error) {
	m.mu.Lock()
	c := m.core
	m.mu.Unlock()
	if c == nil {
		return mc.ChannelInfo{}, errors.New("MeshCore not connected")
	}
	return c.SetChannel(change)
}

func (m *Manager) CoreDeviceSettings(change *mc.DeviceChange) (mc.DeviceSettings, error) {
	m.mu.Lock()
	c := m.core
	m.mu.Unlock()
	if c == nil {
		return mc.DeviceSettings{}, errors.New("MeshCore not connected")
	}
	return c.DeviceSettings(change)
}

func (m *Manager) CoreContacts(change *mc.ContactChange) (mc.ContactAdmin, error) {
	m.mu.Lock()
	c := m.core
	m.mu.Unlock()
	if c == nil {
		return mc.ContactAdmin{}, errors.New("MeshCore not connected")
	}
	return c.ContactAdmin(change)
}
