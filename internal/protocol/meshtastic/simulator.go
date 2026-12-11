package meshtastic

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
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
}

// SimDevice is a simulated radio whose settings persist across connections,
// like a physical radio on one port. It models firmware v2.7.26 AdminModule
// closely enough for tests: get/set of every settings section, begin/commit
// edit transactions (unsaved changes are lost on reboot), reboots after
// commit and after reboot-causing sets outside a transaction (FirmwareEffect),
// routing ACK/NAK correlation, the session passkey (checked only for remote
// requests, from != 0, as firmware does) and firmware value clamps. It drops
// the link on reboot and refuses connections while booting or down. It is not
// independent firmware validation and does not model Bluetooth.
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
	failNext    *pb.Routing_Error // see FailNextSet
}

// FailNextSet makes the next set_config/module_config/channel/owner request
// fail without being applied: with a routing NAK carrying code, or, for code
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
	r := newSimRadio()
	r.owner.Id = fmt.Sprintf("!%08x", o.NodeNum)
	return &SimDevice{opts: o, radio: r}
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
func (d *SimDevice) Open() (io.ReadWriteCloser, error) {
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
	go d.serve(b)
	return a, nil
}

func (d *SimDevice) serve(b net.Conn) {
	defer func() {
		b.Close()
		d.mu.Lock()
		if d.conn == b {
			d.conn = nil
		}
		d.mu.Unlock()
	}()
	dec := new(Decoder)
	buf := make([]byte, 4096)
	// Like the firmware PhoneAPI, nothing is sent to a client before it asks
	// for the configuration (want_config_id); requests are still processed.
	synced := false
	send := func(m *pb.FromRadio) {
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
			case *pb.ToRadio_WantConfigId:
				synced = true
				d.sync(v.WantConfigId, send)
			case *pb.ToRadio_Packet:
				d.packet(v.Packet, send)
			}
		})
	}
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
		d.bootUntil = time.Now().Add(d.opts.BootTime)
		if d.editOpen {
			d.radio, d.saved, d.editOpen = d.saved, nil, false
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
	r.configs["config.lora"] = &pb.Config{PayloadVariant: &pb.Config_Lora{Lora: &pb.Config_LoRaConfig{UsePreset: true, Region: pb.Config_LoRaConfig_US, HopLimit: 3, TxEnabled: true}}}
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

func (d *SimDevice) sync(nonce uint32, send func(*pb.FromRadio)) {
	r := d.radio
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_MyInfo{MyInfo: &pb.MyNodeInfo{MyNodeNum: d.opts.NodeNum, RebootCount: d.rebootCount}}})
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: &pb.NodeInfo{Num: d.opts.NodeNum, User: proto.Clone(r.owner).(*pb.User)}}})
	lat, lon := int32(265620000), int32(-818620000)
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: &pb.NodeInfo{Num: simPeer,
		User:     &pb.User{LongName: "Demo peer", ShortName: "PEER"},
		Position: &pb.Position{LatitudeI: &lat, LongitudeI: &lon}}}})
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Metadata{Metadata: &pb.DeviceMetadata{FirmwareVersion: SimulatorFirmware, HwModel: r.owner.HwModel}}})
	for _, ch := range r.channels {
		if ch.GetRole() != pb.Channel_DISABLED {
			send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Channel{Channel: ch}})
		}
	}
	for _, id := range []string{"config.device", "config.lora", "config.display"} {
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Config{Config: r.configs[id]}})
	}
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_ConfigCompleteId{ConfigCompleteId: nonce}})
}

func (d *SimDevice) packet(pkt *pb.MeshPacket, send func(*pb.FromRadio)) {
	local := d.opts.NodeNum
	dd := pkt.GetDecoded()
	reply := func(port pb.PortNum, payload []byte) {
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: local, To: local,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: port, Payload: payload, RequestId: pkt.GetId()}}}}})
	}
	switch dd.GetPortnum() {
	case pb.PortNum_TEXT_MESSAGE_APP:
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: simPeer, To: local, Id: pkt.GetId() + 1,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TEXT_MESSAGE_APP, Payload: append([]byte("Echo: "), dd.GetPayload()...)}}}}})
	case pb.PortNum_ADMIN_APP:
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
		return 0, false
	}
	if from != 0 && !bytes.Equal(a.SessionPasskey, simPasskey) {
		return pb.Routing_ADMIN_BAD_SESSION_KEY, true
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
