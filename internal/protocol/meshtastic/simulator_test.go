package meshtastic

import (
	"bytes"
	"io"
	"testing"
	"time"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

type simClient struct {
	t       *testing.T
	dev     *SimDevice
	link    io.ReadWriteCloser
	updates chan Update
	closed  chan struct{}
	id      uint32
	reboots uint32
}

func newSimClient(t *testing.T, dev *SimDevice) *simClient {
	c := &simClient{t: t, dev: dev, id: 100}
	c.connect()
	t.Cleanup(func() { c.link.Close() })
	return c
}

// connect opens the radio (waiting while it boots), requests the
// configuration and records the reported reboot count.
func (c *simClient) connect() {
	c.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		l, e := c.dev.Open()
		if e == nil {
			c.link = l
			break
		}
		if time.Now().After(deadline) {
			c.t.Fatal(e)
		}
		time.Sleep(5 * time.Millisecond)
	}
	c.updates, c.closed = make(chan Update, 256), make(chan struct{})
	go func(l io.ReadWriteCloser, updates chan Update, closed chan struct{}) {
		d := new(Decoder)
		buf := make([]byte, 1024)
		for {
			n, e := l.Read(buf)
			if e != nil {
				close(closed)
				return
			}
			d.Feed(buf[:n], func(p []byte) {
				if u, e := Decode(p); e == nil {
					updates <- u
				}
			})
		}
	}(c.link, c.updates, c.closed)
	f, _ := Frame(ConfigRequest(77))
	c.send(f, nil)
	timeout := time.After(2 * time.Second)
	for {
		select {
		case u := <-c.updates:
			if u.Type == "local" {
				c.reboots = u.RebootCount
			}
			if u.Type == "complete" {
				return
			}
		case <-timeout:
			c.t.Fatal("no sync")
		}
	}
}

func (c *simClient) send(frame []byte, e error) uint32 {
	c.t.Helper()
	if e != nil {
		c.t.Fatal(e)
	}
	if _, e = c.link.Write(frame); e != nil {
		c.t.Fatal(e)
	}
	return c.id
}

func (c *simClient) next() uint32 { c.id++; return c.id }

// await returns the first update correlated with request id.
func (c *simClient) await(id uint32) Update {
	c.t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case u := <-c.updates:
			if (u.AdminDisplay != nil && u.AdminDisplay.RequestID == id) || (u.Type == "routing" && u.RequestID == id) {
				return u
			}
		case <-c.closed:
			c.t.Fatalf("link closed before reply to %d", id)
		case <-timeout:
			c.t.Fatalf("no reply to request %d", id)
		}
	}
}

// expectReboot waits for the link to drop, reconnects and checks the count.
func (c *simClient) expectReboot() {
	c.t.Helper()
	select {
	case <-c.closed:
	case <-time.After(2 * time.Second):
		c.t.Fatal("radio did not reboot")
	}
	before := c.reboots
	c.connect()
	if c.reboots != before+1 {
		c.t.Fatalf("reboot count %d after %d", c.reboots, before)
	}
}

func (c *simClient) read(section string) *AdminDisplayReply {
	c.t.Helper()
	id := c.next()
	u := c.await(c.send(ReadSectionRequest(simLocal, id, section)))
	if a := u.AdminDisplay; a == nil || a.Section != section || a.From != simLocal || a.To != simLocal {
		c.t.Fatalf("%s: %+v", section, u)
	}
	return u.AdminDisplay
}

func (c *simClient) ack(frame []byte, e error) uint64 {
	c.t.Helper()
	u := c.await(c.send(frame, e))
	if u.Type != "routing" || u.RoutingFrom != simLocal || u.RoutingTo != simLocal {
		c.t.Fatalf("%+v", u)
	}
	return u.RoutingCode
}

func (c *simClient) write(section string, payload, key []byte) uint64 {
	c.t.Helper()
	id := c.next()
	return c.ack(WriteSectionRequest(simLocal, id, section, payload, key))
}

func (c *simClient) transaction(f func(key []byte)) {
	c.t.Helper()
	key := c.read("owner").Passkey
	id := c.next()
	if code := c.ack(BeginEditRequest(simLocal, id, key)); code != 0 {
		c.t.Fatal("begin", code)
	}
	f(key)
	id = c.next()
	if code := c.ack(CommitEditRequest(simLocal, id, key)); code != 0 {
		c.t.Fatal("commit", code)
	}
	c.expectReboot()
}

// Every readable section can be read, edited inside a transaction, committed
// (which reboots the radio, as firmware v2.7.26 does) and read back after the
// reconnect with the change and every other field intact.
func TestSimulatorSectionRoundTrip(t *testing.T) {
	c := newSimClient(t, NewSimDevice(SimOptions{}))
	edits := map[string]map[string]any{
		"config.device":                {"node_info_broadcast_secs": 7200, "buzzer_mode": "DIRECT_MSG_ONLY"},
		"config.position":              {"gps_update_interval": 300, "position_flags": 3},
		"config.power":                 {"min_wake_secs": 20},
		"config.network":               {"ntp_server": "pool.test"},
		"config.display":               {"screen_on_secs": 4294967295, "use_12h_clock": true},
		"config.lora":                  {"hop_limit": 4, "modem_preset": "MEDIUM_FAST"},
		"config.bluetooth":             {"mode": "NO_PIN"},
		"config.security":              {"debug_log_api_enabled": true},
		"module.mqtt":                  {"enabled": true, "map_report_settings.position_precision": 12},
		"module.serial":                {"echo": true},
		"module.external_notification": {"alert_bell": true},
		"module.store_forward":         {"heartbeat": true},
		"module.range_test":            {"clear_on_reboot": true},
		"module.telemetry":             {"device_update_interval": 1800},
		"module.canned_message":        {"send_bell": true},
		"module.audio":                 {"bitrate": "CODEC2_700"},
		"module.neighbor_info":         {"update_interval": 14400},
		"module.ambient_lighting":      {"red": 10},
		"module.detection_sensor":      {"name": "door"},
		"module.paxcounter":            {"wifi_threshold": -70},
		"module.statusmessage":         {"node_status": "testing"},
		"channel.0":                    {"settings.name": "Main"},
		"channel.5":                    {"role": "SECONDARY", "settings.name": "Five"},
		"owner":                        {"long_name": "Bridge Test", "short_name": "BT"},
	}
	for _, s := range Sections() {
		if s.Access == AccessUnsupported {
			continue
		}
		before := c.read(s.ID)
		if !bytes.Equal(before.Passkey, simPasskey) {
			t.Fatalf("%s: passkey not returned", s.ID)
		}
		changes, ok := edits[s.ID]
		if s.Access != AccessEditable || !ok {
			if s.Access == AccessEditable && s.ID[:8] != "channel." && s.ID != "module.remote_hardware" {
				t.Fatalf("no simulator edit for %s", s.ID)
			}
			continue
		}
		out, want, e := EditSection(s.ID, before.Config, changes, EditOptions{})
		if e != nil {
			t.Fatalf("%s: %v", s.ID, e)
		}
		c.transaction(func(key []byte) {
			if code := c.write(s.ID, out, key); code != 0 {
				t.Fatalf("%s: routing error %d", s.ID, code)
			}
		})
		got, e := DecodeSection(s.ID, c.read(s.ID).Config, ViewOptions{})
		if e != nil || len(got.Fields) != len(want.Fields) {
			t.Fatal(e)
		}
		for i := range got.Fields {
			if g, w := got.Fields[i], want.Fields[i]; !sameAny(g.Value, w.Value) {
				t.Fatalf("%s.%s read back %v, want %v", s.ID, g.Path, g.Value, w.Value)
			}
		}
	}
	if reboots, commits := c.dev.Stats(); commits != len(edits) || reboots != uint32(len(edits)) {
		t.Fatalf("reboots %d commits %d", reboots, commits)
	}
}

// sameMessage compares two section payloads semantically.
func sameMessage(section string, x, y []byte) (bool, error) {
	a, e := DecodeSection(section, x, ViewOptions{IncludeSecrets: true})
	if e != nil {
		return false, e
	}
	b, e := DecodeSection(section, y, ViewOptions{IncludeSecrets: true})
	if e != nil {
		return false, e
	}
	same, _ := SameView(a, b)
	return same, nil
}

func TestSimulatorRebootBehaviour(t *testing.T) {
	dev := NewSimDevice(SimOptions{})
	c := newSimClient(t, dev)
	display := c.read("config.display").Config
	// Outside a transaction a field in the firmware's reboot list reboots
	// the radio; heading_bold is not in the list and does not.
	bold, _, _ := EditSection("config.display", display, map[string]any{"heading_bold": true}, EditOptions{})
	if c.write("config.display", bold, nil) != 0 {
		t.Fatal("write rejected")
	}
	select {
	case <-c.closed:
		t.Fatal("non-rebooting write rebooted")
	case <-time.After(100 * time.Millisecond):
	}
	screen, _, _ := EditSection("config.display", bold, map[string]any{"screen_on_secs": 120}, EditOptions{})
	if c.write("config.display", screen, nil) != 0 {
		t.Fatal("write rejected")
	}
	c.expectReboot()
	// Inside a transaction nothing reboots until commit; a reboot before the
	// commit discards the unsaved change.
	id := c.next()
	if c.ack(BeginEditRequest(simLocal, id, nil)) != 0 {
		t.Fatal("begin")
	}
	flip, _, _ := EditSection("config.display", screen, map[string]any{"flip_screen": true}, EditOptions{})
	if c.write("config.display", flip, nil) != 0 {
		t.Fatal("write")
	}
	if ok, _ := sameMessage("config.display", c.read("config.display").Config, flip); !ok {
		t.Fatal("running configuration not updated inside the transaction")
	}
	dev.Reboot()
	c.expectReboot()
	if ok, _ := sameMessage("config.display", c.read("config.display").Config, screen); !ok {
		t.Fatal("uncommitted change survived a reboot")
	}
	// A radio that stays down after rebooting refuses connections.
	dev.SetDown(true)
	dev.Reboot()
	<-c.closed
	time.Sleep(150 * time.Millisecond)
	if _, e := dev.Open(); e == nil {
		t.Fatal("down radio accepted a connection")
	}
	dev.SetDown(false)
	c.connect()
}

func TestSimulatorPasskeyAndClamps(t *testing.T) {
	c := newSimClient(t, NewSimDevice(SimOptions{}))
	key := c.read("config.device").Passkey
	// Local requests (from = 0) are not passkey-checked by firmware.
	dev := mustMarshal(&pb.Config{PayloadVariant: &pb.Config_Device{Device: &pb.Config_DeviceConfig{NodeInfoBroadcastSecs: 60}}})
	if c.write("config.device", dev, nil) != 0 {
		t.Fatal("local write without passkey rejected")
	}
	var cfg pb.Config
	if proto.Unmarshal(c.read("config.device").Config, &cfg) != nil || cfg.GetDevice().NodeInfoBroadcastSecs != 3600 {
		t.Fatal(&cfg) // firmware raises node info interval to 3600 s
	}
	// Remote requests (from != 0) need the current session passkey.
	remote := func(passkey []byte) uint64 {
		id := c.next()
		admin := mustMarshal(&pb.AdminMessage{SessionPasskey: passkey, PayloadVariant: &pb.AdminMessage_SetOwner{SetOwner: &pb.User{LongName: "Remote"}}})
		p := mustMarshal(&pb.ToRadio{PayloadVariant: &pb.ToRadio_Packet{Packet: &pb.MeshPacket{From: simPeer, To: simLocal, Id: id, WantAck: true,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_ADMIN_APP, Payload: admin}}}}})
		f, e := Frame(p)
		return c.ack(f, e)
	}
	if code := remote(nil); code != uint64(pb.Routing_ADMIN_BAD_SESSION_KEY) {
		t.Fatalf("remote without passkey: %d", code)
	}
	if code := remote([]byte{9, 9, 9, 9, 9, 9, 9, 9}); code != uint64(pb.Routing_ADMIN_BAD_SESSION_KEY) {
		t.Fatalf("remote with wrong passkey: %d", code)
	}
	if code := remote(key); code != 0 {
		t.Fatalf("remote with passkey: %d", code)
	}
	c.expectReboot() // owner change outside a transaction reboots
	// Setting a new primary demotes the old one; channels never reboot.
	primary := mustMarshal(&pb.Channel{Index: 2, Role: pb.Channel_PRIMARY, Settings: &pb.ChannelSettings{Name: "New"}})
	if c.write("channel.2", primary, nil) != 0 {
		t.Fatal("channel write rejected")
	}
	var ch pb.Channel
	if proto.Unmarshal(c.read("channel.0").Config, &ch) != nil || ch.Role != pb.Channel_SECONDARY {
		t.Fatal(&ch)
	}
	if code := c.write("owner", mustMarshal(&pb.User{LongName: "  "}), nil); code != uint64(pb.Routing_BAD_REQUEST) {
		t.Fatalf("owner: %d", code)
	}
	// Unknown fields written back come back unchanged. This models firmware
	// newer than the pinned schema (which knows those fields); firmware built
	// from the same schema (nanopb) drops fields it does not know.
	future := appendUnknown(nil)
	mqtt := bytesf(nil, 1, appendUnknown(mustMarshal(&pb.ModuleConfig_MQTTConfig{Address: "mqtt.test"})))
	c.transaction(func(key []byte) {
		if c.write("module.mqtt", mqtt, key) != 0 {
			t.Fatal("mqtt write rejected")
		}
	})
	v, e := DecodeSection("module.mqtt", c.read("module.mqtt").Config, ViewOptions{})
	if e != nil || !v.UnknownFields || !bytes.Equal(unknownOf(t, &pb.ModuleConfig{}, c.read("module.mqtt").Config, "mqtt"), future) {
		t.Fatalf("unknown fields not round-tripped: %v %+v", e, v)
	}
	id := c.next()
	frame, e := localAdminPacket(simLocal, id, &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_GetChannelRequest{GetChannelRequest: 9}}, true)
	if code := c.ack(frame, e); code != uint64(pb.Routing_BAD_REQUEST) {
		t.Fatalf("out-of-range channel: %d", code)
	}
}

func TestFirmwareEffects(t *testing.T) {
	for _, s := range Sections() {
		_, err := FirmwareEffectOf(s.ID)
		if (s.Access == AccessEditable) != (err == nil) {
			t.Errorf("%s: effect %v", s.ID, err)
		}
		if err == nil && s.Firmware == nil {
			t.Errorf("%s: SectionInfo lacks firmware effect", s.ID)
		}
	}
	enc := func(c *pb.Config) []byte { return mustMarshal(c) }
	lora := func(l *pb.Config_LoRaConfig) []byte { return enc(&pb.Config{PayloadVariant: &pb.Config_Lora{Lora: l}}) }
	for _, tc := range []struct {
		section       string
		before, after []byte
		want          bool
	}{
		{"config.lora", lora(&pb.Config_LoRaConfig{HopLimit: 3}), lora(&pb.Config_LoRaConfig{HopLimit: 5}), false},
		{"config.lora", lora(&pb.Config_LoRaConfig{UsePreset: true}), lora(&pb.Config_LoRaConfig{UsePreset: true, ModemPreset: pb.Config_LoRaConfig_SHORT_FAST}), true},
		{"config.position", enc(&pb.Config{PayloadVariant: &pb.Config_Position{Position: &pb.Config_PositionConfig{}}}), enc(&pb.Config{PayloadVariant: &pb.Config_Position{Position: &pb.Config_PositionConfig{}}}), true},
		{"config.security", enc(&pb.Config{PayloadVariant: &pb.Config_Security{Security: &pb.Config_SecurityConfig{}}}), enc(&pb.Config{PayloadVariant: &pb.Config_Security{Security: &pb.Config_SecurityConfig{SerialEnabled: true}}}), false},
		{"channel.3", mustMarshal(&pb.Channel{Index: 3}), mustMarshal(&pb.Channel{Index: 3, Role: pb.Channel_SECONDARY}), false},
		{"owner", mustMarshal(&pb.User{LongName: "A"}), mustMarshal(&pb.User{LongName: "A"}), false},
		{"owner", mustMarshal(&pb.User{LongName: "A"}), mustMarshal(&pb.User{LongName: "B"}), true},
		{"owner", mustMarshal(&pb.User{}), mustMarshal(&pb.User{IsUnmessagable: proto.Bool(false)}), true},
	} {
		plan, err := PlanWrite(tc.section, tc.before, tc.after)
		got := plan.Reboot && plan.Strategy == "transaction"
		if err != nil || got != tc.want {
			t.Errorf("%s %x->%x: %v %v", tc.section, tc.before, tc.after, got, err)
		}
	}
	for _, s := range []string{"module.mqtt", "module.serial"} {
		if e, _ := FirmwareEffectOf(s); !e.BluetoothDropOnSet {
			t.Errorf("%s must drop Bluetooth on set", s)
		}
	}
	for _, tc := range []struct {
		section  string
		changed  []string
		strategy string
	}{
		{"channel.4", []string{"settings.name", "settings.psk", "role"}, "direct"},
		{"config.security", []string{"debug_log_api_enabled"}, "direct"},
		{"module.statusmessage", []string{"node_status"}, "direct"},
		{"config.display", []string{"heading_bold", "units"}, "direct"},
		{"config.display", []string{"heading_bold", "flip_screen"}, "transaction"},
		{"config.device", []string{"node_info_broadcast_secs"}, "direct"},
		{"config.device", []string{"role"}, "transaction"},
		{"config.lora", []string{"hop_limit", "tx_enabled"}, "direct"},
		{"config.lora", []string{"modem_preset"}, "transaction"},
		{"config.power", []string{"min_wake_secs"}, "transaction"},
		{"config.position", []string{"gps_update_interval"}, "transaction"},
		{"module.telemetry", []string{"device_update_interval"}, "transaction"},
		{"owner", []string{"long_name"}, "transaction"},
		{"owner", []string{"is_unmessagable"}, "transaction"},
	} {
		p, err := PlanChanges(tc.section, tc.changed)
		if err != nil || p.Strategy != tc.strategy || p.Reboot != (tc.strategy == "transaction") || p.Citation == "" {
			t.Errorf("%s %v: %+v %v", tc.section, tc.changed, p, err)
		}
	}
	if _, err := PlanWrite("config.device_ui", nil, nil); err == nil {
		t.Fatal("unsupported section has an effect")
	}
}
