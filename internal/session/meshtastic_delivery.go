package session

import (
	"fmt"
	"strings"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// Meshtastic delivery labels for outgoing direct messages, from the routing
// packets firmware v2.7.26 delivers for a want_ack send.
const (
	// StatusDestinationAck: Routing error_reason NONE from the destination
	// node itself (ReliableRouter.cpp:96-111) — delivery confirmed.
	StatusDestinationAck = "acknowledged by destination"
	// StatusImplicitAck: NONE from the local node or another relay: the
	// sender heard its packet rebroadcast (ReliableRouter.cpp:54-57). Delivery
	// to the destination is not confirmed.
	StatusImplicitAck = "relayed (implicit acknowledgment; delivery unconfirmed)"
	// statusRoutingFailed prefixes a NAK, e.g. "routing failed: MAX_RETRANSMIT".
	statusRoutingFailed = "routing failed: "
)

// routingFailure names a firmware Routing.Error code.
func routingFailure(code uint64) string {
	if name, ok := mt.RoutingErrorName(code); ok {
		return statusRoutingFailed + name
	}
	return fmt.Sprintf("%sunknown error code %d", statusRoutingFailed, code)
}

func isRoutingFailure(status string) bool {
	return strings.HasPrefix(status, statusRoutingFailed)
}

// nextDelivery returns the status after a correlated routing packet, or false
// when the packet must not change it. Rules: only a destination ACK confirms
// delivery and nothing replaces it; an implicit ACK never upgrades to
// delivered and never replaces a failure; a failure replaces a pending or
// implicit state but not a destination ACK; the first failure is kept.
func nextDelivery(current string, code uint64, fromDestination bool) (string, bool) {
	if current == StatusDestinationAck {
		return "", false
	}
	pending := current == "submitting" || current == "submitted to transport" || current == "send failed or uncertain"
	switch {
	case code == 0 && fromDestination:
		return StatusDestinationAck, pending || current == StatusImplicitAck || isRoutingFailure(current)
	case code == 0:
		return StatusImplicitAck, pending
	default:
		return routingFailure(code), pending || current == StatusImplicitAck
	}
}
