package meshtastic

import (
	"errors"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

// DisplayEdit exposes only local, non-RF display settings. A fresh read is required.
type DisplayEdit struct {
	Local           uint32  `json:"local"`
	Revision        string  `json:"revision"`
	Confirm         bool    `json:"confirm"`
	ScreenOnSeconds *uint32 `json:"screenOnSeconds"`
	Flip            *bool   `json:"flip"`
	CarouselSeconds *uint32 `json:"carouselSeconds"`
	Bold            *bool   `json:"bold"`
	WakeOnMotion    *bool   `json:"wakeOnMotion"`
}
type DisplaySettings struct {
	Local    uint32      `json:"local"`
	Revision string      `json:"revision"`
	Display  DisplayInfo `json:"display"`
}

// AdminDisplayReply is a correlated local admin get_*_response. Config holds
// the exact reported bytes of the returned Config (and, for the generic section
// API, ModuleConfig, Channel or User) message; Section names which one. Config
// and Passkey are secrets and must never be logged or returned to clients.
type AdminDisplayReply struct {
	RequestID, From, To uint32
	Config, Passkey     []byte
	Section             string
}

// localAdminPacket wraps an AdminMessage in a correlated, ACK-requested
// MeshPacket addressed to the local node. Reads also request a response.
func localAdminPacket(local, id uint32, admin *pb.AdminMessage, read bool) ([]byte, error) {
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
		To:      local,
		Id:      id,
		WantAck: true,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{
			Portnum:      pb.PortNum_ADMIN_APP,
			Payload:      payload,
			WantResponse: read,
		}},
	})
	if e != nil {
		return nil, e
	}
	return Frame(p)
}
func ReadDisplayRequest(local, id uint32) ([]byte, error) {
	return ReadLocalConfigRequest(local, id, 5)
}
func WriteDisplayRequest(local, id uint32, config, key []byte) ([]byte, error) {
	if _, e := ValidateDisplayConfig(config); e != nil {
		return nil, e
	}
	return setConfigRequest(local, id, config, key)
}

// setConfigRequest builds AdminMessage.set_config from already validated
// Config bytes; unknown fields are carried through unchanged.
func setConfigRequest(local, id uint32, config, key []byte) ([]byte, error) {
	var c pb.Config
	if e := proto.Unmarshal(config, &c); e != nil {
		return nil, e
	}
	return localAdminPacket(local, id, &pb.AdminMessage{SessionPasskey: key, PayloadVariant: &pb.AdminMessage_SetConfig{SetConfig: &c}}, false)
}

// decodeVariantConfig strictly decodes Config bytes that must contain exactly
// the given variant and nothing else at the top level.
func decodeVariantConfig(config []byte, variant uint64) (*pb.Config, error) {
	if len(config) > MaxFrame {
		return nil, errors.New("configuration too large")
	}
	if e := validateStrict(config, configDesc); e != nil {
		return nil, e
	}
	var c pb.Config
	if e := proto.Unmarshal(config, &c); e != nil {
		return nil, e
	}
	if fd := c.ProtoReflect().WhichOneof(configOneof); fd == nil || uint64(fd.Number()) != variant || len(c.ProtoReflect().GetUnknown()) != 0 {
		return nil, errors.New("unexpected configuration variant")
	}
	return &c, nil
}

// ValidateDisplayConfig rejects ambiguous or multiple Config variants and
// returns the known display fields; unedited and unknown fields are preserved
// by EditDisplayConfig.
func ValidateDisplayConfig(config []byte) (DisplayInfo, error) {
	c, e := decodeVariantConfig(config, 5)
	if e != nil {
		return DisplayInfo{}, errors.New("expected exactly one unambiguous display config variant: " + e.Error())
	}
	return *displayInfo(c.GetDisplay()), nil
}
func EditDisplayConfig(config []byte, edit DisplayEdit) ([]byte, DisplayInfo, error) {
	d, e := ValidateDisplayConfig(config)
	if e != nil {
		return nil, d, e
	}
	if !edit.Confirm || (edit.ScreenOnSeconds == nil && edit.Flip == nil && edit.CarouselSeconds == nil && edit.Bold == nil && edit.WakeOnMotion == nil) {
		return nil, d, errors.New("explicit confirmation and display change required")
	}
	changes := map[string]any{}
	for name, v := range map[string]*uint32{"screen_on_secs": edit.ScreenOnSeconds, "auto_screen_carousel_secs": edit.CarouselSeconds} {
		if v != nil {
			changes[name] = *v
		}
	}
	for name, v := range map[string]*bool{"flip_screen": edit.Flip, "heading_bold": edit.Bold, "wake_on_tap_or_motion": edit.WakeOnMotion} {
		if v != nil {
			changes[name] = *v
		}
	}
	out, _, e := EditSection("config.display", config, changes, EditOptions{})
	if e != nil {
		return nil, d, e
	}
	d, e = ValidateDisplayConfig(out)
	return out, d, e
}
