package meshtastic

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const pinnedProtobufsCommit = "da60cee584c6dc1efbb4a3809b98666505179b85"

type refFixture struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Hex         string          `json:"hex"`
	JSON        json.RawMessage `json:"json"`
	PayloadType string          `json:"payload_type"`
	PayloadJSON json.RawMessage `json:"payload_json"`
}

// newByName maps a message name (Python reports meshtastic.protobuf.X, Go
// meshtastic.X; the package name is not on the wire) to a Go message.
func newByName(t *testing.T, name string) proto.Message {
	t.Helper()
	switch name[strings.LastIndex(name, ".")+1:] {
	case "FromRadio":
		return &pb.FromRadio{}
	case "ToRadio":
		return &pb.ToRadio{}
	case "AdminMessage":
		return &pb.AdminMessage{}
	case "Telemetry":
		return &pb.Telemetry{}
	case "Position":
		return &pb.Position{}
	case "Routing":
		return &pb.Routing{}
	case "User":
		return &pb.User{}
	}
	t.Fatalf("unexpected message type %s", name)
	return nil
}

// sameJSON compares a Go message with the Python proto3 JSON mapping.
func sameJSON(t *testing.T, name string, m proto.Message, want json.RawMessage) {
	t.Helper()
	b, e := protojson.MarshalOptions{UseProtoNames: true}.Marshal(m)
	if e != nil {
		t.Fatal(e)
	}
	var g, w any
	if json.Unmarshal(b, &g) != nil || json.Unmarshal(want, &w) != nil || !reflect.DeepEqual(g, w) {
		t.Fatalf("%s: Go JSON %s\nPython JSON %s", name, b, want)
	}
}

func loadReference(t *testing.T) map[string]refFixture {
	t.Helper()
	raw, e := os.ReadFile(filepath.Join("testdata", "reference_fixtures.json"))
	if e != nil {
		t.Fatal(e)
	}
	var doc struct {
		Versions        map[string]string `json:"versions"`
		ProtobufsCommit string            `json:"protobufs_commit"`
		Fixtures        []refFixture      `json:"fixtures"`
	}
	if e = json.Unmarshal(raw, &doc); e != nil {
		t.Fatal(e)
	}
	prov, e := os.ReadFile(filepath.Join("..", "..", "..", "third_party", "meshtastic-protobufs", "PROVENANCE"))
	if e != nil || doc.ProtobufsCommit != pinnedProtobufsCommit || !bytes.Contains(prov, []byte(pinnedProtobufsCommit)) || doc.Versions["meshtastic"] != "2.7.11" {
		t.Fatalf("fixtures not generated from the pinned schema: %v %v", doc.ProtobufsCommit, doc.Versions)
	}
	out := map[string]refFixture{}
	for _, f := range doc.Fixtures {
		out[f.Name] = f
	}
	return out
}

func fixtureBytes(t *testing.T, f refFixture) []byte {
	t.Helper()
	b, e := hex.DecodeString(f.Hex)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

// TestReferenceFixtures decodes every message encoded by the official Python
// client, checks that the Go schema knows every field (no unknown fields), that
// the proto3 JSON mappings agree, and that Go re-encodes an equal message.
func TestReferenceFixtures(t *testing.T) {
	fixtures := loadReference(t)
	for _, oneof := range []protoreflect.OneofDescriptor{configOneof, moduleOneof} {
		prefix := map[protoreflect.OneofDescriptor]string{configOneof: "from_radio_config_", moduleOneof: "from_radio_module_config_"}[oneof]
		for i := 0; i < oneof.Fields().Len(); i++ {
			if _, ok := fixtures[prefix+string(oneof.Fields().Get(i).Name())]; !ok {
				t.Errorf("no reference fixture for %s%s", prefix, oneof.Fields().Get(i).Name())
			}
		}
	}
	for name, f := range fixtures {
		t.Run(name, func(t *testing.T) {
			b := fixtureBytes(t, f)
			m := newByName(t, f.Type)
			if e := proto.Unmarshal(b, m); e != nil {
				t.Fatal(e)
			}
			if hasUnknown(m.ProtoReflect()) {
				t.Fatal("Go schema does not know every field the reference client set")
			}
			sameJSON(t, name, m, f.JSON)
			out, e := marshal(m)
			if e != nil {
				t.Fatal(e)
			}
			again := m.ProtoReflect().New().Interface()
			if e = proto.Unmarshal(out, again); e != nil || !proto.Equal(m, again) || len(out) != len(b) {
				t.Fatalf("re-encoded %x differs from reference %x", out, b)
			}
			if f.PayloadType != "" {
				inner := newByName(t, f.PayloadType)
				var payload []byte
				switch x := m.(type) {
				case *pb.FromRadio:
					payload = x.GetPacket().GetDecoded().GetPayload()
				case *pb.ToRadio:
					payload = x.GetPacket().GetDecoded().GetPayload()
				}
				if e = proto.Unmarshal(payload, inner); e != nil || hasUnknown(inner.ProtoReflect()) {
					t.Fatalf("payload: %v", e)
				}
				sameJSON(t, name+" payload", inner, f.PayloadJSON)
			}
		})
	}
}

// TestReferenceFixturesThroughAPI checks MeshBridge's own decoding of the
// reference messages, field by field.
func TestReferenceFixturesThroughAPI(t *testing.T) {
	fixtures := loadReference(t)
	decode := func(name string) Update {
		t.Helper()
		u, e := Decode(fixtureBytes(t, fixtures[name]))
		if e != nil {
			t.Fatalf("%s: %v", name, e)
		}
		return u
	}
	if u := decode("from_radio_my_info"); u.Type != "local" || u.Local != simLocal {
		t.Fatalf("%+v", u)
	}
	if u := decode("from_radio_node_info"); u.Type != "node" || u.Node.ID != simPeer || u.Node.Name != "Test Node" || u.Node.Short != "TST" || *u.Node.Lat != 1 || *u.Node.Lon != 2 || *u.Node.SNR != 6.25 {
		t.Fatalf("%+v", u.Node)
	}
	for i := 0; i < configOneof.Fields().Len(); i++ {
		fd := configOneof.Fields().Get(i)
		name := "from_radio_config_" + string(fd.Name())
		u := decode(name)
		if u.ConfigSection == nil || u.ConfigSection.Kind != "radio" || u.ConfigSection.Field != uint64(fd.Number()) {
			t.Fatalf("%s: %+v", name, u.ConfigSection)
		}
		v, e := DecodeSection("config."+string(fd.Name()), rawField(fixtureBytes(t, fixtures[name]), 5), ViewOptions{})
		if e != nil || v.UnknownFields {
			t.Fatalf("%s: %v %+v", name, e, v)
		}
	}
	if u := decode("from_radio_config_display"); u.DisplayInfo == nil || *u.DisplayInfo != (DisplayInfo{ScreenOnSeconds: 60, CarouselSeconds: 30, Flip: true, Units: 1, OLED: 2, Mode: 1, Bold: true, WakeOnMotion: true}) {
		t.Fatalf("%+v", u.DisplayInfo)
	}
	if u := decode("from_radio_config_lora"); len(u.NetworkMaterial) == 0 {
		t.Fatal("LoRa network material missing")
	}
	for i := 0; i < moduleOneof.Fields().Len(); i++ {
		fd := moduleOneof.Fields().Get(i)
		name := "from_radio_module_config_" + string(fd.Name())
		if u := decode(name); u.ConfigSection == nil || u.ConfigSection.Kind != "module" || u.ConfigSection.Field != uint64(fd.Number()) {
			t.Fatalf("%s: %+v", name, u.ConfigSection)
		}
		if _, e := DecodeSection("module."+string(fd.Name()), rawField(fixtureBytes(t, fixtures[name]), 9), ViewOptions{}); e != nil {
			t.Fatalf("%s: %v", name, e)
		}
	}
	if u := decode("from_radio_channel_primary"); *u.ChannelInfo != (ChannelInfo{Index: 0, Role: 1, KeyMode: "well-known shorthand"}) {
		t.Fatalf("%+v", u.ChannelInfo)
	}
	if u := decode("from_radio_channel_secondary"); *u.ChannelInfo != (ChannelInfo{Index: 1, Role: 2, Name: "Test", KeyMode: "128-bit key", Uplink: true}) || len(u.NetworkMaterial) == 0 {
		t.Fatalf("%+v", u.ChannelInfo)
	}
	if u := decode("from_radio_packet_text"); u.Type != "text" || *u.Message != (Message{From: simPeer, To: Broadcast, ID: 0x0A0B0C0D, Channel: 1, Text: "Hello mesh ✓", Status: "received"}) || *u.Node.SNR != 5.5 {
		t.Fatalf("%+v", u.Message)
	}
	if u := decode("from_radio_packet_position"); u.Type != "node" || *u.Node.Lat != -1 || *u.Node.Lon != 3 {
		t.Fatalf("%+v", u.Node)
	}
	if u := decode("from_radio_packet_telemetry"); u.Type != "telemetry" || u.Node.Metrics.Time != 1700000100 || *u.Node.Metrics.Battery != 75 || *u.Node.Metrics.Voltage != 3.75 || *u.Node.Metrics.ChannelUtil != 12.5 || *u.Node.Metrics.AirUtil != 1.5 || *u.Node.Metrics.Uptime != 3600 {
		t.Fatalf("%+v", u.Node.Metrics)
	}
	if u := decode("from_radio_packet_routing_ack"); u.Type != "routing" || u.RequestID != 0x11223344 || u.RoutingCode != 0 || u.RoutingFrom != simPeer || u.RoutingTo != simLocal || u.RoutingChannel != 0 {
		t.Fatalf("%+v", u)
	}
	if u := decode("from_radio_packet_routing_nak"); u.Type != "routing" || u.RoutingCode != uint64(pb.Routing_ADMIN_BAD_SESSION_KEY) {
		t.Fatalf("%+v", u)
	}
	for name, want := range map[string]struct {
		section string
		id      uint32
	}{"from_radio_admin_get_config_response": {"config.lora", 0x21}, "from_radio_admin_get_module_config_response": {"module.mqtt", 0x22},
		"from_radio_admin_get_channel_response": {"channel.1", 0x23}, "from_radio_admin_get_owner_response": {"owner", 0x24}} {
		a := decode(name).AdminDisplay
		if a == nil || a.Section != want.section || a.RequestID != want.id || a.From != simLocal || a.To != simLocal || !bytes.Equal(a.Passkey, simPasskey) {
			t.Fatalf("%s: %+v", name, a)
		}
		if _, e := DecodeSection(a.Section, a.Config, ViewOptions{}); e != nil {
			t.Fatalf("%s: %v", name, e)
		}
	}
	if u := decode("from_radio_config_complete"); u.Type != "complete" || u.Nonce != 42 {
		t.Fatalf("%+v", u)
	}
	if u := decode("from_radio_rebooted"); u.Type != "reboot" {
		t.Fatalf("%+v", u)
	}
	// Requests built by MeshBridge must equal the reference client's.
	sameRequest := func(name string, got []byte, e error) {
		t.Helper()
		if e != nil {
			t.Fatalf("%s: %v", name, e)
		}
		if len(got) > 4 && got[0] == 0x94 && got[1] == 0xc3 {
			got = got[4:]
		}
		sameToRadioPayload(t, got, fixtureBytes(t, fixtures[name]))
	}
	sameRequest("to_radio_want_config", ConfigRequest(42), nil)
	sameRequest("to_radio_heartbeat", Heartbeat(), nil)
	p, e := TextRequest(Broadcast, 0x12345678, 0, "Hi")
	sameRequest("to_radio_text", p, e)
	cfg := mustMarshal(&pb.Config{PayloadVariant: &pb.Config_Display{Display: &pb.Config_DisplayConfig{ScreenOnSecs: 120, FlipScreen: true}}})
	p, e = WriteSectionRequest(simLocal, 0x11223344, "config.display", cfg, simPasskey)
	sameRequest("to_radio_admin_set_config_passkey", p, e)
	p, e = ReadSectionRequest(simLocal, 0x11223346, "config.lora")
	sameRequest("to_radio_admin_get_config", p, e)
}

// sameToRadioPayload compares two ToRadio encodings semantically, decoding an
// embedded admin payload separately so that its field order is irrelevant.
func sameToRadioPayload(t *testing.T, got, want []byte) {
	t.Helper()
	split := func(b []byte) (*pb.ToRadio, *pb.AdminMessage) {
		var m pb.ToRadio
		if e := proto.Unmarshal(b, &m); e != nil {
			t.Fatal(e)
		}
		d := m.GetPacket().GetDecoded()
		if d.GetPortnum() != pb.PortNum_ADMIN_APP {
			return &m, nil
		}
		var a pb.AdminMessage
		if e := proto.Unmarshal(d.Payload, &a); e != nil {
			t.Fatal(e)
		}
		d.Payload = nil
		return &m, &a
	}
	g, ga := split(got)
	w, wa := split(want)
	if !proto.Equal(g, w) || !proto.Equal(ga, wa) {
		t.Fatalf("got %v / %v\nwant %v / %v", g, ga, w, wa)
	}
}

// goEncoded lists the requests MeshBridge builds; scripts/meshtastic_reference_fixtures.py
// verify decodes them with the reference client (see testdata/README.md).
func goEncoded(t *testing.T) []refFixture {
	t.Helper()
	display := mustMarshal(&pb.Config{PayloadVariant: &pb.Config_Display{Display: &pb.Config_DisplayConfig{ScreenOnSecs: 120, FlipScreen: true}}})
	telemetry := mustMarshal(&pb.ModuleConfig{PayloadVariant: &pb.ModuleConfig_Telemetry{Telemetry: &pb.ModuleConfig_TelemetryConfig{DeviceUpdateInterval: 1800}}})
	channel := mustMarshal(&pb.Channel{Index: 1, Role: pb.Channel_SECONDARY, Settings: &pb.ChannelSettings{Psk: []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}, Name: "Test"}})
	owner := mustMarshal(&pb.User{LongName: "Test Node", ShortName: "TST"})
	type build struct {
		name string
		f    func() ([]byte, error)
	}
	builds := []build{
		{"go_want_config", func() ([]byte, error) { return ConfigRequest(42), nil }},
		{"go_heartbeat", func() ([]byte, error) { return Heartbeat(), nil }},
		{"go_text_broadcast", func() ([]byte, error) { return TextRequest(Broadcast, 0x12345678, 0, "Hi") }},
		{"go_text_direct", func() ([]byte, error) { return TextRequest(simPeer, 0x01020304, 2, "Grüße ✓") }},
		{"go_get_config_display", func() ([]byte, error) { return ReadSectionRequest(simLocal, 0x101, "config.display") }},
		{"go_get_module_config_mqtt", func() ([]byte, error) { return ReadSectionRequest(simLocal, 0x102, "module.mqtt") }},
		{"go_get_channel_1", func() ([]byte, error) { return ReadSectionRequest(simLocal, 0x103, "channel.1") }},
		{"go_get_owner", func() ([]byte, error) { return ReadSectionRequest(simLocal, 0x104, "owner") }},
		{"go_set_config_display_passkey", func() ([]byte, error) {
			return WriteSectionRequest(simLocal, 0x105, "config.display", display, simPasskey)
		}},
		{"go_set_module_config_telemetry", func() ([]byte, error) {
			return WriteSectionRequest(simLocal, 0x106, "module.telemetry", telemetry, simPasskey)
		}},
		{"go_set_channel_1", func() ([]byte, error) { return WriteSectionRequest(simLocal, 0x107, "channel.1", channel, simPasskey) }},
		{"go_set_owner", func() ([]byte, error) { return WriteSectionRequest(simLocal, 0x108, "owner", owner, simPasskey) }},
		{"go_begin_edit", func() ([]byte, error) { return BeginEditRequest(simLocal, 0x109, simPasskey) }},
		{"go_commit_edit", func() ([]byte, error) { return CommitEditRequest(simLocal, 0x10A, simPasskey) }},
	}
	var out []refFixture
	for _, b := range builds {
		p, e := b.f()
		if e != nil {
			t.Fatalf("%s: %v", b.name, e)
		}
		if len(p) > 4 && p[0] == 0x94 && p[1] == 0xc3 {
			if int(p[2])<<8|int(p[3]) != len(p)-4 {
				t.Fatalf("%s: bad frame header", b.name)
			}
			p = p[4:]
		}
		out = append(out, refFixture{Name: b.name, Type: "meshtastic.ToRadio", Hex: hex.EncodeToString(p)})
	}
	return out
}

// TestGoEncodedFixtures pins the bytes the Python reference client verified.
// Regenerate with MESHBRIDGE_UPDATE_FIXTURES=1 and re-run the Python verify.
func TestGoEncodedFixtures(t *testing.T) {
	type entry struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Hex  string `json:"hex"`
	}
	var doc struct {
		Note     string  `json:"note"`
		Fixtures []entry `json:"fixtures"`
	}
	doc.Note = "Generated by TestGoEncodedFixtures; verified by scripts/meshtastic_reference_fixtures.py verify"
	for _, f := range goEncoded(t) {
		doc.Fixtures = append(doc.Fixtures, entry{f.Name, f.Type, f.Hex})
	}
	want, e := json.MarshalIndent(doc, "", " ")
	if e != nil {
		t.Fatal(e)
	}
	want = append(want, '\n')
	path := filepath.Join("testdata", "go_encoded.json")
	if os.Getenv("MESHBRIDGE_UPDATE_FIXTURES") == "1" {
		if e = os.WriteFile(path, want, 0o644); e != nil {
			t.Fatal(e)
		}
	}
	got, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date (%v); regenerate and re-verify with the reference client", path, e)
	}
}
