package meshtastic

import (
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

func TestUserInfoRequest(t *testing.T) {
	own := &pb.User{Id: "!12345678", LongName: "Me", ShortName: "ME", Macaddr: []byte{1, 2, 3, 4, 5, 6}, PublicKey: SimPublicKey(1, 0)}
	sent := func(u *pb.User) (*pb.MeshPacket, *pb.User) {
		t.Helper()
		b, e := UserInfoRequest(simPeer, 7, u)
		if e != nil {
			t.Fatal(e)
		}
		var to pb.ToRadio
		var got pb.User
		if e = proto.Unmarshal(b, &to); e != nil {
			t.Fatal(e)
		}
		if e = proto.Unmarshal(to.GetPacket().GetDecoded().GetPayload(), &got); e != nil {
			t.Fatal(e)
		}
		return to.GetPacket(), &got
	}
	p, got := sent(own)
	if d := p.GetDecoded(); p.GetTo() != simPeer || p.GetId() != 7 || d.GetPortnum() != pb.PortNum_NODEINFO_APP || !d.GetWantResponse() || !p.GetWantAck() {
		t.Fatal(p)
	}
	if got.GetLongName() != "Me" || string(got.GetPublicKey()) != string(own.PublicKey) || got.Macaddr != nil {
		t.Fatal(got)
	}
	own.IsLicensed = true
	if _, got = sent(own); got.PublicKey != nil {
		t.Fatal("a licensed operator's key was sent")
	}
	if own.PublicKey == nil || own.Macaddr == nil {
		t.Fatal("the caller's record was changed")
	}
	for name, f := range map[string]func() ([]byte, error){
		"broadcast": func() ([]byte, error) { return UserInfoRequest(Broadcast, 7, own) },
		"no id":     func() ([]byte, error) { return UserInfoRequest(simPeer, 0, own) },
		"no name":   func() ([]byte, error) { return UserInfoRequest(simPeer, 7, &pb.User{}) },
	} {
		if _, e := f(); e == nil {
			t.Error(name, "accepted")
		}
	}
}
