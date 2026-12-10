package meshtastic

import (
	"bytes"
	"io"
	"net"
	"strings"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

const (
	simLocal = 0x12345678
	simPeer  = 0x87654321
)

// simPasskey is an obvious test value, not a firmware secret.
var simPasskey = []byte{1, 2, 3, 4, 5, 6, 7, 8}

// simRadio models the firmware v2.7.26 AdminModule closely enough for tests:
// get/set config, module config, channel and owner, begin/commit edit
// transactions, routing ACK/NAK correlation and the firmware's value clamps.
// Deviations: it requires the session passkey on every set (firmware checks it
// only for remote admin, from != 0), and it never reboots or drops the link,
// although firmware reboots after many sets outside a transaction and after
// commit_edit_settings. It is not independent firmware validation.
type simRadio struct {
	owner    *pb.User
	configs  map[string]*pb.Config       // by section id
	modules  map[string]*pb.ModuleConfig // by section id
	channels [maxChannels]*pb.Channel
	editOpen bool
	commits  int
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

// Simulate returns a simulated radio that speaks the same stream framing.
func Simulate() io.ReadWriteCloser {
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		r := newSimRadio()
		d := new(Decoder)
		buf := make([]byte, 4096)
		send := func(m *pb.FromRadio) {
			f, e := Frame(mustMarshal(m))
			if e == nil {
				_, _ = b.Write(f)
			}
		}
		for {
			n, e := b.Read(buf)
			if e != nil {
				return
			}
			d.Feed(buf[:n], func(p []byte) {
				var tr pb.ToRadio
				if proto.Unmarshal(p, &tr) != nil {
					return
				}
				switch v := tr.PayloadVariant.(type) {
				case *pb.ToRadio_WantConfigId:
					r.sync(v.WantConfigId, send)
				case *pb.ToRadio_Packet:
					r.packet(v.Packet, send)
				}
			})
		}
	}()
	return a
}

func (r *simRadio) sync(nonce uint32, send func(*pb.FromRadio)) {
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_MyInfo{MyInfo: &pb.MyNodeInfo{MyNodeNum: simLocal}}})
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: &pb.NodeInfo{Num: simLocal, User: proto.Clone(r.owner).(*pb.User)}}})
	lat, lon := int32(265620000), int32(-818620000)
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: &pb.NodeInfo{Num: simPeer,
		User:     &pb.User{LongName: "Demo peer", ShortName: "PEER"},
		Position: &pb.Position{LatitudeI: &lat, LongitudeI: &lon}}}})
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Channel{Channel: r.channels[0]}})
	for _, id := range []string{"config.device", "config.lora", "config.display"} {
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Config{Config: r.configs[id]}})
	}
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_ConfigCompleteId{ConfigCompleteId: nonce}})
}

func (r *simRadio) packet(pkt *pb.MeshPacket, send func(*pb.FromRadio)) {
	d := pkt.GetDecoded()
	reply := func(port pb.PortNum, payload []byte) {
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: simLocal, To: simLocal,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: port, Payload: payload, RequestId: pkt.GetId()}}}}})
	}
	switch d.GetPortnum() {
	case pb.PortNum_TEXT_MESSAGE_APP:
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: simPeer, To: simLocal, Id: pkt.GetId() + 1,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TEXT_MESSAGE_APP, Payload: append([]byte("Echo: "), d.GetPayload()...)}}}}})
	case pb.PortNum_ADMIN_APP:
		if pkt.GetTo() != simLocal {
			return
		}
		var a pb.AdminMessage
		if proto.Unmarshal(d.GetPayload(), &a) != nil {
			return
		}
		if resp := r.admin(&a, d.GetWantResponse()); resp != nil {
			resp.SessionPasskey = simPasskey
			reply(pb.PortNum_ADMIN_APP, mustMarshal(resp))
		} else if code, ok := r.adminSet(&a); ok {
			reply(pb.PortNum_ROUTING_APP, mustMarshal(&pb.Routing{Variant: &pb.Routing_ErrorReason{ErrorReason: code}}))
		}
	}
}

// admin answers get requests (only when want_response is set, as firmware does).
func (r *simRadio) admin(a *pb.AdminMessage, wantResponse bool) *pb.AdminMessage {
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

// adminSet applies set/transaction requests and returns the routing code to
// acknowledge with; ok is false for messages the simulator ignores.
func (r *simRadio) adminSet(a *pb.AdminMessage) (code pb.Routing_Error, ok bool) {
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
	if !bytes.Equal(a.SessionPasskey, simPasskey) {
		return pb.Routing_ADMIN_BAD_SESSION_KEY, true
	}
	switch v := a.PayloadVariant.(type) {
	case *pb.AdminMessage_BeginEditSettings:
		r.editOpen = true
	case *pb.AdminMessage_CommitEditSettings:
		r.editOpen = false
		r.commits++
	case *pb.AdminMessage_SetConfig:
		return r.setConfig(v.SetConfig), true
	case *pb.AdminMessage_SetModuleConfig:
		fd := v.SetModuleConfig.ProtoReflect().WhichOneof(moduleOneof)
		if fd == nil {
			return pb.Routing_BAD_REQUEST, true
		}
		id := "module." + string(fd.Name())
		if r.modules[id] == nil {
			return pb.Routing_NONE, true // firmware ignores types it does not handle
		}
		m := proto.Clone(v.SetModuleConfig).(*pb.ModuleConfig)
		if ni := m.GetNeighborInfo(); ni != nil && ni.UpdateInterval < 14400 {
			ni.UpdateInterval = 21600 // default_neighbor_info_broadcast_secs
		}
		r.modules[id] = m
	case *pb.AdminMessage_SetChannel:
		c := v.SetChannel
		if c.GetIndex() < 0 || c.GetIndex() >= maxChannels {
			return pb.Routing_BAD_REQUEST, true
		}
		if c.GetRole() == pb.Channel_PRIMARY {
			for _, other := range r.channels {
				if other.GetRole() == pb.Channel_PRIMARY {
					other.Role = pb.Channel_SECONDARY
				}
			}
		}
		r.channels[c.GetIndex()] = proto.Clone(c).(*pb.Channel)
	case *pb.AdminMessage_SetOwner:
		o := v.SetOwner
		for _, name := range []string{o.GetLongName(), o.GetShortName()} {
			if name != "" && strings.TrimSpace(name) == "" {
				return pb.Routing_BAD_REQUEST, true
			}
		}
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
	}
	return pb.Routing_NONE, true
}

func (r *simRadio) setConfig(c *pb.Config) pb.Routing_Error {
	fd := c.ProtoReflect().WhichOneof(configOneof)
	if fd == nil {
		return pb.Routing_BAD_REQUEST
	}
	id := "config." + string(fd.Name())
	if id == "config.device_ui" || id == "config.sessionkey" {
		return pb.Routing_NONE // firmware treats these as no-ops
	}
	c = proto.Clone(c).(*pb.Config)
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
	return pb.Routing_NONE
}
