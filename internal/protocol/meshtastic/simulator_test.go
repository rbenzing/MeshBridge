package meshtastic

import (
	"bytes"
	"io"
	"math"
	"testing"
	"time"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

type simClient struct {
	t       *testing.T
	link    io.ReadWriteCloser
	updates chan Update
	id      uint32
}

func newSimClient(t *testing.T) *simClient {
	c := &simClient{t: t, link: Simulate(), updates: make(chan Update, 64), id: 100}
	go func() {
		d := new(Decoder)
		buf := make([]byte, 1024)
		for {
			n, e := c.link.Read(buf)
			if e != nil {
				close(c.updates)
				return
			}
			d.Feed(buf[:n], func(p []byte) {
				if u, e := Decode(p); e == nil {
					c.updates <- u
				}
			})
		}
	}()
	t.Cleanup(func() { c.link.Close() })
	return c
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
		case u, ok := <-c.updates:
			if !ok {
				c.t.Fatal("link closed")
			}
			if (u.AdminDisplay != nil && u.AdminDisplay.RequestID == id) || (u.Type == "routing" && u.RequestID == id) {
				return u
			}
		case <-timeout:
			c.t.Fatalf("no reply to request %d", id)
		}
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

func (c *simClient) write(section string, payload, key []byte) uint64 {
	c.t.Helper()
	id := c.next()
	u := c.await(c.send(WriteSectionRequest(simLocal, id, section, payload, key)))
	if u.Type != "routing" || u.RoutingFrom != simLocal || u.RoutingTo != simLocal {
		c.t.Fatalf("%s: %+v", section, u)
	}
	return u.RoutingCode
}

// Every readable section can be read, edited, written with the echoed
// passkey and read back with the change and all other fields intact.
func TestSimulatorSectionRoundTrip(t *testing.T) {
	c := newSimClient(t)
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
		if s.Access != AccessEditable {
			continue
		}
		if !ok && s.Access == AccessEditable && s.ID[:8] != "channel." && s.ID != "module.remote_hardware" {
			t.Fatalf("no simulator edit for %s", s.ID)
		}
		if !ok {
			continue
		}
		out, want, e := EditSection(s.ID, before.Config, changes, EditOptions{})
		if e != nil {
			t.Fatalf("%s: %v", s.ID, e)
		}
		if code := c.write(s.ID, out, nil); code != uint64(pb.Routing_ADMIN_BAD_SESSION_KEY) {
			t.Fatalf("%s: write without passkey returned %d", s.ID, code)
		}
		if code := c.write(s.ID, out, before.Passkey); code != 0 {
			t.Fatalf("%s: routing error %d", s.ID, code)
		}
		after := c.read(s.ID)
		got, e := DecodeSection(s.ID, after.Config, ViewOptions{})
		if e != nil || len(got.Fields) != len(want.Fields) {
			t.Fatal(e)
		}
		for i := range got.Fields {
			if g, w := got.Fields[i], want.Fields[i]; !equalValue(g.Value, w.Value) {
				t.Fatalf("%s.%s read back %v, want %v", s.ID, g.Path, g.Value, w.Value)
			}
		}
	}
}

func equalValue(a, b any) bool {
	if af, ok := a.(float64); ok {
		bf, ok := b.(float64)
		return ok && math.Float64bits(af) == math.Float64bits(bf) // NaN-safe
	}
	ab, aok := a.([]byte)
	bb, bok := b.([]byte)
	if aok || bok {
		return aok && bok && bytes.Equal(ab, bb)
	}
	al, aok := a.([]any)
	bl, bok := b.([]any)
	if aok || bok {
		if !aok || !bok || len(al) != len(bl) {
			return false
		}
		for i := range al {
			if !equalValue(al[i], bl[i]) {
				return false
			}
		}
		return true
	}
	return a == b
}

func TestSimulatorFirmwareBehaviour(t *testing.T) {
	c := newSimClient(t)
	key := c.read("config.device").Passkey
	// Firmware clamps: node info interval below 3600 s and neighbor info below 14400 s.
	dev := mustMarshal(&pb.Config{PayloadVariant: &pb.Config_Device{Device: &pb.Config_DeviceConfig{NodeInfoBroadcastSecs: 60}}})
	if c.write("config.device", dev, key) != 0 {
		t.Fatal("device write rejected")
	}
	var cfg pb.Config
	if proto.Unmarshal(c.read("config.device").Config, &cfg) != nil || cfg.GetDevice().NodeInfoBroadcastSecs != 3600 {
		t.Fatal(&cfg)
	}
	// Setting a new primary demotes the old one.
	primary := mustMarshal(&pb.Channel{Index: 2, Role: pb.Channel_PRIMARY, Settings: &pb.ChannelSettings{Name: "New"}})
	if c.write("channel.2", primary, key) != 0 {
		t.Fatal("channel write rejected")
	}
	var ch pb.Channel
	if proto.Unmarshal(c.read("channel.0").Config, &ch) != nil || ch.Role != pb.Channel_SECONDARY {
		t.Fatal(&ch)
	}
	// Whitespace-only names are rejected with BAD_REQUEST.
	if code := c.write("owner", mustMarshal(&pb.User{LongName: "  "}), key); code != uint64(pb.Routing_BAD_REQUEST) {
		t.Fatalf("owner: %d", code)
	}
	// Edit transaction messages are acknowledged with the passkey only.
	for _, f := range []func(uint32, uint32, []byte) ([]byte, error){BeginEditRequest, CommitEditRequest} {
		id := c.next()
		if u := c.await(c.send(f(simLocal, id, nil))); u.RoutingCode != uint64(pb.Routing_ADMIN_BAD_SESSION_KEY) {
			t.Fatalf("%+v", u)
		}
		id = c.next()
		if u := c.await(c.send(f(simLocal, id, key))); u.RoutingCode != 0 {
			t.Fatalf("%+v", u)
		}
	}
	// Unknown fields written back come back unchanged. This models firmware
	// newer than the pinned schema (which knows those fields); firmware built
	// from the same schema (nanopb) drops fields it does not know.
	future := appendUnknown(nil)
	mqtt := bytesf(nil, 1, appendUnknown(mustMarshal(&pb.ModuleConfig_MQTTConfig{Address: "mqtt.test"})))
	if c.write("module.mqtt", mqtt, key) != 0 {
		t.Fatal("mqtt write rejected")
	}
	v, e := DecodeSection("module.mqtt", c.read("module.mqtt").Config, ViewOptions{})
	if e != nil || !v.UnknownFields || !bytes.Equal(unknownOf(t, &pb.ModuleConfig{}, c.read("module.mqtt").Config, "mqtt"), future) {
		t.Fatalf("unknown fields not round-tripped: %v %+v", e, v)
	}
	// Out-of-range channel request: BAD_REQUEST.
	id := c.next()
	frame, e := localAdminPacket(simLocal, id, &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_GetChannelRequest{GetChannelRequest: 9}}, true)
	if u := c.await(c.send(frame, e)); u.RoutingCode != uint64(pb.Routing_BAD_REQUEST) {
		t.Fatalf("%+v", u)
	}
}
