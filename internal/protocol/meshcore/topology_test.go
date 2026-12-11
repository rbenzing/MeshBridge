package meshcore

import (
	"encoding/hex"
	"sync"
	"testing"
	"time"
)

func TestParseRxLog(t *testing.T) {
	direct := append([]byte{0x88, 29, 0xbc}, simAdvertPacket(0x22, nil)...)
	r, ok := parseRxLog(direct)
	if !ok || r.SNR != 7.25 || r.RSSI != -68 || r.Advert != hex.EncodeToString(simKey(0x22)) {
		t.Fatal(r, ok)
	}
	relayed := append([]byte{0x88, 12, 0x9b}, simAdvertPacket(0x33, []byte{0xab, 0xcd})...)
	if r, ok = parseRxLog(relayed); !ok || r.Advert != "" || r.RSSI != -101 {
		t.Fatal("relayed advert attributed:", r)
	}
	// Transport codes (route type 0 and 3) shift the path length byte by four.
	transport := append([]byte{0x88, 4, 0x9b, 0 | 4<<2, 1, 2, 3, 4, 0}, simKey(0x44)...)
	if r, _ = parseRxLog(transport); r.Advert != hex.EncodeToString(simKey(0x44)) {
		t.Fatal("transport-coded advert:", r)
	}
	// A text message (payload type 2) heard directly is not an identified node.
	if r, _ = parseRxLog(append([]byte{0x88, 4, 0x9b, 1 | 2<<2, 0}, simKey(0x44)...)); r.Advert != "" {
		t.Fatal(r)
	}
	for _, bad := range [][]byte{nil, {0x88}, {0x88, 1, 2}, {0x89, 1, 2, 3}} {
		if _, ok = parseRxLog(bad); ok {
			t.Fatal("accepted", bad)
		}
	}
	// Reserved hash size, overlong path and a truncated key are never attributed.
	for _, raw := range [][]byte{{1 | 4<<2, 0xC0}, {1 | 4<<2, 0x7f}, append([]byte{1 | 4<<2, 0}, simKey(0x44)[:31]...)} {
		if r, _ = parseRxLog(append([]byte{0x88, 1, 2}, raw...)); r.Advert != "" {
			t.Fatal("attributed", raw)
		}
	}
}

func FuzzParseRxLog(f *testing.F) {
	f.Add(append([]byte{0x88, 29, 0xbc}, simAdvertPacket(0x22, nil)...))
	f.Add(append([]byte{0x88, 12, 0x9b}, simAdvertPacket(0x33, []byte{0xab, 0xcd})...))
	f.Fuzz(func(t *testing.T, p []byte) {
		r, ok := parseRxLog(p)
		if ok && r.Advert != "" && len(r.Advert) != 64 {
			t.Fatal(r.Advert)
		}
	})
}

// The simulator's contact sync and LOG_RX_DATA pushes reach the topology
// callback; telemetry pushes are attributed only to a unique contact prefix.
func TestTopologyEvents(t *testing.T) {
	var mu sync.Mutex
	var events []TopologyEvent
	_, l := newSimWith(pinnedVersion, true, true)
	c := StartObservedWithTopology(l, [32]byte{}, nil, func(ev TopologyEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	defer c.Close()
	deadline := time.Now().Add(5 * time.Second)
	for !c.Snapshot().Ready {
		if time.Now().After(deadline) {
			t.Fatal("not ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	var contacts, direct int
	for _, ev := range events {
		if ev.Contacts != nil {
			contacts++
			if ev.Version != pinnedVersion || ev.Self.Key == "" || len(ev.Contacts) != len(c.Snapshot().Contacts) {
				t.Fatal("contact event:", ev.Version, len(ev.Contacts))
			}
			for _, v := range ev.Contacts {
				if v.Name == "Sim repeater" && (v.Lon == nil || *v.Lon != 179.9 || v.LastAdvert == 0 || v.OutPath[:2] != "ab") {
					t.Fatal("repeater contact:", v)
				}
			}
		}
		if ev.RxLog != nil && ev.RxLog.Advert == hex.EncodeToString(simKey(simPeerByte)) {
			direct++
		}
	}
	mu.Unlock()
	if contacts == 0 || direct == 0 {
		t.Fatal("events:", contacts, direct)
	}
	// Telemetry push: unique prefix attributed, unknown prefix dropped.
	mu.Lock()
	events = nil
	mu.Unlock()
	c.emitTopology(append([]byte{pushTelemetryResponse, 0}, append(simKey(simRepeaterByte)[:6], 1, 116, 0x01, 0x92)...))
	c.emitTopology(append([]byte{pushTelemetryResponse, 0}, append(make([]byte, 6), 1, 116, 0x01, 0x92)...))
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 || events[0].Telemetry.Key != hex.EncodeToString(simKey(simRepeaterByte)) || events[0].Telemetry.Data.Records[0].Values[0] != 4.02 {
		t.Fatal(events)
	}
}
