package meshcore

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/networkproof"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxContacts = 4096
const maxMessages = 500

var errClosed = errors.New("MeshCore session closed")

type Snapshot struct {
	Connected    bool      `json:"connected"`
	Ready        bool      `json:"ready"`
	Error        string    `json:"error,omitempty"`
	HistoryError string    `json:"historyError,omitempty"`
	Device       Device    `json:"device"`
	Self         Self      `json:"self"`
	Contacts     []Contact `json:"contacts"`
	Messages     []Message `json:"messages"`
	BatteryMV    uint16    `json:"batteryMV"`
	Acks         AckStats  `json:"acks"`
}
type request struct {
	track   string
	proof   string
	peer    string
	channel *byte
	text    string
	result  chan error
}
type Client struct {
	observe         func(Self, Message) error
	topology        func(TopologyEvent) // optional observation sink (topology.go)
	mu              sync.Mutex
	s               Snapshot
	link            io.ReadWriteCloser
	done            chan struct{}
	stop            chan struct{}
	once            sync.Once
	req             chan request
	channels        chan channelRequest
	settings        chan deviceRequest
	contactRequests chan contactRequest
	ops             chan opRequest
	acks            *ackTracker
	wait            *remoteWait              // worker-owned: the one outstanding remote request
	remote          map[string]RemoteSession // guarded by mu: logins made in this session
	pendingContacts map[string][]byte
	channelKey      [32]byte
	networkKey      [32]byte
	networkSlots    map[byte]string
	frames          chan []byte
	readErr         chan error
	seq             uint64
	dirty           bool
	waiting         bool
}

func Start(l io.ReadWriteCloser) *Client { return StartObserved(l, nil) }
func StartObserved(l io.ReadWriteCloser, observe func(Self, Message) error) *Client {
	return StartObservedWithNetwork(l, [32]byte{}, observe)
}
func StartObservedWithNetwork(l io.ReadWriteCloser, key [32]byte, observe func(Self, Message) error) *Client {
	return start(l, key, observe, nil)
}
func start(l io.ReadWriteCloser, key [32]byte, observe func(Self, Message) error, topology func(TopologyEvent)) *Client {
	c := &Client{topology: topology, networkKey: key, networkSlots: make(map[byte]string), observe: observe, link: l, done: make(chan struct{}), stop: make(chan struct{}), req: make(chan request), channels: make(chan channelRequest), settings: make(chan deviceRequest), contactRequests: make(chan contactRequest), ops: make(chan opRequest), acks: newAckTracker(), remote: make(map[string]RemoteSession), pendingContacts: make(map[string][]byte), frames: make(chan []byte, 32), readErr: make(chan error, 1), s: Snapshot{Connected: true, Contacts: []Contact{}, Messages: []Message{}}}
	go c.reader()
	go c.run()
	return c
}
func (c *Client) Close() error { c.once.Do(func() { close(c.stop); c.link.Close() }); return nil }
func (c *Client) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.s
	s.Contacts = append([]Contact{}, s.Contacts...)
	s.Messages = append([]Message{}, s.Messages...)
	return s
}
func (c *Client) Send(peer string, ch *byte, text string) error {
	return c.SendTracked(peer, ch, text, "")
}
func (c *Client) SendTracked(peer string, ch *byte, text, track string) error {
	return c.SendTrackedVerified(peer, ch, text, track, "")
}
func (c *Client) SendTrackedVerified(peer string, ch *byte, text, track, proof string) error {
	if !c.Snapshot().Ready {
		return errors.New("MeshCore not synchronized")
	}
	if ch != nil {
		v := *ch
		ch = &v
	}
	r := request{track, proof, strings.ToLower(peer), ch, text, make(chan error, 1)}
	select {
	case c.req <- r:
	case <-c.done:
		return errClosed
	case <-c.stop:
		return errClosed
	case <-time.After(2 * time.Second):
		return errors.New("radio busy; try again")
	}
	select {
	case e := <-r.result:
		return e
	case <-c.done:
		return errors.New("send outcome uncertain; session closed")
	case <-c.stop:
		return errClosed
	case <-time.After(8 * time.Second):
		return errors.New("send outcome uncertain; do not retry automatically")
	}
}
func (c *Client) reader() {
	d := Decoder{Marker: '>'}
	buf := make([]byte, 4096)
	for {
		n, e := c.link.Read(buf)
		if n > 0 {
			d.Feed(buf[:n], func(p []byte) {
				select {
				case c.frames <- p:
				case <-c.stop:
				}
			})
		}
		if e != nil {
			select {
			case c.readErr <- e:
			case <-c.stop:
			}
			return
		}
		select {
		case <-c.stop:
			return
		default:
		}
		if n == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
}
func (c *Client) write(p []byte) error {
	if len(p) > 0 {
		c.mu.Lock()
		v := c.s.Device.Version
		c.mu.Unlock()
		if e := commandAllowed(p[0], v); e != nil {
			return e
		}
	}
	f, e := Frame(p)
	if e != nil {
		return e
	}
	defer clear(f) // the framed copy may hold a login password or channel secret
	if l, ok := c.link.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = l.SetWriteDeadline(time.Now().Add(3 * time.Second))
	}
	for len(f) > 0 {
		n, e := c.link.Write(f)
		if e != nil {
			return e
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		f = f[n:]
	}
	return nil
}
func (c *Client) push(p []byte) {
	c.emitTopology(p)
	switch p[0] {
	case 0x8a:
		c.recordAdvert(p)
	case 0x80, 0x81, 0x8f:
		// ADVERT, PATH_UPDATED and CONTACT_DELETED (overwrite-oldest, MyMesh.cpp:343-350)
		// change the saved inventory: resynchronize on the next tick.
		c.dirty = true
	case 0x83:
		c.waiting = true
	case 0x82:
		// PUSH_CODE_SEND_CONFIRMED: [0x82, ack tag u32, round trip ms u32] (MyMesh.cpp:413-417).
		if len(p) >= 9 {
			c.mu.Lock()
			c.applyAcksLocked(c.acks.confirm(le.Uint32(p[1:5]), le.Uint32(p[5:9]), time.Now()))
			c.mu.Unlock()
		}
	case pushLoginSuccess, pushLoginFail, pushStatusResponse, pushTelemetryResponse, pushTraceData:
		c.offerRemote(p)
	}
}

// applyAcksLocked records ACK correlation results on the retained messages.
func (c *Client) applyAcksLocked(updates []ackUpdate) {
	for _, u := range updates {
		for i := range c.s.Messages {
			m := &c.s.Messages[i]
			if m.ID == u.id && m.Outgoing {
				m.Status = u.status
				if u.trip != 0 {
					m.AckTripMS = u.trip
				}
				c.observeLocked(*m)
				break
			}
		}
	}
	c.s.Acks = c.acks.stats
}
func (c *Client) next(t *time.Timer) ([]byte, error) {
	for {
		select {
		case <-c.stop:
			return nil, errClosed
		case e := <-c.readErr:
			return nil, e
		case <-t.C:
			return nil, errors.New("MeshCore response timeout; reconnect to avoid mismatched replies")
		case p := <-c.frames:
			if p[0] >= 0x80 {
				c.push(p)
				continue
			}
			return p, nil
		}
	}
}
func (c *Client) exchange(p []byte, allowed ...byte) ([]byte, error) {
	if e := c.write(p); e != nil {
		return nil, e
	}
	t := time.NewTimer(4 * time.Second)
	defer t.Stop()
	r, e := c.next(t)
	if e != nil {
		return nil, e
	}
	for _, a := range allowed {
		if r[0] == a {
			return r, nil
		}
	}
	return nil, fmt.Errorf("unexpected MeshCore response code %d; reconnect", r[0])
}
func (c *Client) syncContacts() error {
	c.dirty = false
	p, e := c.exchange([]byte{4}, 2)
	if e != nil {
		return e
	}
	if len(p) != 5 || le.Uint32(p[1:]) > maxContacts {
		return errors.New("invalid contact count")
	}
	count := int(le.Uint32(p[1:]))
	contacts := make([]Contact, 0, count)
	seen := map[string]bool{}
	t := time.NewTimer(15 * time.Second)
	defer t.Stop()
	for {
		p, e = c.next(t)
		if e != nil {
			return e
		}
		if p[0] == 4 {
			if len(p) < 5 || len(contacts) != count {
				return errors.New("incomplete contact inventory")
			}
			break
		}
		if p[0] != 3 || len(contacts) >= count {
			return errors.New("unexpected contact inventory frame")
		}
		v, e := contact(p)
		if e != nil {
			return e
		}
		if seen[v.Key] {
			return errors.New("duplicate contact key")
		}
		seen[v.Key] = true
		contacts = append(contacts, v)
	}
	sort.Slice(contacts, func(i, j int) bool { return contacts[i].Key < contacts[j].Key })
	c.mu.Lock()
	c.s.Contacts = contacts
	c.mu.Unlock()
	c.emitContacts(contacts)
	return nil
}
func (c *Client) append(m Message) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !m.Outgoing && m.Peer != "" {
		var full string
		matches := 0
		for _, v := range c.s.Contacts {
			if strings.HasPrefix(v.Key, m.Peer) {
				full = v.Key
				matches++
			}
		}
		if matches == 1 {
			m.Peer = full
		}
	}
	c.seq++
	m.ID = c.seq
	c.s.Messages = append(c.s.Messages, m)
	c.observeLocked(m)
	if len(c.s.Messages) > maxMessages {
		c.s.Messages = append([]Message(nil), c.s.Messages[len(c.s.Messages)-maxMessages:]...)
	}
	return m.ID
}
func (c *Client) observeLocked(m Message) {
	if c.observe != nil {
		if e := c.observe(c.s.Self, m); e != nil {
			c.s.HistoryError = e.Error()
		}
	}
}
func (c *Client) drain() error {
	c.waiting = false
	for i := 0; i < 32; i++ {
		p, e := c.exchange([]byte{10}, 7, 8, 16, 17, 10, respChannelDataRecv)
		if e != nil {
			return e
		}
		if p[0] == 10 {
			return nil
		}
		if p[0] == respChannelDataRecv {
			// Group datagrams (v11+, MyMesh.cpp:588-624) are queued with messages;
			// MeshBridge does not support them, so they are dequeued and discarded.
			continue
		}
		m, e := message(p)
		if e != nil {
			return e
		}
		// TXT_TYPE_CLI_DATA (TxtDataHelpers.h:7) is a remote CLI reply, not chat.
		// It may carry configuration values, so it is never stored in history; it
		// is delivered only to the matching outstanding remote CLI request.
		if !m.Outgoing && m.TextType == txtTypeCLIData && m.Peer != "" {
			c.offerCLI(m)
			continue
		}
		c.append(m)
	}
	c.waiting = true
	return nil
}
func (c *Client) send(r request) (error, bool) {
	if r.proof != "" && c.Snapshot().Self.Network != r.proof {
		return errors.New("network settings changed; message not sent"), false
	}
	s := c.Snapshot()
	if r.channel == nil {
		matches := 0
		known := false
		for _, v := range s.Contacts {
			if len(r.peer) == 64 && strings.HasPrefix(v.Key, r.peer[:12]) {
				matches++
				known = known || v.Key == r.peer
			}
		}
		if !known || matches != 1 {
			return errors.New("unknown contact or ambiguous public-key prefix"), false
		}
	}
	stamp := uint32(time.Now().Unix())
	p, e := textCommand(r.peer, r.channel, r.text, stamp, s.Self.Name, s.Device.MaxChannels)
	if e != nil {
		return e, false
	}
	expected := byte(6)
	if r.channel != nil {
		expected = 0
	}
	reply, e := c.exchange(p, expected, 1)
	m := Message{Track: r.track, Peer: r.peer, Channel: r.channel, Text: r.text, Timestamp: stamp, Outgoing: true}
	if e != nil {
		m.Status = "send outcome uncertain"
		c.append(m)
		return e, true
	}
	if reply[0] == 1 {
		m.Status = "radio rejected"
		c.append(m)
		return errors.New("radio rejected message"), false
	}
	if expected == 6 {
		// RESP_CODE_SENT: [6, flood, expected ack u32, est timeout ms u32] (MyMesh.cpp:1156-1160).
		if len(reply) < 10 {
			m.Status = "send outcome uncertain"
			c.append(m)
			return errors.New("short sent response"), true
		}
		m.Ack = le.Uint32(reply[2:6])
		m.Status = StatusAwaitingAck
		id := c.append(m)
		c.mu.Lock()
		c.applyAcksLocked(c.acks.expect(m.Ack, id, ackTimeout(le.Uint32(reply[6:10])), time.Now()))
		c.mu.Unlock()
		return nil, false
	}
	m.Status = "radio accepted; delivery unconfirmed"
	c.append(m)
	return nil, false
}
func (c *Client) initialize() error {
	if _, e := rand.Read(c.channelKey[:]); e != nil {
		return e
	}
	p, e := c.exchange([]byte{22, 3}, 13)
	if e != nil {
		return e
	}
	d, e := device(p)
	if e != nil {
		return e
	}
	p, e = c.exchange(append([]byte{1, 3, 0, 0, 0, 0, 0, 0}, []byte("MeshBridge")...), 5)
	if e != nil {
		return e
	}
	s, e := self(p)
	if e != nil {
		return e
	}
	c.mu.Lock()
	c.s.Device = d
	c.s.Self = s
	c.mu.Unlock()
	if c.networkKey != ([32]byte{}) && d.MaxChannels > 0 && d.MaxChannels <= 64 {
		for i := byte(0); i < d.MaxChannels; i++ {
			p, e := c.exchange([]byte{0x1f, i}, 0x12, 1)
			if e != nil {
				return e
			}
			if p[0] == 0x12 {
				if _, e = decodeChannel(p, i); e != nil {
					return e
				}
				c.rememberNetworkChannel(i, p)
			}
			clear(p)
		}
	}
	if e = c.syncContacts(); e != nil {
		return e
	}
	if e = c.drain(); e != nil {
		return e
	}
	c.mu.Lock()
	c.s.Ready = true
	c.mu.Unlock()
	return nil
}
func (c *Client) invalidateNetworkChannel(index byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.networkSlots, index)
	c.s.Self.Network = ""
}
func (c *Client) rememberNetworkChannel(index byte, p []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.networkSlots[index] = networkproof.Digest(c.networkKey, "mc-channel", p)
	c.s.Self.Network = ""
	s := c.s.Self
	max := c.s.Device.MaxChannels
	if max == 0 || max > 64 || len(c.networkSlots) != int(max) {
		return
	}
	var rf [18]byte
	binary.BigEndian.PutUint64(rf[:8], math.Float64bits(s.Frequency))
	binary.BigEndian.PutUint64(rf[8:16], math.Float64bits(s.Bandwidth))
	rf[16] = s.SF
	rf[17] = s.CR
	parts := [][]byte{rf[:]}
	for i := byte(0); i < max; i++ {
		v := c.networkSlots[i]
		if v == "" {
			return
		}
		parts = append(parts, []byte{i}, []byte(v))
	}
	c.s.Self.Network = networkproof.Digest(c.networkKey, "meshcore", parts...)
}

// markTerminal ends the session state. It runs before a fatal result is
// delivered, so no caller can observe Ready (or a network proof) after an
// operation reported that the reply stream is no longer trustworthy.
func (c *Client) markTerminal(terminal error) {
	c.mu.Lock()
	c.s.Ready = false
	c.s.Connected = false
	c.s.Self.Network = ""
	if terminal != nil && !errors.Is(terminal, errClosed) && c.s.Error == "" {
		c.s.Error = terminal.Error()
	}
	c.mu.Unlock()
	c.Close()
}
func (c *Client) run() {
	var terminal error
	defer func() {
		c.markTerminal(terminal)
		close(c.done)
	}()
	// deliver marks the session terminal before a fatal result reaches the caller.
	deliver := func(fatal bool, e error, send func()) bool {
		if fatal {
			terminal = e
			c.markTerminal(e)
		}
		send()
		return fatal
	}
	if terminal = c.initialize(); terminal != nil {
		return
	}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-c.stop:
			return
		case terminal = <-c.readErr:
			return
		case p := <-c.frames:
			if p[0] >= 0x80 {
				c.push(p)
			} else {
				terminal = errors.New("unsolicited response; reconnect")
				return
			}
		case r := <-c.contactRequests:
			v, e, fatal := c.executeContact(r)
			if deliver(fatal, e, func() { r.result <- contactResult{v, e} }) {
				return
			}
		case r := <-c.settings:
			v, e, fatal := c.executeDevice(r)
			if deliver(fatal, e, func() { r.result <- deviceResult{v, e} }) {
				return
			}
		case r := <-c.channels:
			info, e, fatal := c.executeChannel(r)
			if deliver(fatal, e, func() { r.result <- channelResult{info, e} }) {
				return
			}
		case r := <-c.req:
			e, fatal := c.send(r)
			if deliver(fatal, e, func() { r.result <- e }) {
				return
			}
		case r := <-c.ops:
			v, e, fatal := r.fn()
			if deliver(fatal, e, func() { r.result <- opResult{v, e} }) {
				return
			}
		case <-tick.C:
			c.mu.Lock()
			c.applyAcksLocked(c.acks.expire(time.Now()))
			c.mu.Unlock()
			if c.dirty {
				if terminal = c.syncContacts(); terminal != nil {
					return
				}
			}
			if terminal = c.drain(); terminal != nil {
				return
			}
			if time.Since(last) >= 30*time.Second {
				var p []byte
				p, terminal = c.exchange([]byte{20}, 12, 1)
				if terminal != nil {
					return
				}
				if p[0] == 12 && len(p) >= 3 {
					c.mu.Lock()
					c.s.BatteryMV = le.Uint16(p[1:3])
					c.mu.Unlock()
				}
				last = time.Now()
			}
		}
	}
}
