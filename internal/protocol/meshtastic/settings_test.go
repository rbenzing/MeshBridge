package meshtastic

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Every schema leaf of every section has a rule and every rule names a leaf,
// so a schema update forces an explicit policy decision.
func TestSectionRulesCoverSchema(t *testing.T) {
	if len(Sections()) != configOneof.Fields().Len()+moduleOneof.Fields().Len()+maxChannels+1 {
		t.Fatalf("sections %d", len(Sections()))
	}
	for _, s := range sectionsOrder {
		leaves := map[string]protoreflect.FieldDescriptor{}
		walkLeaves(s.message(), "", func(p string, c []protoreflect.FieldDescriptor) { leaves[p] = c[len(c)-1] })
		for p, fd := range leaves {
			r, ok := s.rules[p]
			if !ok && s.access == AccessEditable {
				t.Errorf("%s.%s has no rule", s.id, p)
			}
			if ok && r.access == AccessEditable {
				if deprecated(fd.Options()) {
					t.Errorf("%s.%s is deprecated but editable", s.id, p)
				}
				if (fd.IsList() && r.maxItems == 0) || fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.FloatKind || fd.Kind() == protoreflect.Uint64Kind {
					t.Errorf("%s.%s editable with unsupported kind %s", s.id, p, fd.Kind())
				}
			}
			if ok && r.access != AccessEditable && r.note == "" {
				t.Errorf("%s.%s is %s without a reason", s.id, p, r.access)
			}
		}
		for p := range s.rules {
			if _, ok := leaves[p]; !ok {
				t.Errorf("%s rule %q names no schema field", s.id, p)
			}
		}
	}
}

func configBytes(t *testing.T, c *pb.Config) []byte { t.Helper(); return mustMarshal(c) }

func TestDecodeSectionRedactsSecrets(t *testing.T) {
	cfg := configBytes(t, &pb.Config{PayloadVariant: &pb.Config_Network{Network: &pb.Config_NetworkConfig{WifiEnabled: true, WifiSsid: "lab", WifiPsk: "test-password"}}})
	v, e := DecodeSection("config.network", cfg, ViewOptions{})
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(v)
	if bytes.Contains(b, []byte("test-password")) {
		t.Fatal("secret leaked")
	}
	found := false
	for _, f := range v.Fields {
		if f.Path == "wifi_psk" {
			found = f.Secret && f.Redacted && f.Set && f.Value == nil
		}
		if f.Path == "wifi_ssid" && f.Value != "lab" {
			t.Fatal(f)
		}
	}
	if !found {
		t.Fatal("wifi_psk not redacted")
	}
	v, _ = DecodeSection("config.network", cfg, ViewOptions{IncludeSecrets: true})
	if b, _ = json.Marshal(v); !bytes.Contains(b, []byte("test-password")) {
		t.Fatal("backup opt-in did not include secret")
	}
	ch := mustMarshal(&pb.Channel{Index: 2, Role: pb.Channel_SECONDARY, Settings: &pb.ChannelSettings{Psk: bytes.Repeat([]byte{7}, 32), Name: "Ops"}})
	v, e = DecodeSection("channel.2", ch, ViewOptions{})
	if b, _ = json.Marshal(v); e != nil || bytes.Contains(b, []byte("BwcH")) {
		t.Fatalf("channel psk leaked %s %v", b, e)
	}
	if _, e = DecodeSection("channel.3", ch, ViewOptions{}); e == nil {
		t.Fatal("wrong channel slot accepted")
	}
	if _, e = DecodeSection("config.display", cfg, ViewOptions{}); e == nil {
		t.Fatal("wrong variant accepted")
	}
}

func TestEditSectionPolicy(t *testing.T) {
	lora := configBytes(t, &pb.Config{PayloadVariant: &pb.Config_Lora{Lora: &pb.Config_LoRaConfig{UsePreset: true, Region: pb.Config_LoRaConfig_EU_868, HopLimit: 3, TxPower: 14}}})
	out, v, e := EditSection("config.lora", lora, map[string]any{"hop_limit": 5.0, "modem_preset": "SHORT_FAST"}, EditOptions{})
	if e != nil || v.Section != "config.lora" {
		t.Fatal(e)
	}
	var c pb.Config
	if proto.Unmarshal(out, &c) != nil || c.GetLora().HopLimit != 5 || c.GetLora().ModemPreset != pb.Config_LoRaConfig_SHORT_FAST || c.GetLora().Region != pb.Config_LoRaConfig_EU_868 || c.GetLora().TxPower != 14 {
		t.Fatalf("%v", &c)
	}
	for _, bad := range []map[string]any{
		{"hop_limit": 8},                       // schema maximum 7
		{"hop_limit": 2.5},                     // not an integer
		{"region": "LORA_24"},                  // needs SX128x hardware: refused
		{"region": "UNSET"},                    // factory state: refused
		{"region": "ITU1_2M"},                  // no row in the firmware region table
		{"tx_power": 28},                       // above the EU_868 firmware limit (27 dBm)
		{"tx_power": -1},                       // below 0
		{"override_frequency": 869.5},          // bypasses the region table: unsupported
		{"override_duty_cycle": true},          // unsupported
		{"modem_preset": "LONG_SLOW"},          // deprecated enum value
		{"modem_preset": "NARROW_FAST"},        // region specific: excluded
		{"modem_preset": 99},                   // undefined enum value
		{"use_preset": false},                  // custom modem without valid parameters
		{"ignore_incoming": []any{0}},          // 0 is not a node
		{"ignore_incoming": []any{1, 1}},       // duplicate
		{"ignore_incoming": []any{1, 2, 3, 4}}, // nanopb max_count 3
		{"ignore_incoming": []any{0xffffffff}}, // broadcast
		{"ignore_incoming": 1},                 // not a list
		{"nonexistent": true},                  // unknown path
		{"tx_enabled": "yes"},                  // wrong type
	} {
		if _, _, e := EditSection("config.lora", lora, bad, EditOptions{}); e == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	noPreset := configBytes(t, &pb.Config{PayloadVariant: &pb.Config_Lora{Lora: &pb.Config_LoRaConfig{}}})
	if _, _, e = EditSection("config.lora", noPreset, map[string]any{"modem_preset": "LONG_FAST"}, EditOptions{}); e == nil {
		t.Fatal("preset edit without use_preset accepted")
	}
	if _, _, e = EditSection("config.lora", lora, map[string]any{}, EditOptions{}); e == nil {
		t.Fatal("empty edit accepted")
	}
	for _, s := range []string{"config.device_ui", "module.tak", "module.traffic_management", "config.sessionkey"} {
		if _, _, e = EditSection(s, nil, map[string]any{"x": 1}, EditOptions{}); e == nil {
			t.Fatalf("%s edit accepted", s)
		}
	}
}

func TestEditSectionSecretsAndCrossChecks(t *testing.T) {
	ch := mustMarshal(&pb.Channel{Index: 1, Role: pb.Channel_DISABLED})
	psk := bytes.Repeat([]byte{9}, 16)
	if _, _, e := EditSection("channel.1", ch, map[string]any{"settings.psk": psk}, EditOptions{}); e == nil || !strings.Contains(e.Error(), "secret") {
		t.Fatalf("secret edit without opt-in: %v", e)
	}
	out, v, e := EditSection("channel.1", ch, map[string]any{"settings.psk": psk, "settings.name": "Ops", "role": "SECONDARY"}, EditOptions{AllowSecrets: true})
	if e != nil {
		t.Fatal(e)
	}
	if b, _ := json.Marshal(v); bytes.Contains(b, []byte("CQkJ")) {
		t.Fatal("edit view leaked psk")
	}
	var c pb.Channel
	if proto.Unmarshal(out, &c) != nil || !bytes.Equal(c.GetSettings().GetPsk(), psk) || c.GetRole() != pb.Channel_SECONDARY || c.GetIndex() != 1 {
		t.Fatal(&c)
	}
	for _, bad := range []map[string]any{
		{"settings.psk": []byte{1, 2, 3}}, // invalid length
		{"settings.psk": []byte{11}},      // shorthand index > 10
		{"settings.psk": "%%%"},           // invalid base64
		{"settings.name": "twelve-bytes"}, // 12 bytes
		{"role": "PRIMARY"},               // only slot 0 may be primary
		{"settings.id": 5},                // read-only
		{"index": 0},                      // read-only
	} {
		if _, _, e := EditSection("channel.1", ch, bad, EditOptions{AllowSecrets: true}); e == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	primary := mustMarshal(&pb.Channel{Index: 0, Role: pb.Channel_PRIMARY})
	if _, _, e = EditSection("channel.0", primary, map[string]any{"role": "SECONDARY"}, EditOptions{}); e == nil {
		t.Fatal("primary demoted")
	}
	if _, _, e = EditSection("channel.0", primary, map[string]any{"settings.psk": "AQ=="}, EditOptions{AllowSecrets: true}); e != nil {
		t.Fatal(e)
	}
	bt := configBytes(t, &pb.Config{PayloadVariant: &pb.Config_Bluetooth{Bluetooth: &pb.Config_BluetoothConfig{Enabled: true}}})
	if _, _, e = EditSection("config.bluetooth", bt, map[string]any{"mode": "FIXED_PIN"}, EditOptions{}); e == nil {
		t.Fatal("fixed pin mode without pin accepted")
	}
	if _, _, e = EditSection("config.bluetooth", bt, map[string]any{"mode": "FIXED_PIN", "fixed_pin": 123456}, EditOptions{}); e == nil {
		t.Fatal("secret pin without opt-in accepted")
	}
	if _, _, e = EditSection("config.bluetooth", bt, map[string]any{"mode": "FIXED_PIN", "fixed_pin": json.Number("123456")}, EditOptions{AllowSecrets: true}); e != nil {
		t.Fatal(e)
	}
	owner := mustMarshal(&pb.User{Id: "!12345678", LongName: "Old", ShortName: "OLD", HwModel: pb.HardwareModel_HELTEC_V3})
	for _, bad := range []map[string]any{{"long_name": "   "}, {"short_name": "FIVE5"}, {"long_name": ""}, {"is_licensed": true}, {"id": "!1"}, {"long_name": "bad\x00"}} {
		if _, _, e = EditSection("owner", owner, bad, EditOptions{}); e == nil {
			t.Errorf("owner accepted %v", bad)
		}
	}
	out, _, e = EditSection("owner", owner, map[string]any{"long_name": "Test Node", "short_name": "TN", "is_unmessagable": true}, EditOptions{})
	var u pb.User
	if e != nil || proto.Unmarshal(out, &u) != nil || u.LongName != "Test Node" || u.HwModel != pb.HardwareModel_HELTEC_V3 || u.IsUnmessagable == nil || !*u.IsUnmessagable {
		t.Fatal(e, &u)
	}
	net := configBytes(t, &pb.Config{PayloadVariant: &pb.Config_Network{Network: &pb.Config_NetworkConfig{}}})
	if _, _, e = EditSection("config.network", net, map[string]any{"wifi_enabled": true}, EditOptions{}); e == nil {
		t.Fatal("wifi without ssid accepted")
	}
	if _, _, e = EditSection("config.network", net, map[string]any{"wifi_psk": "short"}, EditOptions{AllowSecrets: true}); e == nil {
		t.Fatal("short WPA passphrase accepted")
	}
}

// appendUnknown adds unknown fields (numbers far above the schema) of each
// wire type to an encoded message.
func appendUnknown(b []byte) []byte {
	b = protowire.AppendTag(b, 900, protowire.VarintType)
	b = protowire.AppendVarint(b, 77)
	b = protowire.AppendTag(b, 901, protowire.BytesType)
	b = protowire.AppendBytes(b, []byte("future"))
	b = protowire.AppendTag(b, 902, protowire.Fixed32Type)
	return protowire.AppendFixed32(b, 0xdeadbeef)
}

// unknownOf returns the unknown fields of the message at path (a chain of
// field names) after decoding b as a container of type m.
func unknownOf(t *testing.T, m proto.Message, b []byte, path ...string) []byte {
	t.Helper()
	if e := proto.Unmarshal(b, m); e != nil {
		t.Fatal(e)
	}
	r := m.ProtoReflect()
	for _, name := range path {
		r = r.Get(r.Descriptor().Fields().ByName(protoreflect.Name(name))).Message()
	}
	return r.GetUnknown()
}

// Edits must carry unknown fields (newer firmware) through unchanged at every
// nesting level, together with every unedited field.
func TestEditPreservesUnknownFields(t *testing.T) {
	future := appendUnknown(nil)
	ipv4 := appendUnknown(mustMarshal(&pb.Config_NetworkConfig_IpV4Config{Ip: 0x0100000a}))
	network := appendUnknown(append(mustMarshal(&pb.Config_NetworkConfig{WifiSsid: "lab", WifiPsk: "test-password", NtpServer: "ntp.test"}), bytesf(nil, 8, ipv4)...))
	cfg := bytesf(nil, 4, network)
	v, e := DecodeSection("config.network", cfg, ViewOptions{})
	if e != nil || !v.UnknownFields {
		t.Fatalf("%v %+v", e, v)
	}
	out, _, e := EditSection("config.network", cfg, map[string]any{"ntp_server": "pool.test"}, EditOptions{})
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(unknownOf(t, &pb.Config{}, out, "network"), future) || !bytes.Equal(unknownOf(t, &pb.Config{}, out, "network", "ipv4_config"), future) {
		t.Fatalf("unknown fields lost: %x", out)
	}
	var c pb.Config
	if proto.Unmarshal(out, &c) != nil || c.GetNetwork().NtpServer != "pool.test" || c.GetNetwork().WifiPsk != "test-password" || c.GetNetwork().GetIpv4Config().Ip != 0x0100000a {
		t.Fatal(&c)
	}
	// Channel, owner and module config the same way.
	settings := appendUnknown(mustMarshal(&pb.ChannelSettings{Psk: []byte{1}, Name: "Old"}))
	ch := appendUnknown(append(mustMarshal(&pb.Channel{Index: 3, Role: pb.Channel_SECONDARY}), bytesf(nil, 2, settings)...))
	out, _, e = EditSection("channel.3", ch, map[string]any{"settings.name": "New"}, EditOptions{})
	if e != nil || !bytes.Equal(unknownOf(t, &pb.Channel{}, out), future) || !bytes.Equal(unknownOf(t, &pb.Channel{}, out, "settings"), future) {
		t.Fatalf("channel unknown fields lost: %v %x", e, out)
	}
	owner := appendUnknown(mustMarshal(&pb.User{LongName: "Old", ShortName: "OLD"}))
	out, _, e = EditSection("owner", owner, map[string]any{"short_name": "NEW"}, EditOptions{})
	if e != nil || !bytes.Equal(unknownOf(t, &pb.User{}, out), future) {
		t.Fatalf("owner unknown fields lost: %v", e)
	}
	mrs := appendUnknown(mustMarshal(&pb.ModuleConfig_MapReportSettings{PublishIntervalSecs: 3600}))
	mqtt := bytesf(nil, 1, appendUnknown(append(mustMarshal(&pb.ModuleConfig_MQTTConfig{Address: "mqtt.test", Password: "test-password"}), bytesf(nil, 11, mrs)...)))
	out, _, e = EditSection("module.mqtt", mqtt, map[string]any{"enabled": true}, EditOptions{})
	if e != nil || !bytes.Equal(unknownOf(t, &pb.ModuleConfig{}, out, "mqtt"), future) || !bytes.Equal(unknownOf(t, &pb.ModuleConfig{}, out, "mqtt", "map_report_settings"), future) {
		t.Fatalf("module unknown fields lost: %v", e)
	}
	// The write request carries them to the radio unchanged.
	req, e := WriteSectionRequest(simLocal, 9, "module.mqtt", out, simPasskey)
	if e != nil {
		t.Fatal(e)
	}
	var tr pb.ToRadio
	var a pb.AdminMessage
	if proto.Unmarshal(req[4:], &tr) != nil || proto.Unmarshal(tr.GetPacket().GetDecoded().GetPayload(), &a) != nil || !bytes.Equal(a.GetSetModuleConfig().GetMqtt().ProtoReflect().GetUnknown(), future) {
		t.Fatal("write request dropped unknown fields")
	}
}

func TestStrictValidation(t *testing.T) {
	for name, cfg := range map[string][]byte{
		"duplicate scalar":         bytesf(nil, 5, varf(varf(nil, 1, 1), 1, 2)),
		"two oneof members":        append(bytesf(nil, 5, nil), bytesf(nil, 6, nil)...),
		"wrong wire type":          bytesf(nil, 5, bytesf(nil, 1, nil)),
		"bool out of range":        bytesf(nil, 5, varf(nil, 5, 2)),
		"uint32 overflow":          bytesf(nil, 5, varf(nil, 1, 1<<32)),
		"negative enum":            bytesf(nil, 5, varf(nil, 6, ^uint64(0))),
		"group":                    bytesf(nil, 5, []byte{0x0b, 0x0c}),
		"truncated":                bytesf(nil, 5, []byte{0x08}),
		"duplicate nested message": append(bytesf(nil, 4, nil), bytesf(nil, 4, nil)...),
	} {
		if e := validateStrict(cfg, configDesc); e == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// Packed repeated scalars, unknown fields and negative int32 are valid.
	ok := bytesf(nil, 6, append(bytesf(nil, 103, append(protowire.AppendVarint(nil, 1), protowire.AppendVarint(nil, 2)...)), varf(nil, 10, uint64(0xffffffffffffffec))...))
	if e := validateStrict(append(ok, appendUnknown(nil)...), configDesc); e != nil {
		t.Fatal(e)
	}
}

func TestSectionRequests(t *testing.T) {
	read := func(section string) *pb.AdminMessage {
		t.Helper()
		f, e := ReadSectionRequest(simLocal, 7, section)
		if e != nil {
			t.Fatal(e)
		}
		var tr pb.ToRadio
		var a pb.AdminMessage
		if proto.Unmarshal(f[4:], &tr) != nil || proto.Unmarshal(tr.GetPacket().GetDecoded().GetPayload(), &a) != nil || !tr.GetPacket().GetDecoded().GetWantResponse() || !tr.GetPacket().GetWantAck() || tr.GetPacket().GetTo() != simLocal || tr.GetPacket().GetId() != 7 {
			t.Fatalf("%s: %v", section, &tr)
		}
		return &a
	}
	if a := read("channel.7"); a.GetGetChannelRequest() != 8 {
		t.Fatal(a)
	}
	if a := read("module.paxcounter"); a.GetGetModuleConfigRequest() != pb.AdminMessage_PAXCOUNTER_CONFIG {
		t.Fatal(a)
	}
	if a := read("config.security"); a.GetGetConfigRequest() != pb.AdminMessage_SECURITY_CONFIG {
		t.Fatal(a)
	}
	for _, s := range []string{"config.device_ui", "module.tak", "nope"} {
		if _, e := ReadSectionRequest(simLocal, 7, s); e == nil {
			t.Fatalf("%s read accepted", s)
		}
	}
	dev := configBytes(t, &pb.Config{PayloadVariant: &pb.Config_Device{Device: &pb.Config_DeviceConfig{}}})
	for _, tc := range []struct {
		section string
		payload []byte
		key     []byte
		local   uint32
	}{
		{"config.position", dev, nil, simLocal},        // wrong variant
		{"config.device", dev, []byte{1, 2}, simLocal}, // bad passkey length
		{"config.device", dev, nil, Broadcast},         // not a local identity
		{"config.sessionkey", configBytes(t, &pb.Config{PayloadVariant: &pb.Config_Sessionkey{Sessionkey: &pb.Config_SessionkeyConfig{}}}), nil, simLocal},
	} {
		if _, e := WriteSectionRequest(tc.local, 7, tc.section, tc.payload, tc.key); e == nil {
			t.Errorf("accepted %+v", tc)
		}
	}
	if _, e := BeginEditRequest(simLocal, 0, nil); e == nil {
		t.Fatal("zero request id accepted")
	}
}
