package meshtastic

import (
	"strings"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

func TestParseAndCheckFirmware(t *testing.T) {
	for in, want := range map[string]FirmwareVersion{"2.7.26.54e0d8d": {2, 7, 26}, "2.7.26": {2, 7, 26}, SimulatorFirmware: {2, 7, 26}, "2.7.15.567b8ea": {2, 7, 15}, "10.0.1-rc1": {10, 0, 1}} {
		if v, e := ParseFirmwareVersion(in); e != nil || v != want {
			t.Errorf("%s: %v %v", in, v, e)
		}
	}
	for _, bad := range []string{"", "2.7", "v2.7.26", "2.x.26", "2.7.-1", "99999.1.1"} {
		if _, e := ParseFirmwareVersion(bad); e == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if s := CheckFirmware("2.7.26.54e0d8d"); !s.InRange || s.Range.Min != "2.7.26" || s.Range.Max != "2.7.26" {
		t.Fatal(s)
	}
	for _, v := range []string{"", "2.7.25.0", "2.7.27.0", "2.8.0", "garbage"} {
		if s := CheckFirmware(v); s.InRange || !strings.Contains(s.Reason, "refused") {
			t.Errorf("%q: %+v", v, s)
		}
	}
}

// Maintenance requests are local, acknowledged (want_ack) and not
// want_response, carry exactly the documented variant and refuse invalid input.
func TestOperationRequests(t *testing.T) {
	pos := FixedPosition{LatitudeI: 515000000, LongitudeI: -1270000, Altitude: 12}
	for _, op := range Operations() {
		f, e := OperationRequest(simLocal, 77, op.ID, OperationArgs{Seconds: 7, Node: SimChatty, KeepFavorites: true, Position: &pos}, nil)
		if e != nil {
			t.Fatal(op.ID, e)
		}
		var tr pb.ToRadio
		if e = proto.Unmarshal(f[4:], &tr); e != nil {
			t.Fatal(e)
		}
		p := tr.GetPacket()
		var a pb.AdminMessage
		if p.GetTo() != simLocal || p.GetId() != 77 || !p.GetWantAck() || p.GetDecoded().GetWantResponse() || p.GetDecoded().GetPortnum() != pb.PortNum_ADMIN_APP ||
			proto.Unmarshal(p.GetDecoded().GetPayload(), &a) != nil {
			t.Fatalf("%s: %v", op.ID, p)
		}
		switch op.ID {
		case OpReboot:
			if a.GetRebootSeconds() != 7 {
				t.Fatal(&a)
			}
		case OpNodeDBReset:
			if !a.GetNodedbReset() {
				t.Fatal(&a)
			}
		case OpSetFixedPosition:
			if !PositionMatches(a.GetSetFixedPosition(), pos) {
				t.Fatal("position")
			}
		case OpRemoveNode:
			if a.GetRemoveByNodenum() != SimChatty {
				t.Fatal(&a)
			}
		}
	}
	for _, c := range []struct {
		op string
		a  OperationArgs
	}{
		{OpReboot, OperationArgs{Seconds: -1}}, {OpShutdown, OperationArgs{Seconds: 3601}},
		{OpRemoveNode, OperationArgs{}}, {OpRemoveNode, OperationArgs{Node: simLocal}}, {OpSetIgnoredNode, OperationArgs{Node: Broadcast}},
		{OpSetFixedPosition, OperationArgs{}}, {OpSetFixedPosition, OperationArgs{Position: &FixedPosition{}}},
		{OpSetFixedPosition, OperationArgs{Position: &FixedPosition{LatitudeI: 1, LongitudeI: 1800000001}}},
		{OpSetFixedPosition, OperationArgs{Position: &FixedPosition{LatitudeI: 1, Altitude: 20000}}}, {"erase-everything", OperationArgs{}},
	} {
		if _, e := OperationRequest(simLocal, 1, c.op, c.a, nil); e == nil {
			t.Errorf("%s %+v accepted", c.op, c.a)
		}
	}
	if _, e := OperationRequest(0, 1, OpReboot, OperationArgs{}, nil); e == nil {
		t.Fatal("no local node accepted")
	}
	if strings.Contains(pos.String()+pos.GoString(), "515") {
		t.Fatal("coordinates printed")
	}
}

func FuzzParseFirmwareVersion(f *testing.F) {
	for _, s := range []string{"2.7.26.54e0d8d", "2.7.26-sim", "", "1.2", "9999.9999.9999.x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, e := ParseFirmwareVersion(s)
		if e != nil {
			if CheckFirmware(s).InRange {
				t.Fatal("unparseable version in range")
			}
			return
		}
		if v.Major < 0 || v.Minor < 0 || v.Patch < 0 || CheckFirmware(s).InRange != (v == FirmwareVersion{2, 7, 26}) {
			t.Fatalf("%q → %v", s, v)
		}
	})
}

// normalizeLoRa is idempotent and never leaves values firmware would change.
func FuzzNormalizeLoRa(f *testing.F) {
	f.Add(int32(0), int32(0), true, uint32(0), uint32(0), uint32(0), uint32(0), int32(0))
	f.Add(int32(3), int32(3), false, uint32(500), uint32(7), uint32(5), uint32(2), int32(40))
	f.Fuzz(func(t *testing.T, before, region int32, preset bool, bw, sf, cr, modem uint32, tx int32) {
		b := &pb.Config_LoRaConfig{Region: pb.Config_LoRaConfig_RegionCode(before)}
		a := &pb.Config_LoRaConfig{Region: pb.Config_LoRaConfig_RegionCode(region), UsePreset: preset, Bandwidth: bw, SpreadFactor: sf, CodingRate: cr,
			ModemPreset: pb.Config_LoRaConfig_ModemPreset(modem), TxPower: tx}
		normalizeLoRa(b, a)
		again := proto.Clone(a).(*pb.Config_LoRaConfig)
		normalizeLoRa(a, again)
		if !proto.Equal(a, again) {
			t.Fatalf("not idempotent: %v → %v", a, again)
		}
		r, _ := regionOf(a.GetRegion())
		if a.CodingRate < 4 || a.CodingRate > 8 || a.SpreadFactor < 5 || a.SpreadFactor > 12 || a.TxPower == 0 ||
			(a.TxPower > int32(r.PowerLimitDBm) && r.PowerLimitDBm != 0) || (a.UsePreset && r.Code != "UNSET" && r.span() < loraBandwidth(a, r)/1000) {
			t.Fatalf("firmware would change %v", a)
		}
	})
}
