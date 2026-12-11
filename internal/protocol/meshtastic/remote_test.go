package meshtastic

import (
	"bytes"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

func remoteTestTarget() RemoteTarget {
	return RemoteTarget{Node: 0x0a0b0c0d, PublicKey: bytes.Repeat([]byte{7}, 32)}
}

func decodeToRadioAdmin(t *testing.T, f []byte) (*pb.MeshPacket, *pb.AdminMessage) {
	t.Helper()
	var tr pb.ToRadio
	if e := proto.Unmarshal(f[4:], &tr); e != nil {
		t.Fatal(e)
	}
	var a pb.AdminMessage
	if e := proto.Unmarshal(tr.GetPacket().GetDecoded().GetPayload(), &a); e != nil {
		t.Fatal(e)
	}
	return tr.GetPacket(), &a
}

// Remote requests are PKI admin packets pinned to the confirmed key, ask for
// a response (so the target's AdminModule answers) and carry the passkey.
func TestRemoteRequests(t *testing.T) {
	tg, key := remoteTestTarget(), []byte{1, 2, 3, 4, 5, 6, 7, 8}
	f, e := RemoteReadSectionRequest(simLocal, 5, tg, "config.lora")
	if e != nil {
		t.Fatal(e)
	}
	p, a := decodeToRadioAdmin(t, f)
	if p.GetTo() != tg.Node || !p.GetPkiEncrypted() || !bytes.Equal(p.GetPublicKey(), tg.PublicKey) || !p.GetWantAck() || !p.GetDecoded().GetWantResponse() ||
		p.GetChannel() != 0 || a.GetGetConfigRequest() != pb.AdminMessage_LORA_CONFIG || len(a.GetSessionPasskey()) != 0 {
		t.Fatal(p, a)
	}
	payload := mustMarshal(&pb.Config{PayloadVariant: &pb.Config_Display{Display: &pb.Config_DisplayConfig{HeadingBold: true}}})
	f, e = RemoteWriteSectionRequest(simLocal, 6, tg, "config.display", payload, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, a = decodeToRadioAdmin(t, f); !a.GetSetConfig().GetDisplay().GetHeadingBold() || !bytes.Equal(a.GetSessionPasskey(), key) {
		t.Fatal(a)
	}
	f, e = RemoteOperationRequest(simLocal, 7, tg, OpReboot, OperationArgs{Seconds: 7}, key)
	if _, a = decodeToRadioAdmin(t, f); e != nil || a.GetRebootSeconds() != 7 {
		t.Fatal(a, e)
	}
	if f, e = RemoteMetadataRequest(simLocal, 8, tg); e != nil {
		t.Fatal(e)
	} else if _, a = decodeToRadioAdmin(t, f); !a.GetGetDeviceMetadataRequest() {
		t.Fatal(a)
	}
	for name, fn := range map[string]func() error{
		"no passkey": func() error {
			_, e := RemoteWriteSectionRequest(simLocal, 6, tg, "config.display", payload, nil)
			return e
		},
		"factory remotely": func() error {
			_, e := RemoteOperationRequest(simLocal, 7, tg, OpFactoryResetDevice, OperationArgs{}, key)
			return e
		},
		"short key": func() error {
			_, e := RemoteMetadataRequest(simLocal, 8, RemoteTarget{Node: 2, PublicKey: []byte{1}})
			return e
		},
		"zero key": func() error {
			_, e := RemoteMetadataRequest(simLocal, 8, RemoteTarget{Node: 2, PublicKey: make([]byte, 32)})
			return e
		},
		"self": func() error {
			_, e := RemoteMetadataRequest(simLocal, 8, RemoteTarget{Node: simLocal, PublicKey: tg.PublicKey})
			return e
		},
		"broadcast": func() error {
			_, e := RemoteMetadataRequest(simLocal, 8, RemoteTarget{Node: Broadcast, PublicKey: tg.PublicKey})
			return e
		},
		"unsupported": func() error { _, e := RemoteReadSectionRequest(simLocal, 5, tg, "module.tak"); return e },
	} {
		if fn() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestRemoteRepliesAndStrandRisk(t *testing.T) {
	md := &pb.AdminMessage{SessionPasskey: []byte{1, 2, 3, 4, 5, 6, 7, 8}, PayloadVariant: &pb.AdminMessage_GetDeviceMetadataResponse{
		GetDeviceMetadataResponse: &pb.DeviceMetadata{FirmwareVersion: "2.7.26.54e0d8d", HwModel: pb.HardwareModel_HELTEC_V3}}}
	r, e := decodeAdmin(mustMarshal(md), 0x0a0b0c0d, simLocal, 9)
	if e != nil || r == nil || r.Section != MetadataSection || r.From != 0x0a0b0c0d {
		t.Fatal(r, e)
	}
	if m, e := DecodeMetadata(r.Config); e != nil || m.Firmware != "2.7.26.54e0d8d" || m.Model != "HELTEC_V3" {
		t.Fatal(m, e)
	}
	for _, c := range []struct {
		section string
		changed []string
		risk    bool
	}{
		{"config.lora", []string{"hop_limit"}, true}, {"channel.3", []string{"settings.name"}, true}, {"config.security", nil, true},
		{"config.power", []string{"min_wake_secs"}, true}, {"config.device", []string{"role"}, true}, {"config.device", []string{"tzdef"}, false},
		{"config.display", []string{"heading_bold"}, false}, {"owner", []string{"long_name"}, false}, {"module.telemetry", nil, false},
	} {
		if risk, why := StrandRisk(c.section, c.changed); risk != c.risk || risk == (why == "") {
			t.Errorf("%s %v: %v %q", c.section, c.changed, risk, why)
		}
	}
}

func FuzzDecodeMetadata(f *testing.F) {
	f.Add(mustMarshal(&pb.DeviceMetadata{FirmwareVersion: "2.7.26.54e0d8d"}))
	f.Add([]byte{0x0a, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		m, e := DecodeMetadata(b)
		if e == nil && len(b) > MaxFrame {
			t.Fatal("oversized metadata accepted")
		}
		_ = CheckFirmware(m.Firmware)
		if len(b) < 128 { // the same bytes as get_device_metadata_response (field 13) of a remote reply
			_, _ = decodeAdmin(append([]byte{0x6a, byte(len(b))}, b...), 0x0a0b0c0d, simLocal, 3)
		}
	})
}
