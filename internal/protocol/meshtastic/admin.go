package meshtastic

import (
	"errors"
	"fmt"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

// ReadSectionRequest builds a framed, correlated local admin get request for a
// settings section: get_config_request, get_module_config_request,
// get_channel_request (sent as slot index + 1, as the schema requires) or
// get_owner_request. The reply arrives as Update.AdminDisplay with the same
// RequestID and Section, carrying a session passkey to echo on writes.
func ReadSectionRequest(local, id uint32, section string) ([]byte, error) {
	s, e := lookupSection(section)
	if e != nil {
		return nil, e
	}
	if s.access == AccessUnsupported {
		return nil, fmt.Errorf("%s is unsupported: %s", s.id, s.note)
	}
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
	return localAdminPacket(local, id, a, true)
}

// WriteSectionRequest builds a framed set_config, set_module_config,
// set_channel or set_owner request from a section payload (normally the output
// of EditSection on a fresh read). passkey is the 8-byte session_passkey from
// that read (firmware requires it for remote admin; it is echoed locally too).
// The firmware answers with a routing ACK/NAK correlated by RequestID; verify
// with a fresh read afterwards.
func WriteSectionRequest(local, id uint32, section string, payload, passkey []byte) ([]byte, error) {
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
	return localAdminPacket(local, id, a, false)
}

// BeginEditRequest opens a firmware edit transaction: later set_* requests
// update the running configuration but saving and any reboot are deferred.
func BeginEditRequest(local, id uint32, passkey []byte) ([]byte, error) {
	return localAdminPacket(local, id, &pb.AdminMessage{SessionPasskey: passkey, PayloadVariant: &pb.AdminMessage_BeginEditSettings{BeginEditSettings: true}}, false)
}

// CommitEditRequest closes the transaction. Firmware v2.7.26 then saves all
// settings, disables Bluetooth and reboots after DEFAULT_REBOOT_SECONDS.
func CommitEditRequest(local, id uint32, passkey []byte) ([]byte, error) {
	return localAdminPacket(local, id, &pb.AdminMessage{SessionPasskey: passkey, PayloadVariant: &pb.AdminMessage_CommitEditSettings{CommitEditSettings: true}}, false)
}

// decodeAdmin returns a correlated get_*_response for a settings section, or
// nil for other admin traffic. Malformed or ambiguous settings are errors.
func decodeAdmin(payload []byte, from, to, request uint32) (*AdminDisplayReply, error) {
	if e := validateStrict(payload, adminDesc); e != nil {
		return nil, e
	}
	var a pb.AdminMessage
	if e := proto.Unmarshal(payload, &a); e != nil {
		return nil, e
	}
	if len(a.SessionPasskey) != 0 && len(a.SessionPasskey) != 8 {
		return nil, errors.New("invalid admin key")
	}
	if from == 0 || to == 0 || request == 0 || len(a.ProtoReflect().GetUnknown()) != 0 {
		return nil, nil
	}
	r := &AdminDisplayReply{RequestID: request, From: from, To: to, Passkey: append([]byte(nil), a.SessionPasskey...)}
	switch v := a.PayloadVariant.(type) {
	case *pb.AdminMessage_GetConfigResponse:
		if fd := v.GetConfigResponse.ProtoReflect().WhichOneof(configOneof); fd != nil {
			r.Section = "config." + string(fd.Name())
		}
	case *pb.AdminMessage_GetModuleConfigResponse:
		if fd := v.GetModuleConfigResponse.ProtoReflect().WhichOneof(moduleOneof); fd != nil {
			r.Section = "module." + string(fd.Name())
		}
	case *pb.AdminMessage_GetChannelResponse:
		if i := v.GetChannelResponse.GetIndex(); i >= 0 && i < maxChannels {
			r.Section = fmt.Sprintf("channel.%d", i)
		}
	case *pb.AdminMessage_GetOwnerResponse:
		r.Section = "owner"
	default:
		return nil, nil
	}
	fd := a.ProtoReflect().WhichOneof(adminDesc.Oneofs().ByName("payload_variant"))
	r.Config = append([]byte(nil), rawField(payload, fd.Number())...)
	if r.Section == "" {
		return nil, errors.New("admin response carries no known settings section")
	}
	if _, _, e := sectionByID[r.Section].parse(r.Config); e != nil {
		return nil, e
	}
	return r, nil
}

// AdminConfigVariant returns the Config oneof field number of unambiguous
// Config bytes holding exactly one known variant, or 0.
func AdminConfigVariant(config []byte) uint64 {
	if len(config) > MaxFrame || validateStrict(config, configDesc) != nil {
		return 0
	}
	var c pb.Config
	if proto.Unmarshal(config, &c) != nil || len(c.ProtoReflect().GetUnknown()) != 0 {
		return 0
	}
	if fd := c.ProtoReflect().WhichOneof(configOneof); fd != nil {
		return uint64(fd.Number())
	}
	return 0
}
