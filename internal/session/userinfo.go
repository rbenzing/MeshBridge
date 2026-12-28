package session

import (
	"context"
	"errors"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

// UserInfo is the outcome of RequestUserInfo. The radio keeps the public key
// itself; only whether the answer had one is reported.
type UserInfo struct {
	Node string `json:"node"`
	// Answered is false when node confirmed the request, and so has this
	// radio's name and key, but did not send its own.
	Answered   bool   `json:"answered"`
	Name       string `json:"name,omitempty"`
	ShortName  string `json:"shortName,omitempty"`
	HasKey     bool   `json:"hasKey"`
	DurationMS int64  `json:"durationMs"`
}

// userReply is what ends a name request: the node's user record, or the
// routing result of the request itself (user is nil).
type userReply struct {
	user *pb.User
	code pb.Routing_Error
}

// RequestUserInfo sends this radio's own name and public key to node and asks
// for the same in return, as the official clients do, over the primary
// channel. Encrypted direct messages need the key on both sides, and radios
// announce it only after a start and then every few hours.
//
// Firmware v2.7.26 answers a node only when that node has not asked within 12
// hours (every request starts them anew) and when it has not announced itself
// in about the last 10 minutes (src/modules/NodeInfoModule.cpp:45-58,
// 142-176). It takes the sender's name and key over in any case and then
// acknowledges the request instead (src/mesh/ReliableRouter.cpp:95-133).
func (m *Manager) RequestUserInfo(ctx context.Context, identity, node string) (UserInfo, error) {
	own, e := m.ownUser()
	if e != nil {
		return UserInfo{}, e
	}
	x, e := exchange(ctx, m, &m.obs.user, "name request", identity, node, func(target, id uint32) ([]byte, error) {
		return mt.UserInfoRequest(target, id, own)
	})
	if e != nil {
		return UserInfo{}, e
	}
	if c := x.reply.code; c != pb.Routing_NONE {
		return UserInfo{}, errors.New("name request failed: " + c.String())
	}
	u := x.reply.user
	return UserInfo{Node: node, Answered: u != nil, Name: u.GetLongName(), ShortName: u.GetShortName(),
		HasKey: len(u.GetPublicKey()) > 0, DurationMS: x.took.Milliseconds()}, nil
}

// userInfoLocked completes a pending name request with the node's user record
// (also when the node happens to announce itself), its acknowledgment, or a
// failure. An acknowledgment by a relay (from the local node) says nothing
// about the node.
func (m *Manager) userInfoLocked(u mt.Update) {
	p := m.obs.user.pending
	if p == nil {
		return
	}
	code := pb.Routing_Error(u.RoutingCode)
	switch {
	case u.Observed != nil && u.Observed.User != nil && u.Observed.From == p.to:
		m.obs.user.complete(userReply{user: u.Observed.User})
	case u.Type == "routing" && u.RequestID == p.id && (u.RoutingFrom == p.to || code != pb.Routing_NONE):
		m.obs.user.complete(userReply{code: code})
	}
}

// ownUser reads the radio's own user record, including its public key.
func (m *Manager) ownUser() (*pb.User, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.adminState()
	if e != nil {
		return nil, e
	}
	a, _, e := m.readSection(s, "owner", false)
	if e != nil {
		return nil, e
	}
	defer clear(a.Passkey)
	return mt.DecodeOwner(a.Config)
}
