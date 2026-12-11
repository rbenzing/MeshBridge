package meshtastic

// A simulated remote node that answers PKI admin requests relayed by the
// simulated local radio, modelled on firmware v2.7.26 (remote.go has the
// citations): admin-key authorisation, the session passkey lifetime, the
// local router's public-key checks and AdminModule's replies to requests with
// want_response. Radio propagation, encryption and relaying are not modelled.

import (
	"bytes"
	"time"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

// SimRemote configures a simulated remote node (AddRemote).
type SimRemote struct {
	Node      uint32
	PublicKey []byte
	// AdminKeys are the remote's security.admin_key entries; the local radio
	// may administer it when its public key is listed.
	AdminKeys [][]byte
	// Firmware is the remote's DeviceMetadata.firmware_version (default SimulatorFirmware).
	Firmware string
	// PasskeyLifetime is how long a session passkey stays valid (default
	// 300 s; renewed on a get after half of it, AdminModule.cpp:1438-1459).
	PasskeyLifetime time.Duration
	// PasskeyExpired models a write arriving after the passkey's lifetime:
	// every non-get request finds its passkey expired.
	PasskeyExpired bool
	// Silent: requests get no reply at all (out of range, lost both ways).
	Silent bool
	// DropSets: gets are answered, but anything else is lost on the way (not
	// applied, no reply).
	DropSets bool

	radio     *simRadio
	passkey   []byte
	passkeyAt time.Time
	reboots   int
}

// AddRemote adds a remote node to the simulated node database (with its
// public key) and lets it answer remote admin.
func (d *SimDevice) AddRemote(r *SimRemote) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.Firmware == "" {
		r.Firmware = SimulatorFirmware
	}
	if r.PasskeyLifetime == 0 {
		r.PasskeyLifetime = 300 * time.Second
	}
	r.radio = newSimRadio()
	r.radio.owner = &pb.User{Id: "!" + hex8(r.Node), LongName: "Remote node", ShortName: "RMT", HwModel: pb.HardwareModel_HELTEC_V3, PublicKey: r.PublicKey}
	if d.remote == nil {
		d.remote = map[uint32]*SimRemote{}
	}
	d.remote[r.Node] = r
	d.nodes = append(d.nodes, &pb.NodeInfo{Num: r.Node, User: proto.Clone(r.radio.owner).(*pb.User), HopsAway: proto.Uint32(1)})
}

// RemoteStats reports the remote node's restarts and a copy of its section payload.
func (d *SimDevice) RemoteStats(node uint32, section string) (reboots int, payload []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := d.remote[node]
	if r == nil {
		return 0, nil
	}
	return r.reboots, r.radio.payload(section)
}

// SetRemoteSilent makes the remote node stop (or resume) answering.
func (d *SimDevice) SetRemoteSilent(node uint32, silent bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r := d.remote[node]; r != nil {
		r.Silent = silent
	}
}

func hex8(n uint32) string {
	const digits = "0123456789abcdef"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = digits[n&0xf]
		n >>= 4
	}
	return string(b)
}

// remoteAdmin handles an admin packet addressed to a remote node; d.mu is held.
func (d *SimDevice) remoteAdmin(r *SimRemote, pkt *pb.MeshPacket, send func(*pb.FromRadio)) {
	local := d.opts.NodeNum
	route := func(from uint32, code pb.Routing_Error) {
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: from, To: local, Priority: pb.MeshPacket_ACK,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_ROUTING_APP, RequestId: pkt.GetId(),
				Payload: mustMarshal(&pb.Routing{Variant: &pb.Routing_ErrorReason{ErrorReason: code}})}}}}})
	}
	// Local router (Router.cpp:637-680): PKI needs the stored key; a
	// client-supplied key must match it.
	if pkt.GetPkiEncrypted() && len(pkt.GetPublicKey()) == 32 && !bytes.Equal(pkt.GetPublicKey(), r.PublicKey) {
		route(local, pb.Routing_PKI_FAILED)
		return
	}
	if r.Silent {
		return
	}
	var a pb.AdminMessage
	if proto.Unmarshal(pkt.GetDecoded().GetPayload(), &a) != nil || !pkt.GetDecoded().GetWantResponse() {
		return
	}
	// Remote AdminModule authorisation (AdminModule.cpp:91-127).
	if !pkt.GetPkiEncrypted() {
		route(r.Node, pb.Routing_NOT_AUTHORIZED)
		return
	}
	authorised := false
	for _, k := range r.AdminKeys {
		authorised = authorised || bytes.Equal(k, d.radio.owner.GetPublicKey())
	}
	if !authorised {
		route(r.Node, pb.Routing_ADMIN_PUBLIC_KEY_UNAUTHORIZED)
		return
	}
	reply := func(resp *pb.AdminMessage) {
		now := time.Now()
		if r.passkey == nil || now.Sub(r.passkeyAt) > r.PasskeyLifetime/2 {
			r.passkey, r.passkeyAt = []byte{byte(r.Node), 9, 8, 7, 6, 5, 4, byte(r.reboots)}, now
		}
		resp.SessionPasskey = append([]byte(nil), r.passkey...)
		send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: r.Node, To: local, PkiEncrypted: true,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_ADMIN_APP, RequestId: pkt.GetId(), Payload: mustMarshal(resp)}}}}})
	}
	if _, ok := a.PayloadVariant.(*pb.AdminMessage_GetDeviceMetadataRequest); ok {
		reply(&pb.AdminMessage{PayloadVariant: &pb.AdminMessage_GetDeviceMetadataResponse{GetDeviceMetadataResponse: &pb.DeviceMetadata{
			FirmwareVersion: r.Firmware, HwModel: pb.HardwareModel_HELTEC_V3}}})
		return
	}
	if resp := r.radio.get(&a, true); resp != nil {
		reply(resp)
		return
	}
	if r.DropSets {
		return
	}
	// Anything but a get needs a valid passkey (AdminModule.cpp:133-139, 1453-1459).
	if r.passkey == nil || r.PasskeyExpired || time.Since(r.passkeyAt) >= r.PasskeyLifetime || !bytes.Equal(a.SessionPasskey, r.passkey) {
		route(r.Node, pb.Routing_ADMIN_BAD_SESSION_KEY)
		return
	}
	if _, ok := a.PayloadVariant.(*pb.AdminMessage_RebootSeconds); ok {
		r.restart()
		route(r.Node, pb.Routing_NONE)
		return
	}
	section, before, code := r.radio.apply(&a)
	if code == pb.Routing_NONE && section != "" {
		if plan, err := PlanWrite(section, before, r.radio.payload(section)); err == nil && plan.Reboot {
			r.restart() // saved first, then restarted (AdminModule.cpp:1364-1374)
		}
	}
	route(r.Node, code) // AdminModule's own ACK for want_response (AdminModule.cpp:558-561)
}

// restart models a remote reboot: a new session passkey and the boot-time
// LoRa normalisation (the restart itself is not observable remotely).
func (r *SimRemote) restart() {
	r.reboots++
	r.passkey = nil
	if l := r.radio.configs["config.lora"].GetLora(); l != nil {
		normalizeLoRa(l, l)
	}
}
