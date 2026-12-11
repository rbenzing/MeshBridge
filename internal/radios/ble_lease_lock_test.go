package radios

import (
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/transport"
)

// Admin operations hold Entry.mu for a whole device round trip. Over a
// browser BLE lease that round trip is carried by the ble/next pump, which
// calls Entry.BLE; it must not wait for Entry.mu or the operation deadlocks.
func TestBLELeaseReachableWhileEntryLocked(t *testing.T) {
	link, err := transport.NewBLELink("meshcore")
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	e := &Entry{}
	e.ble.Store(link)
	e.mu.Lock()
	defer e.mu.Unlock()
	got := make(chan error, 1)
	go func() {
		b, err := e.BLE()
		if err == nil && b != link {
			err = errAssert("wrong link returned")
		}
		got <- err
	}()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Entry.BLE blocked on the entry lock held by an admin operation")
	}
	link.Close()
	if _, err := e.BLE(); err == nil {
		t.Fatal("closed lease still returned")
	}
}

type errAssert string

func (e errAssert) Error() string { return string(e) }
