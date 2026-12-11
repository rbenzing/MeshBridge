package session

import (
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// goodbyeWait bounds the ToRadio.disconnect write at session end.
const goodbyeWait = time.Second

// meshtasticGoodbye writes one framed ToRadio.disconnect to a Meshtastic link
// that is being closed deliberately, so the firmware closes its PhoneAPI
// client (mt.DisconnectRequest has the citations) instead of keeping a serial
// client "connected" for 15 minutes, during which it drains replies meant for
// the next client. Best effort: sent once, never retried, bounded by
// goodbyeWait (write deadline, or abandoned if the link cannot take it); a
// concurrent write holding the link longer than that skips the goodbye.
func (m *Manager) meshtasticGoodbye(l transport.Link) {
	f, e := mt.Frame(mt.DisconnectRequest())
	if e != nil {
		return
	}
	deadline := time.Now().Add(goodbyeWait)
	for !m.writeMu.TryLock() {
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	defer m.writeMu.Unlock()
	if c, ok := l.(interface{ SetWriteDeadline(time.Time) error }); ok && c.SetWriteDeadline(deadline) == nil {
		_, _ = l.Write(f)
		return
	}
	done := make(chan struct{})
	go func() { _, _ = l.Write(f); close(done) }() // unblocked by the Close that follows
	select {
	case <-done:
	case <-time.After(time.Until(deadline)):
	}
}
