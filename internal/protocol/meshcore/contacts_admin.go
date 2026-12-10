package meshcore

import (
	"encoding/hex"
	"errors"
	"github.com/rbenzing/meshbridge/internal/networkproof"
	"sort"
	"time"
	"unicode/utf8"
)

// PendingContact is a received advertisement, not an authenticated user identity.
type PendingContact struct {
	Contact  Contact `json:"contact"`
	Revision string  `json:"revision"`
}
type ContactAdmin struct {
	Identity string           `json:"identity"`
	Pending  []PendingContact `json:"pending"`
	Saved    []Contact        `json:"saved"`
}
type ContactChange struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
	Revision string `json:"revision"`
	Action   string `json:"action"`
	Confirm  bool   `json:"confirm"`
}
type contactRequest struct {
	change *ContactChange
	result chan contactResult
}
type contactResult struct {
	data ContactAdmin
	err  error
}

const maxPendingContacts = 128

func (c *Client) recordAdvert(p []byte) {
	if len(p) != 148 {
		return
	}
	raw := append([]byte(nil), p...)
	raw[0] = 3
	v, e := contact(raw)
	if e != nil || v.Key == c.Snapshot().Self.Key || v.Key == hex.EncodeToString(make([]byte, 32)) || !utf8.ValidString(v.Name) {
		return
	}
	// Only known wire versions; do not reinterpret newer path encodings.
	if d := c.Snapshot().Device.Version; !knownVersion(d) {
		return
	}
	if _, ok := c.pendingContacts[v.Key]; !ok && len(c.pendingContacts) >= maxPendingContacts {
		return
	}
	c.pendingContacts[v.Key] = raw
}
func (c *Client) contactInventory() ContactAdmin {
	s := c.Snapshot()
	out := ContactAdmin{Identity: s.Self.Key, Saved: s.Contacts, Pending: []PendingContact{}}
	for k, p := range c.pendingContacts {
		v, e := contact(p)
		if e == nil {
			out.Pending = append(out.Pending, PendingContact{v, networkproof.Digest(c.channelKey, "mc-pending-contact", []byte(k), p)})
		}
	}
	sort.Slice(out.Pending, func(i, j int) bool { return out.Pending[i].Contact.Key < out.Pending[j].Contact.Key })
	return out
}
func (c *Client) ContactAdmin(change *ContactChange) (ContactAdmin, error) {
	if !c.Snapshot().Ready {
		return ContactAdmin{}, errors.New("MeshCore not synchronized")
	}
	if change != nil {
		v := *change
		change = &v
	}
	r := contactRequest{change, make(chan contactResult, 1)}
	select {
	case c.contactRequests <- r:
	case <-c.done:
		return ContactAdmin{}, errClosed
	case <-c.stop:
		return ContactAdmin{}, errClosed
	case <-time.After(2 * time.Second):
		return ContactAdmin{}, errors.New("radio busy")
	}
	select {
	case v := <-r.result:
		return v.data, v.err
	case <-c.done:
		return ContactAdmin{}, errors.New("contact operation interrupted; refresh before retry")
	case <-time.After(50 * time.Second):
		c.Close()
		return ContactAdmin{}, errors.New("contact operation uncertain; reconnect and verify")
	}
}
func (c *Client) executeContact(r contactRequest) (ContactAdmin, error, bool) {
	v := r.change
	if d := c.Snapshot().Device.Version; !knownVersion(d) {
		return ContactAdmin{}, errors.New("contact administration not validated for this protocol version"), false
	}
	if v != nil {
		k, e := hex.DecodeString(v.Key)
		if e != nil || len(k) != 32 || !v.Confirm || v.Identity == "" || v.Key == v.Identity || (v.Action != "approve" && v.Action != "dismiss" && v.Action != "remove") {
			return ContactAdmin{}, errors.New("invalid or unconfirmed contact action"), false
		}
	}
	s, e := c.freshSelf()
	if e != nil {
		return ContactAdmin{}, e, true
	}
	if v != nil && s.Key != v.Identity {
		return ContactAdmin{}, errors.New("radio identity changed"), false
	}
	if e = c.syncContacts(); e != nil {
		return ContactAdmin{}, e, true
	}
	out := c.contactInventory()
	if v == nil {
		return out, nil, false
	}
	saved := false
	for _, p := range out.Saved {
		if p.Key == v.Key {
			saved = true
		}
	}
	var cmd []byte
	switch v.Action {
	case "approve", "dismiss":
		raw, ok := c.pendingContacts[v.Key]
		if !ok || networkproof.Digest(c.channelKey, "mc-pending-contact", []byte(v.Key), raw) != v.Revision {
			return out, errors.New("advertisement changed; refresh before acting"), false
		}
		if v.Action == "dismiss" {
			delete(c.pendingContacts, v.Key)
			return c.contactInventory(), nil, false
		}
		if saved {
			return out, errors.New("contact already saved; refresh"), false
		}
		// Add only a reported advertisement. Do not grant telemetry flags or reuse a route.
		cmd = append([]byte(nil), raw[:144]...)
		cmd[0] = 9
		cmd[34] = 0
		cmd[35] = 255
		clear(cmd[36:100])
	case "remove":
		if !saved || v.Revision != "" {
			return out, errors.New("contact not saved or invalid removal"), false
		}
		k, _ := hex.DecodeString(v.Key)
		cmd = append([]byte{15}, k...)
	}
	p, e := c.exchange(cmd, 0, 1)
	if e != nil {
		return out, e, true
	}
	if p[0] != 0 {
		return out, errors.New("radio rejected contact change"), false
	}
	if e = c.syncContacts(); e != nil {
		return out, e, true
	}
	actual := c.contactInventory()
	found := false
	for _, p := range actual.Saved {
		if p.Key == v.Key {
			found = true
		}
	}
	if found != (v.Action == "approve") {
		return actual, errors.New("contact readback mismatch; refresh before retry"), false
	}
	delete(c.pendingContacts, v.Key)
	return c.contactInventory(), nil, false
}
