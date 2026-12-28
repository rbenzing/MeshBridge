package meshtastic

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

const (
	simLocal = 0x12345678
	simPeer  = 0x87654321
	// SimChatty is a reachable simulated node that talks on the channel and
	// sends unsolicited direct messages; SimOffline is listed but unreachable.
	SimChatty  = 0x13572468
	SimOffline = 0x0badc0de
	// SimDistant is several hops away: the local node hears a relay rebroadcast
	// (implicit ACK) but no destination ACK arrives.
	SimDistant = 0x0d15ea5e
	// SimUnsolicitedEvery is how many client texts on one connection trigger
	// one unsolicited direct message from SimChatty.
	SimUnsolicitedEvery = 4
	// SimulatorFirmware is the firmware version the simulator reports.
	SimulatorFirmware = "2.7.26.54e0d8d-sim"
)

// simPasskey is an obvious test value, not a firmware secret.
var simPasskey = []byte{1, 2, 3, 4, 5, 6, 7, 8}

// SimOptions controls the simulated reboot. Firmware waits
// FirmwareRebootDelaySeconds; the simulator defaults are short for tests.
type SimOptions struct {
	RebootDelay time.Duration // from the triggering write to the link drop
	BootTime    time.Duration // the radio is unreachable for this long
	NodeNum     uint32        // local node number (default 0x12345678)
	TrackPoints int           // extra Distant-node positions per connection (sim_observe.go)
	// Firmware is the reported DeviceMetadata.firmware_version (default SimulatorFirmware).
	Firmware string
	// Factory starts the radio in its factory state (region UNSET, default
	// names and channel, no PKI keys), as after factory_reset_config.
	Factory bool
	// APIClientTimeout is how long an API client whose link closed without
	// ToRadio.disconnect still counts as connected (default 15 min,
	// SERIAL_CONNECTION_TIMEOUT, SerialConsole.cpp:27, 118-121).
	APIClientTimeout time.Duration
}

// SimDevice is a simulated radio whose settings persist across connections,
// like a physical radio on one port. It models firmware v2.7.26 AdminModule
// closely enough for tests: get/set of every settings section, begin/commit
// edit transactions (unsaved changes are lost on reboot), reboots after
// commit and after reboot-causing sets outside a transaction (FirmwareEffect),
// routing ACK/NAK correlation, the session passkey (checked only for remote
// requests, from != 0, as firmware does) and firmware value clamps. It drops
// the link on reboot and refuses connections while booting or down. It also
// models the maintenance commands (maintenance.go): reboot, shutdown, both
// factory resets, node database commands and the fixed position, and the
// firmware's LoRa normalisation (normalizeLoRa, regions.go) on set and boot.
// It is not independent firmware validation and does not model Bluetooth.
type SimDevice struct {
	mu          sync.Mutex
	opts        SimOptions
	radio       *simRadio
	saved       *simRadio // settings at begin_edit_settings, restored if rebooted before commit
	editOpen    bool
	conn        net.Conn
	bootUntil   time.Time
	down        bool
	rebootCount uint32
	commits     int
	shutdowns   int
	introduced  map[uint32]bool   // nodes that answered a name request (sim_observe.go)
	failNext    *pb.Routing_Error // see FailNextSet
	// Node database (NodeDB): other nodes in firmware order, and the local
	// node's position (set_fixed_position).
	nodes    []*pb.NodeInfo
	position *pb.Position
	// keyGen numbers the PKI key pair; factory_reset_device discards it.
	keyGen  byte
	hasKeys bool
	// stale: API clients (by OpenClient name) whose link closed without
	// ToRadio.disconnect, until they time out. Firmware PhoneAPI clients share
	// one to-phone queue (MeshService toPhoneQueue), so such a client keeps
	// "downloading" mesh packets meant for the active one.
	stale map[string]time.Time
	// remote holds simulated mesh nodes that answer remote admin (sim_remote.go).
	remote map[uint32]*SimRemote
}

// FailNextSet makes the next set_config/module_config/channel/owner request
// or maintenance command fail without being applied: with a routing NAK carrying code, or, for code
// 0, with no reply at all (a lost or timed-out request).
func (d *SimDevice) FailNextSet(code uint32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := pb.Routing_Error(code)
	d.failNext = &c
}

// NewSimDevice returns a simulated radio in its default configuration.
func NewSimDevice(o SimOptions) *SimDevice {
	if o.RebootDelay == 0 {
		o.RebootDelay = 20 * time.Millisecond
	}
	if o.BootTime == 0 {
		o.BootTime = 100 * time.Millisecond
	}
	if o.NodeNum == 0 {
		o.NodeNum = simLocal
	}
	if o.Firmware == "" {
		o.Firmware = SimulatorFirmware
	}
	if o.APIClientTimeout == 0 {
		o.APIClientTimeout = 15 * time.Minute
	}
	d := &SimDevice{opts: o, keyGen: 1, hasKeys: !o.Factory, nodes: simPeers()}
	if o.Factory {
		d.radio = factoryRadio(o.NodeNum)
	} else {
		d.radio = newSimRadio()
		d.radio.owner.Id = fmt.Sprintf("!%08x", o.NodeNum)
		d.setKeys()
	}
	return d
}

// simPeers is the initial node database (besides the local node).
func simPeers() []*pb.NodeInfo {
	lat, lon := int32(265620000), int32(-818620000)
	return []*pb.NodeInfo{
		{Num: simPeer, Snr: 6.25, User: &pb.User{LongName: "Demo peer", ShortName: "PEER"}, Position: &pb.Position{LatitudeI: &lat, LongitudeI: &lon}},
		{Num: SimChatty, User: &pb.User{Id: "!13572468", LongName: "Chatty peer", ShortName: "CHAT"}},
		{Num: SimOffline, User: &pb.User{Id: "!0badc0de", LongName: "Offline node", ShortName: "OFFL"}},
		{Num: SimDistant, HopsAway: proto.Uint32(3), User: &pb.User{Id: "!0d15ea5e", LongName: "Distant node", ShortName: "DIST"}},
	}
}

// SimPublicKey is the simulated local node's public key for key generation
// gen (test value, not derived with Curve25519).
func SimPublicKey(node uint32, gen byte) []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(node>>(8*(i%4))) ^ byte(i) ^ (gen * 0x5b)
	}
	return k
}

// setKeys installs the public key of keyGen in the security config and owner
// (firmware generates or regenerates the pair when a region is set,
// AdminModule.cpp:817-836). The private key is not modelled.
func (d *SimDevice) setKeys() {
	pub := SimPublicKey(d.opts.NodeNum, d.keyGen)
	d.radio.configs["config.security"].GetSecurity().PublicKey = pub
	d.radio.owner.PublicKey = append([]byte(nil), pub...)
	d.hasKeys = true
}

// Shutdowns returns how many shutdown commands took effect.
func (d *SimDevice) Shutdowns() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.shutdowns
}

// NodeNumbers returns the node numbers in the simulated node database
// (excluding the local node) and their favourite/ignored flags.
func (d *SimDevice) NodeNumbers() map[uint32][2]bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[uint32][2]bool{}
	for _, n := range d.nodes {
		out[n.GetNum()] = [2]bool{n.GetIsFavorite(), n.GetIsIgnored()}
	}
	return out
}

var (
	simRegistryMu sync.Mutex
	simRegistry   = map[string]*SimDevice{}
)

// SimulateAt connects to the simulated radio registered under address,
// creating it on first use, so settings survive reconnects. An empty address
// connects to a fresh, unregistered radio.
func SimulateAt(address string) (io.ReadWriteCloser, error) {
	if address == "" {
		return Simulate(), nil
	}
	simRegistryMu.Lock()
	d := simRegistry[address]
	if d == nil {
		d = NewSimDevice(SimOptions{})
		simRegistry[address] = d
	}
	simRegistryMu.Unlock()
	return d.Open()
}

// Simulate returns a link to a fresh simulated radio.
func Simulate() io.ReadWriteCloser {
	l, _ := NewSimDevice(SimOptions{}).Open()
	return l
}

// SetDown makes the radio unreachable (or reachable again); a down radio
// refuses new connections, as after a failed reboot.
func (d *SimDevice) SetDown(down bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.down = down
}

// Stats returns the reboot and commit counters.
func (d *SimDevice) Stats() (reboots uint32, commits int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rebootCount, d.commits
}

// Reboot power-cycles the radio now (unsaved transaction changes are lost).
func (d *SimDevice) Reboot() {
	d.mu.Lock()
	defer d.mu.Unlock()
	saved := d.opts.RebootDelay
	d.opts.RebootDelay = time.Nanosecond
	d.rebootLocked()
	d.opts.RebootDelay = saved
}

// Open connects a client. Only one connection exists at a time, like a
// serial port; a radio that is booting or down refuses the connection.
func (d *SimDevice) Open() (io.ReadWriteCloser, error) { return d.OpenClient("serial") }

// OpenClient connects through the named firmware API client ("serial",
// "ble", "tcp"): reconnecting with the same name reuses that PhoneAPI, a
// different name is a separate client sharing the to-phone queue.
func (d *SimDevice) OpenClient(api string) (io.ReadWriteCloser, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.down || time.Now().Before(d.bootUntil) {
		return nil, errors.New("simulated radio unreachable (rebooting or down)")
	}
	if d.conn != nil {
		return nil, errors.New("simulated radio already connected")
	}
	a, b := net.Pipe()
	d.conn = b
	go d.serve(b, api)
	return a, nil
}

func (d *SimDevice) serve(b net.Conn, api string) {
	// Like the firmware PhoneAPI, nothing is sent to a client before it asks
	// for the configuration (want_config_id); requests are still processed.
	// ToRadio.disconnect closes the client (PhoneAPI.cpp:190-192, 112-135).
	synced, closed, syncs := false, false, 0
	defer func() {
		b.Close()
		d.mu.Lock()
		if d.conn == b { // closed by the client side, not by a restart
			d.conn = nil
			if synced && !closed {
				if d.stale == nil {
					d.stale = map[string]time.Time{}
				}
				d.stale[api] = time.Now().Add(d.opts.APIClientTimeout)
			}
		}
		d.mu.Unlock()
	}()
	dec := new(Decoder)
	buf := make([]byte, 4096)
	texts := 0                      // client texts on this connection (deterministic traffic triggers)
	send := func(m *pb.FromRadio) { // called with d.mu held
		if _, queued := m.PayloadVariant.(*pb.FromRadio_Packet); queued && d.stolen(api) {
			return // downloaded by a stale client from the shared queue
		}
		if f, e := Frame(mustMarshal(m)); e == nil && synced {
			_, _ = b.Write(f)
		}
	}
	for {
		n, e := b.Read(buf)
		if e != nil {
			return
		}
		dec.Feed(buf[:n], func(p []byte) {
			var tr pb.ToRadio
			if proto.Unmarshal(p, &tr) != nil {
				return
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			if d.conn != b {
				return // rebooted
			}
			switch v := tr.PayloadVariant.(type) {
			case *pb.ToRadio_Disconnect:
				synced, closed = false, true
			case *pb.ToRadio_WantConfigId:
				synced, closed = true, false
				delete(d.stale, api) // the same PhoneAPI restarts
				syncs++
				d.sync(v.WantConfigId, send, syncs == 1)
			case *pb.ToRadio_Packet:
				d.packet(v.Packet, send, &texts)
			}
		})
	}
}

// stolen reports whether another API client that went away without
// disconnecting still drains the shared to-phone queue; d.mu is held.
func (d *SimDevice) stolen(api string) bool {
	for other, until := range d.stale {
		if other != api && time.Now().Before(until) {
			return true
		}
	}
	return false
}

// rebootLocked schedules the reboot after RebootDelay: the link drops, the
// radio is unreachable for BootTime and an open transaction is discarded.
func (d *SimDevice) rebootLocked() {
	conn := d.conn
	time.AfterFunc(d.opts.RebootDelay, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.conn != conn {
			return
		}
		d.rebootCount++
		d.stale = nil // a restart forgets every API client
		d.bootUntil = time.Now().Add(d.opts.BootTime)
		if d.editOpen {
			d.radio, d.saved, d.editOpen = d.saved, nil, false
		}
		// Boot: preset bootstrap and applied tx power (NodeDB.cpp:1320-1324,
		// RadioInterface.cpp:782-843).
		if l := d.radio.configs["config.lora"].GetLora(); l != nil {
			normalizeLoRa(l, l)
		}
		d.conn = nil
		if conn != nil {
			conn.Close()
		}
	})
}

type simRadio struct {
	owner    *pb.User
	configs  map[string]*pb.Config       // by section id
	modules  map[string]*pb.ModuleConfig // by section id
	channels [maxChannels]*pb.Channel
}

func (r *simRadio) clone() *simRadio {
	c := &simRadio{owner: proto.Clone(r.owner).(*pb.User), configs: map[string]*pb.Config{}, modules: map[string]*pb.ModuleConfig{}}
	for k, v := range r.configs {
		c.configs[k] = proto.Clone(v).(*pb.Config)
	}
	for k, v := range r.modules {
		c.modules[k] = proto.Clone(v).(*pb.ModuleConfig)
	}
	for i, ch := range r.channels {
		c.channels[i] = proto.Clone(ch).(*pb.Channel)
	}
	return c
}

func newSimRadio() *simRadio {
	r := &simRadio{
		owner:   &pb.User{Id: "!12345678", LongName: "Simulated Heltec", ShortName: "SIM", HwModel: pb.HardwareModel_HELTEC_V3},
		configs: map[string]*pb.Config{},
		modules: map[string]*pb.ModuleConfig{},
	}
	r.configs["config.device"] = &pb.Config{PayloadVariant: &pb.Config_Device{Device: &pb.Config_DeviceConfig{NodeInfoBroadcastSecs: 10800}}}
	r.configs["config.position"] = &pb.Config{PayloadVariant: &pb.Config_Position{Position: &pb.Config_PositionConfig{PositionBroadcastSecs: 3600, GpsUpdateInterval: 120}}}
	r.configs["config.power"] = &pb.Config{PayloadVariant: &pb.Config_Power{Power: &pb.Config_PowerConfig{MinWakeSecs: 10}}}
	r.configs["config.network"] = &pb.Config{PayloadVariant: &pb.Config_Network{Network: &pb.Config_NetworkConfig{NtpServer: "meshtastic.pool.ntp.org"}}}
	r.configs["config.display"] = &pb.Config{PayloadVariant: &pb.Config_Display{Display: &pb.Config_DisplayConfig{ScreenOnSecs: 60, Oled: pb.Config_DisplayConfig_OLED_SSD1306}}}
	lora := &pb.Config_LoRaConfig{UsePreset: true, Region: pb.Config_LoRaConfig_US, HopLimit: 3, TxEnabled: true}
	normalizeLoRa(lora, lora) // as reported after boot (RadioInterface.cpp:508-534, 832-843)
	r.configs["config.lora"] = &pb.Config{PayloadVariant: &pb.Config_Lora{Lora: lora}}
	r.configs["config.bluetooth"] = &pb.Config{PayloadVariant: &pb.Config_Bluetooth{Bluetooth: &pb.Config_BluetoothConfig{Enabled: true, Mode: pb.Config_BluetoothConfig_RANDOM_PIN}}}
	r.configs["config.security"] = &pb.Config{PayloadVariant: &pb.Config_Security{Security: &pb.Config_SecurityConfig{SerialEnabled: true}}}
	r.configs["config.sessionkey"] = &pb.Config{PayloadVariant: &pb.Config_Sessionkey{Sessionkey: &pb.Config_SessionkeyConfig{}}}
	r.configs["config.device_ui"] = &pb.Config{PayloadVariant: &pb.Config_DeviceUi{DeviceUi: &pb.DeviceUIConfig{}}}
	for _, s := range sectionsOrder {
		if s.kind == kindModule && s.access == AccessEditable {
			m := &pb.ModuleConfig{}
			m.ProtoReflect().Mutable(s.member)
			r.modules[s.id] = m
		}
	}
	r.channels[0] = &pb.Channel{Index: 0, Role: pb.Channel_PRIMARY, Settings: &pb.ChannelSettings{Psk: []byte{1}, Name: "Demo"}}
	for i := int32(1); i < maxChannels; i++ {
		r.channels[i] = &pb.Channel{Index: i, Role: pb.Channel_DISABLED}
	}
	return r
}

func (d *SimDevice) sync(nonce uint32, send func(*pb.FromRadio), first bool) {
	r := d.radio
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_MyInfo{MyInfo: &pb.MyNodeInfo{MyNodeNum: d.opts.NodeNum, RebootCount: d.rebootCount}}})
	self := &pb.NodeInfo{Num: d.opts.NodeNum, User: proto.Clone(r.owner).(*pb.User)}
	if d.position != nil {
		self.Position = proto.Clone(d.position).(*pb.Position)
	}
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: self}})
	heard := uint32(time.Now().Unix()) - 300
	for _, n := range d.nodes {
		n = proto.Clone(n).(*pb.NodeInfo)
		if n.Num == simPeer {
			n.LastHeard = heard
			if n.Position != nil {
				n.Position.Time = heard
			}
		}
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: n}})
	}
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Metadata{Metadata: &pb.DeviceMetadata{FirmwareVersion: d.opts.Firmware, HwModel: r.owner.HwModel}}})
	for _, ch := range r.channels {
		if ch.GetRole() != pb.Channel_DISABLED {
			send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Channel{Channel: ch}})
		}
	}
	for _, id := range []string{"config.device", "config.lora", "config.display"} {
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Config{Config: r.configs[id]}})
	}
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_ConfigCompleteId{ConfigCompleteId: nonce}})
	if first {
		d.observations(send)
	}
}

func (d *SimDevice) packet(pkt *pb.MeshPacket, send func(*pb.FromRadio), texts *int) {
	local := d.opts.NodeNum
	dd := pkt.GetDecoded()
	reply := func(port pb.PortNum, payload []byte) {
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: local, To: local,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: port, Payload: payload, RequestId: pkt.GetId()}}}}})
	}
	switch dd.GetPortnum() {
	case pb.PortNum_TEXT_MESSAGE_APP:
		d.text(pkt, local, send, texts)
	case pb.PortNum_TRACEROUTE_APP:
		if dd.GetWantResponse() {
			d.traceroute(pkt, send)
		}
	case pb.PortNum_NODEINFO_APP:
		if dd.GetWantResponse() {
			d.userInfo(pkt, send)
		}
	case pb.PortNum_ADMIN_APP:
		if r := d.remote[pkt.GetTo()]; r != nil {
			d.remoteAdmin(r, pkt, send)
			return
		}
		if pkt.GetTo() != local {
			return
		}
		var a pb.AdminMessage
		if proto.Unmarshal(dd.GetPayload(), &a) != nil {
			return
		}
		if resp := d.radio.get(&a, dd.GetWantResponse()); resp != nil {
			resp.SessionPasskey = simPasskey
			reply(pb.PortNum_ADMIN_APP, mustMarshal(resp))
		} else if code, ok := d.set(&a, pkt.GetFrom()); ok {
			reply(pb.PortNum_ROUTING_APP, mustMarshal(&pb.Routing{Variant: &pb.Routing_ErrorReason{ErrorReason: code}}))
		}
	}
}

// get answers get requests (only when want_response is set, as firmware does).
func (r *simRadio) get(a *pb.AdminMessage, wantResponse bool) *pb.AdminMessage {
	if !wantResponse {
		return nil
	}
	switch v := a.PayloadVariant.(type) {
	case *pb.AdminMessage_GetConfigRequest:
		for _, s := range sectionsOrder {
			if s.kind == kindConfig && s.request == int32(v.GetConfigRequest) {
				return &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_GetConfigResponse{GetConfigResponse: proto.Clone(r.configs[s.id]).(*pb.Config)}}
			}
		}
	case *pb.AdminMessage_GetModuleConfigRequest:
		resp := &pb.ModuleConfig{} // firmware returns no variant for types it does not handle
		for _, s := range sectionsOrder {
			if s.kind == kindModule && s.request == int32(v.GetModuleConfigRequest) && r.modules[s.id] != nil {
				resp = proto.Clone(r.modules[s.id]).(*pb.ModuleConfig)
			}
		}
		return &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_GetModuleConfigResponse{GetModuleConfigResponse: resp}}
	case *pb.AdminMessage_GetChannelRequest:
		if i := v.GetChannelRequest; i >= 1 && i <= maxChannels {
			return &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_GetChannelResponse{GetChannelResponse: proto.Clone(r.channels[i-1]).(*pb.Channel)}}
		}
	case *pb.AdminMessage_GetOwnerRequest:
		return &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_GetOwnerResponse{GetOwnerResponse: proto.Clone(r.owner).(*pb.User)}}
	}
	return nil
}

// set applies set/transaction requests and returns the routing code to
// acknowledge with; ok is false for messages the simulator ignores. Like
// firmware, the passkey is only checked for remote requests (from != 0).
func (d *SimDevice) set(a *pb.AdminMessage, from uint32) (code pb.Routing_Error, ok bool) {
	switch v := a.PayloadVariant.(type) {
	case *pb.AdminMessage_GetChannelRequest:
		if v.GetChannelRequest < 1 || v.GetChannelRequest > maxChannels {
			return pb.Routing_BAD_REQUEST, true
		}
		return 0, false
	case *pb.AdminMessage_SetConfig, *pb.AdminMessage_SetModuleConfig, *pb.AdminMessage_SetChannel, *pb.AdminMessage_SetOwner,
		*pb.AdminMessage_BeginEditSettings, *pb.AdminMessage_CommitEditSettings:
	default:
		if !maintenanceVariant(a) {
			return 0, false
		}
	}
	if from != 0 && !bytes.Equal(a.SessionPasskey, simPasskey) {
		return pb.Routing_ADMIN_BAD_SESSION_KEY, true
	}
	if maintenanceVariant(a) {
		if f := d.failNext; f != nil {
			d.failNext = nil
			return *f, *f != pb.Routing_NONE
		}
		d.maintenance(a)
		return pb.Routing_NONE, true
	}
	switch a.PayloadVariant.(type) {
	case *pb.AdminMessage_BeginEditSettings:
		if !d.editOpen {
			d.saved = d.radio.clone()
		}
		d.editOpen = true
		return pb.Routing_NONE, true
	case *pb.AdminMessage_CommitEditSettings:
		d.editOpen, d.saved = false, nil
		d.commits++
		d.rebootLocked()
		return pb.Routing_NONE, true
	}
	if f := d.failNext; f != nil {
		d.failNext = nil
		return *f, *f != pb.Routing_NONE
	}
	section, before, code := d.radio.apply(a)
	if section == "config.lora" && code == pb.Routing_NONE {
		var old pb.Config
		_ = proto.Unmarshal(before, &old)
		if old.GetLora().GetRegion() == pb.Config_LoRaConfig_UNSET && d.radio.configs[section].GetLora().GetRegion() != pb.Config_LoRaConfig_UNSET {
			d.setKeys() // first region set: PKI keys (re)generated, AdminModule.cpp:817-836
		}
	}
	if code == pb.Routing_NONE && section != "" && !d.editOpen {
		if plan, err := PlanWrite(section, before, d.radio.payload(section)); err == nil && plan.Reboot {
			d.rebootLocked()
		}
	}
	return code, true
}

// payload returns the current section payload.
func (r *simRadio) payload(section string) []byte {
	switch {
	case strings.HasPrefix(section, "config."):
		return mustMarshal(r.configs[section])
	case strings.HasPrefix(section, "module."):
		return mustMarshal(r.modules[section])
	case section == "owner":
		return mustMarshal(r.owner)
	}
	if n, ok := strings.CutPrefix(section, "channel."); ok {
		if i, err := strconv.Atoi(n); err == nil && i >= 0 && i < maxChannels {
			return mustMarshal(r.channels[i])
		}
	}
	return nil
}

// apply stores a set request and returns the section, its previous payload
// and the routing code.
func (r *simRadio) apply(a *pb.AdminMessage) (string, []byte, pb.Routing_Error) {
	switch v := a.PayloadVariant.(type) {
	case *pb.AdminMessage_SetConfig:
		fd := v.SetConfig.ProtoReflect().WhichOneof(configOneof)
		if fd == nil {
			return "", nil, pb.Routing_BAD_REQUEST
		}
		id := "config." + string(fd.Name())
		if id == "config.device_ui" || id == "config.sessionkey" {
			return "", nil, pb.Routing_NONE // firmware treats these as no-ops
		}
		before := r.payload(id)
		c := proto.Clone(v.SetConfig).(*pb.Config)
		if l := c.GetLora(); l != nil {
			normalizeLoRa(r.configs[id].GetLora(), l) // set-time clamps and first region set; boot-time part at reboot
		}
		if dev := c.GetDevice(); dev != nil {
			if dev.NodeInfoBroadcastSecs < 3600 {
				dev.NodeInfoBroadcastSecs = 3600 // min_node_info_broadcast_secs
			}
			if dev.RebroadcastMode == pb.Config_DeviceConfig_NONE && (dev.Role == pb.Config_DeviceConfig_ROUTER || dev.Role == pb.Config_DeviceConfig_ROUTER_LATE) {
				dev.RebroadcastMode = pb.Config_DeviceConfig_ALL
			}
		}
		if p := c.GetPower(); p != nil && p.OnBatteryShutdownAfterSecs > 0 && p.OnBatteryShutdownAfterSecs < 30 {
			p.OnBatteryShutdownAfterSecs = 30
		}
		r.configs[id] = c
		return id, before, pb.Routing_NONE
	case *pb.AdminMessage_SetModuleConfig:
		fd := v.SetModuleConfig.ProtoReflect().WhichOneof(moduleOneof)
		if fd == nil {
			return "", nil, pb.Routing_BAD_REQUEST
		}
		id := "module." + string(fd.Name())
		if r.modules[id] == nil {
			return "", nil, pb.Routing_NONE // firmware ignores types it does not handle
		}
		before := r.payload(id)
		m := proto.Clone(v.SetModuleConfig).(*pb.ModuleConfig)
		if ni := m.GetNeighborInfo(); ni != nil && ni.UpdateInterval < 14400 {
			ni.UpdateInterval = 21600 // default_neighbor_info_broadcast_secs
		}
		r.modules[id] = m
		return id, before, pb.Routing_NONE
	case *pb.AdminMessage_SetChannel:
		c := v.SetChannel
		if c.GetIndex() < 0 || c.GetIndex() >= maxChannels {
			return "", nil, pb.Routing_BAD_REQUEST
		}
		if c.GetRole() == pb.Channel_PRIMARY {
			for _, other := range r.channels {
				if other.GetRole() == pb.Channel_PRIMARY {
					other.Role = pb.Channel_SECONDARY
				}
			}
		}
		r.channels[c.GetIndex()] = proto.Clone(c).(*pb.Channel)
		return "", nil, pb.Routing_NONE // channel sets never reboot
	case *pb.AdminMessage_SetOwner:
		o := v.SetOwner
		for _, name := range []string{o.GetLongName(), o.GetShortName()} {
			if name != "" && strings.TrimSpace(name) == "" {
				return "", nil, pb.Routing_BAD_REQUEST
			}
		}
		before := r.payload("owner")
		if o.GetLongName() != "" {
			r.owner.LongName = o.GetLongName()
		}
		if o.GetShortName() != "" {
			r.owner.ShortName = o.GetShortName()
		}
		r.owner.IsLicensed = o.GetIsLicensed()
		if o.IsUnmessagable != nil {
			r.owner.IsUnmessagable = proto.Bool(o.GetIsUnmessagable())
		}
		return "owner", before, pb.Routing_NONE
	}
	return "", nil, pb.Routing_BAD_REQUEST
}

func simText(from, to, id, channel uint32, text string) *pb.FromRadio {
	return &pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: from, To: to, Id: id, Channel: channel,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TEXT_MESSAGE_APP, Payload: []byte(text)}}}}}
}

// simRouting is the routing packet firmware delivers to the phone for an
// ACK or NAK: portnum ROUTING_APP, Routing.error_reason, request_id = the
// original packet id, on the original channel (MeshModule.cpp:48-74).
func simRouting(from, to, requestID, channel uint32, reason pb.Routing_Error) *pb.FromRadio {
	return &pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: from, To: to, Channel: channel, Priority: pb.MeshPacket_ACK,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_ROUTING_APP, RequestId: requestID,
			Payload: mustMarshal(&pb.Routing{Variant: &pb.Routing_ErrorReason{ErrorReason: reason}})}}}}}
}

// text answers a client text deterministically (firmware v2.7.26 semantics):
//   - direct with want_ack to a reachable node (Demo peer, Chatty peer): the
//     destination's ReliableRouter::sniffReceived returns an ACK, Routing
//     error_reason NONE from the destination (ReliableRouter.cpp:96-111),
//     followed by an "Echo: <text>" direct reply from that node;
//   - direct with want_ack to Distant node (3 hops): the local node hears a
//     relay rebroadcast and generates an implicit ACK, Routing NONE from the
//     local node (ReliableRouter.cpp:54-57); no destination ACK, no echo;
//   - direct to any other node (Offline node or unknown): no node answers, so
//     after NUM_RELIABLE_RETX attempts the local node's
//     NextHopRouter::doRetransmissions returns MAX_RETRANSMIT from the local
//     node (NextHopRouter.cpp:280-285, NextHopRouter.h:93);
//   - broadcast on channel c: the "Echo: <text>" direct reply from Demo peer
//     and one channel text "Chatty peer heard: <text>" on channel c;
//   - every SimUnsolicitedEvery-th text on a connection: an unsolicited direct
//     message "Unsolicited #n from Chatty peer".
//
// Reply packet ids are the request id + 1, + 2 and + 3.
func (d *SimDevice) text(pkt *pb.MeshPacket, local uint32, send func(*pb.FromRadio), texts *int) {
	id, to, ch := pkt.GetId(), pkt.GetTo(), pkt.GetChannel()
	payload := string(pkt.GetDecoded().GetPayload())
	*texts++
	switch {
	case to == Broadcast:
		send(simText(simPeer, local, id+1, 0, "Echo: "+payload))
		send(simText(SimChatty, Broadcast, id+2, ch, "Chatty peer heard: "+payload))
	case to == simPeer || to == SimChatty:
		if pkt.GetWantAck() {
			send(simRouting(to, local, id, ch, pb.Routing_NONE))
		}
		send(simText(to, local, id+1, 0, "Echo: "+payload))
	case to == SimDistant:
		if pkt.GetWantAck() {
			send(simRouting(local, local, id, ch, pb.Routing_NONE))
		}
	case !slices.ContainsFunc(d.nodes, func(n *pb.NodeInfo) bool { return n.Num == to }):
		// Without the recipient's key firmware refuses a direct message (src/mesh/Router.cpp:660-665). The
		// nodes in the database count as nodes with a key.
		send(simRouting(local, local, id, ch, pb.Routing_PKI_SEND_FAIL_PUBLIC_KEY))
	default:
		if pkt.GetWantAck() {
			send(simRouting(local, local, id, ch, pb.Routing_MAX_RETRANSMIT))
		}
	}
	if *texts%SimUnsolicitedEvery == 0 {
		send(simText(SimChatty, local, id+3, 0, fmt.Sprintf("Unsolicited #%d from Chatty peer", *texts/SimUnsolicitedEvery)))
	}
}
