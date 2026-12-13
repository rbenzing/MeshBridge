package meshtastic

// Remote administration of another node over the mesh, from firmware
// v2.7.26.54e0d8d (commit 54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb):
//
//   - Authorisation (AdminModule.cpp:84-127): responses are always accepted;
//     a request from another node is accepted only (a) on a channel named
//     "admin" when security.admin_channel_enabled (the legacy, insecure
//     channel admin, off by default, NodeDB.cpp:698), or (b) when it arrived
//     PKI-encrypted from a sender whose public key is one of the target's
//     three security.admin_key entries; otherwise the target answers
//     NOT_AUTHORIZED or ADMIN_PUBLIC_KEY_UNAUTHORIZED. MeshBridge uses only (b).
//   - PKI encryption (Router.cpp:637-680): the local radio encrypts a packet
//     it originates with the destination's public key from its node database;
//     an unknown key fails with PKI_SEND_FAIL_PUBLIC_KEY, and a client-supplied
//     public_key that differs from the stored one fails with PKI_FAILED. The
//     request therefore pins the target key the operator confirmed.
//   - Session passkey (AdminModule.cpp:133-139, 1438-1459): every get response
//     carries the target's 8-byte session_passkey; any request other than a
//     get must echo it or the target answers ADMIN_BAD_SESSION_KEY. The target
//     renews the key on a get more than 150 s after it was made and rejects it
//     300 s after it was made, so a key from a fresh get is valid for at least
//     150 s. MeshBridge never stores it beyond one operation and never exports it.
//   - Replies: with want_response the target's AdminModule answers every
//     request itself (get response, error, or a routing ACK it generates,
//     AdminModule.cpp:558-561) before RoutingModule would
//     (Modules.cpp:124, 254; ReliableRouter.cpp:92-111), so a set is
//     acknowledged by the target only after it was handled. A routing NONE
//     from the local node is only an implicit relay ACK.

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

// RemoteTarget names a remote node and the public key the operator confirmed.
type RemoteTarget struct {
	Node      uint32 `json:"node"`
	PublicKey []byte `json:"publicKey"`
}

// Validate checks the target against the local node number.
func (t RemoteTarget) Validate(local uint32) error {
	if t.Node == 0 || t.Node == Broadcast || t.Node == local {
		return errors.New("remote target must be another node (not 0, broadcast or the local node)")
	}
	if len(t.PublicKey) != 32 || bytes.Equal(t.PublicKey, make([]byte, 32)) {
		return errors.New("remote target needs its 32-byte public key") // PKI admin: Router.cpp:661-671
	}
	return nil
}

func remoteAdminPacket(local, id uint32, t RemoteTarget, admin *pb.AdminMessage) ([]byte, error) {
	if e := t.Validate(local); e != nil {
		return nil, e
	}
	if local == 0 || local == Broadcast || id == 0 {
		return nil, errors.New("invalid local admin identity")
	}
	if len(admin.SessionPasskey) != 0 && len(admin.SessionPasskey) != 8 {
		return nil, errors.New("invalid admin session key")
	}
	payload, e := marshal(admin)
	if e != nil {
		return nil, e
	}
	p, e := toRadioPacket(&pb.MeshPacket{
		To:           t.Node,
		Id:           id,
		WantAck:      true,
		PkiEncrypted: true,
		PublicKey:    slices.Clone(t.PublicKey),
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{
			Portnum:      pb.PortNum_ADMIN_APP,
			Payload:      payload,
			WantResponse: true,
		}},
	})
	if e != nil {
		return nil, e
	}
	return Frame(p)
}

// RemoteReadSectionRequest builds a PKI admin get for a settings section of a
// remote node.
func RemoteReadSectionRequest(local, id uint32, t RemoteTarget, section string) ([]byte, error) {
	s, e := lookupSection(section)
	if e != nil {
		return nil, e
	}
	if s.access == AccessUnsupported {
		return nil, fmt.Errorf("%s is unsupported: %s", s.id, s.note)
	}
	return remoteAdminPacket(local, id, t, getMessage(s))
}

// RemoteMetadataRequest builds get_device_metadata_request (answered with the
// firmware version and a session passkey, AdminModule.cpp:292-296, 1247-1257).
func RemoteMetadataRequest(local, id uint32, t RemoteTarget) ([]byte, error) {
	return remoteAdminPacket(local, id, t, &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_GetDeviceMetadataRequest{GetDeviceMetadataRequest: true}})
}

// RemoteWriteSectionRequest builds a PKI set_* for a remote node with the
// passkey of a fresh remote read.
func RemoteWriteSectionRequest(local, id uint32, t RemoteTarget, section string, payload, passkey []byte) ([]byte, error) {
	if len(passkey) != 8 {
		return nil, errors.New("remote writes need the 8-byte session passkey of a fresh read")
	}
	a, e := setMessage(section, payload, passkey)
	if e != nil {
		return nil, e
	}
	return remoteAdminPacket(local, id, t, a)
}

// RemoteOperationRequest builds a maintenance command for a remote node.
// Only reboot is supported remotely.
func RemoteOperationRequest(local, id uint32, t RemoteTarget, op string, a OperationArgs, passkey []byte) ([]byte, error) {
	if op != OpReboot {
		return nil, fmt.Errorf("%s is not supported for remote nodes", op)
	}
	if len(passkey) != 8 {
		return nil, errors.New("remote commands need the 8-byte session passkey of a fresh read")
	}
	m, e := OperationMessage(op, local, a, passkey)
	if e != nil {
		return nil, e
	}
	return remoteAdminPacket(local, id, t, m)
}

// RemoteMetadata is the decoded DeviceMetadata of a remote node.
type RemoteMetadata struct {
	Firmware string `json:"firmware"`
	Model    string `json:"model"`
}

// DecodeMetadata decodes the DeviceMetadata bytes of a "metadata" reply.
func DecodeMetadata(b []byte) (RemoteMetadata, error) {
	if len(b) > MaxFrame {
		return RemoteMetadata{}, errors.New("metadata too large")
	}
	var md pb.DeviceMetadata
	if e := proto.Unmarshal(b, &md); e != nil {
		return RemoteMetadata{}, e
	}
	return RemoteMetadata{Firmware: md.GetFirmwareVersion(), Model: md.GetHwModel().String()}, nil
}

// StrandRisk reports whether changing these fields of a section on a remote
// node can cut it off from remote administration: radio parameters, channels
// (name, key and role decide whether the node still hears the mesh), security
// (admin keys, managed mode) and power saving (sleep cycles). The reason is
// for the operator; such changes need an explicit strand-risk acknowledgement.
func StrandRisk(section string, changed []string) (bool, string) {
	switch {
	case section == "config.lora":
		return true, "LoRa radio parameters: a mismatch with the mesh cuts the node off"
	case len(section) > 8 && section[:8] == "channel.":
		return true, "channel settings decide whether the node still hears and decrypts the mesh"
	case section == "config.security":
		return true, "security settings (admin keys, managed mode) decide who may administer the node"
	case section == "config.power":
		return true, "power settings can put the node into sleep cycles"
	case section == "config.device" && slices.Contains(changed, "role"):
		return true, "a role change installs role defaults that can change rebroadcast and sleep behaviour"
	}
	return false, ""
}

func getMessage(s *sectionDef) *pb.AdminMessage {
	a := &pb.AdminMessage{}
	switch s.kind {
	case kindConfig:
		a.PayloadVariant = &pb.AdminMessage_GetConfigRequest{GetConfigRequest: pb.AdminMessage_ConfigType(s.request)}
	case kindModule:
		a.PayloadVariant = &pb.AdminMessage_GetModuleConfigRequest{GetModuleConfigRequest: pb.AdminMessage_ModuleConfigType(s.request)}
	case kindChannel:
		a.PayloadVariant = &pb.AdminMessage_GetChannelRequest{GetChannelRequest: uint32(s.index) + 1}
	default:
		a.PayloadVariant = &pb.AdminMessage_GetOwnerRequest{GetOwnerRequest: true}
	}
	return a
}

func setMessage(section string, payload, passkey []byte) (*pb.AdminMessage, error) {
	s, e := lookupSection(section)
	if e != nil {
		return nil, e
	}
	if s.access != AccessEditable {
		return nil, fmt.Errorf("%s is %s: %s", s.id, s.access, s.note)
	}
	m, _, e := s.parse(payload)
	if e != nil {
		return nil, e
	}
	a := &pb.AdminMessage{SessionPasskey: passkey}
	switch v := m.(type) {
	case *pb.Config:
		a.PayloadVariant = &pb.AdminMessage_SetConfig{SetConfig: v}
	case *pb.ModuleConfig:
		a.PayloadVariant = &pb.AdminMessage_SetModuleConfig{SetModuleConfig: v}
	case *pb.Channel:
		a.PayloadVariant = &pb.AdminMessage_SetChannel{SetChannel: v}
	case *pb.User:
		a.PayloadVariant = &pb.AdminMessage_SetOwner{SetOwner: v}
	}
	return a, nil
}
