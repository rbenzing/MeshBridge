package meshcore

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestChannelLifecycle(t *testing.T) {
	c := Start(Simulate())
	defer c.Close()
	deadline := time.Now().Add(3 * time.Second)
	for !c.Snapshot().Ready && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond * 5)
	}
	v, e := c.Channel(1)
	if e != nil || v.Name != "" {
		t.Fatal(v, e)
	}
	change := ChannelChange{Index: 1, Name: "Private", Secret: strings.Repeat("ab", 16), Confirm: true, Revision: v.Revision}
	v, e = c.SetChannel(change)
	if e != nil || v.Name != "Private" || !v.KeyConfigured {
		t.Fatal(v, e)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), change.Secret) {
		t.Fatal("key exposed")
	}
	if _, e = c.SetChannel(change); e == nil {
		t.Fatal("stale name accepted")
	}
	change.ExpectedName = "Private"
	change.Revision = v.Revision
	old := v.Revision
	change.Secret = strings.Repeat("cd", 16)
	v, e = c.SetChannel(change)
	if e != nil || v.Revision == old {
		t.Fatal("same-name key change not detected", e)
	}
	if _, e = c.SetChannel(change); e == nil {
		t.Fatal("stale key revision accepted")
	}
	change.Revision = v.Revision
	change.Secret = strings.Repeat("00", 16)
	if _, e = c.SetChannel(change); e == nil {
		t.Fatal("zero key accepted")
	}
	v, e = c.SetChannel(ChannelChange{Index: 1, ExpectedName: "Private", Revision: v.Revision, Confirm: true, Delete: true})
	if e != nil || v.Name != "" || v.KeyConfigured {
		t.Fatal(v, e)
	}
	if _, e = c.Channel(4); e == nil {
		t.Fatal("out of range accepted")
	}
}
func TestChannelWire(t *testing.T) {
	p, e := channelCommand(ChannelChange{Index: 2, Name: "A", Secret: strings.Repeat("12", 16), Confirm: true}, 4)
	if e != nil || len(p) != 50 || p[0] != 32 || p[1] != 2 || p[2] != 65 || p[34] != 18 {
		t.Fatal(p, e)
	}
	p[0] = 18
	if _, e = decodeChannel(p, 3); e == nil {
		t.Fatal("wrong slot accepted")
	}
	if _, e = decodeChannel(p[:49], 2); e == nil {
		t.Fatal("short response accepted")
	}
}

func TestChannelBackupIdentityAndExactSecret(t *testing.T) {
	c := Start(Simulate())
	defer c.Close()
	deadline := time.Now().Add(3 * time.Second)
	for !c.Snapshot().Ready && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	identity := c.Snapshot().Self.Key
	if identity == "" {
		t.Fatal("not synchronized")
	}
	v, key, e := c.ReadChannelForBackup(0, identity)
	if e != nil || !v.KeyConfigured || v.Name != "Public" {
		t.Fatal(v, e)
	}
	for _, b := range key {
		if b != 0x11 {
			t.Fatal("incorrect raw key")
		}
	}
	if _, key, e = c.ReadChannelForBackup(0, "different"); e == nil || key != ([16]byte{}) {
		t.Fatal("wrong radio accepted")
	}
	if _, e = c.SetChannel(ChannelChange{Index: 0, Delete: true, Confirm: true, ExpectedName: v.Name, Revision: v.Revision, ExpectedIdentity: identity}); e == nil {
		t.Fatal("primary deletion accepted")
	}
	if _, e = c.SetChannel(ChannelChange{Index: 0, Name: v.Name, Secret: strings.Repeat("ab", 16), Confirm: true, ExpectedName: v.Name, Revision: v.Revision, ExpectedIdentity: "different"}); e == nil {
		t.Fatal("wrong radio write accepted")
	}
	_, after, e := c.ReadChannelForBackup(0, identity)
	if e != nil {
		t.Fatal(e)
	}
	for _, b := range after {
		if b != 0x11 {
			t.Fatal("wrong radio write changed key")
		}
	}
}
