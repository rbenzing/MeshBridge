package meshtastic

// Device maintenance commands: reboot, shutdown, factory resets, node
// database maintenance and the fixed position. Firmware behaviour is from
// firmware v2.7.26.54e0d8d (commit 54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb);
// citations are file:line in that revision.
//
// Acknowledgement: AdminModule runs before RoutingModule
// (src/modules/Modules.cpp:124, 254), and a command without want_response is
// acknowledged by ReliableRouter::sniffReceived with a routing ACK
// (src/mesh/ReliableRouter.cpp:92-111). Commands that call disableBluetooth()
// before returning (factory resets, node database reset) therefore lose that
// ACK over Bluetooth; verification after the restart decides.

import (
	"errors"
	"fmt"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

// Risk classifies an administrative operation for operator approval.
type Risk string

const (
	// RiskRead changes nothing.
	RiskRead Risk = "read"
	// RiskWrite changes settings or the node database; the radio keeps running.
	RiskWrite Risk = "write"
	// RiskDisruptive interrupts the radio (reboot, shutdown) without losing data.
	RiskDisruptive Risk = "disruptive"
	// RiskDestructive erases configuration, keys or the node database.
	RiskDestructive Risk = "destructive"
)

// Operation identifiers.
const (
	OpReboot              = "reboot"
	OpShutdown            = "shutdown"
	OpFactoryResetConfig  = "factory-reset-config"
	OpFactoryResetDevice  = "factory-reset-device"
	OpNodeDBReset         = "nodedb-reset"
	OpRemoveNode          = "remove-node"
	OpSetFavoriteNode     = "set-favorite-node"
	OpRemoveFavoriteNode  = "remove-favorite-node"
	OpSetIgnoredNode      = "set-ignored-node"
	OpRemoveIgnoredNode   = "remove-ignored-node"
	OpSetFixedPosition    = "set-fixed-position"
	OpRemoveFixedPosition = "remove-fixed-position"
)

// OperationInfo describes a maintenance operation and what the session does
// around it. It is the capability record the integrator exposes.
type OperationInfo struct {
	ID      string `json:"id"`
	Variant string `json:"variant"` // AdminMessage payload_variant field
	Risk    Risk   `json:"risk"`
	// Reboots: firmware restarts the radio; the session waits for the reboot
	// (higher MyNodeInfo.reboot_count) and verifies afterwards.
	Reboots bool `json:"reboots"`
	// BluetoothOff: firmware disables Bluetooth before acknowledging.
	BluetoothOff bool `json:"bluetoothOff,omitempty"`
	// EndsSession: the radio stops answering; the session disconnects and
	// must not be reconnected automatically.
	EndsSession bool `json:"endsSession,omitempty"`
	// NewDevice: the radio comes back in factory state and is treated as a new
	// device (identity may change, network proof invalidated, nothing is
	// written automatically).
	NewDevice bool `json:"newDevice,omitempty"`
	// InvalidatesNetwork: network proofs are discarded before the command is sent.
	InvalidatesNetwork bool   `json:"invalidatesNetwork,omitempty"`
	Effect             string `json:"effect"`
	Verification       string `json:"verification"`
	Citation           string `json:"-"` // firmware source reference; never sent to the UI
}

var operations = []OperationInfo{
	{ID: OpReboot, Variant: "reboot_seconds", Risk: RiskDisruptive, Reboots: true,
		Effect:       "restarts the radio after the given delay (MeshBridge sends DEFAULT_REBOOT_SECONDS = 7); a negative value would cancel a pending restart and is never sent",
		Verification: "the radio reconnects with a higher reboot count and the same node number, and synchronises",
		Citation:     "AdminModule.cpp:233-236, 1356-1362; Power.cpp:748-753"},
	{ID: OpShutdown, Variant: "shutdown_seconds", Risk: RiskDisruptive, EndsSession: true,
		Effect:       "powers the radio down after the given delay (MeshBridge sends 7 s so the acknowledgement can be delivered): nodeDB saved, deep sleep without wake-up; it stays off until it is power-cycled or its button is pressed",
		Verification: "routing acknowledgement only; a powered-off radio cannot be read back. The session disconnects and must not be reconnected automatically",
		Citation:     "AdminModule.cpp:286-291; Power.cpp:755-758, 795-833"},
	{ID: OpFactoryResetConfig, Variant: "factory_reset_config", Risk: RiskDestructive, Reboots: true, BluetoothOff: true, NewDevice: true, InvalidatesNetwork: true,
		Effect:       "erases /prefs (configuration, module configuration, channels, owner, node database) and restores defaults; keeps the PKI private key and Bluetooth bonds; region becomes UNSET so the radio stops transmitting until a region is set; restarts after 7 s",
		Verification: "the radio comes back (reboot count changed) and reports region UNSET; the node number may differ and is reported",
		Citation:     "AdminModule.cpp:297-304; NodeDB.cpp:509-555 (factoryReset(false)), 565-680 (installDefaultConfig(preserveKey = true), from 565), 617-621 (region UNSET)"},
	{ID: OpFactoryResetDevice, Variant: "factory_reset_device", Risk: RiskDestructive, Reboots: true, BluetoothOff: true, NewDevice: true, InvalidatesNetwork: true,
		Effect:       "everything factory-reset-config erases, plus the PKI private key (a new key pair is generated when a region is set) and, on ESP32, the whole NVS partition (Bluetooth bonds, reboot counter) or, on nRF52, the Bluetooth bonds; restarts after 7 s",
		Verification: "the radio comes back (reboot count changed; on ESP32 the counter restarts at 1, so an unchanged count leaves the outcome unverified) and reports region UNSET",
		Citation:     "AdminModule.cpp:305-311; NodeDB.cpp:509-555 (factoryReset(true): nvs_flash_erase, clearBonds), 661-668; main-esp32.cpp:137-142"},
	{ID: OpNodeDBReset, Variant: "nodedb_reset", Risk: RiskDestructive, Reboots: true, BluetoothOff: true,
		Effect:       "clears the node database except the local node, keeping favourites when requested and always for CLIENT_BASE/ROUTER/ROUTER_LATE roles; clears the local position unless it is fixed; restarts after 7 s",
		Verification: "after the restart the synchronised node list holds only the local node (and favourites when kept)",
		Citation:     "AdminModule.cpp:312-323; NodeDB.cpp:1033-1058 (resetNodes)"},
	{ID: OpRemoveNode, Variant: "remove_by_nodenum", Risk: RiskWrite,
		Effect:       "removes one node from the node database (saved at once, no restart); the node reappears if it is heard again",
		Verification: "a fresh configuration synchronisation no longer lists the node",
		Citation:     "AdminModule.cpp:355-359; NodeDB.cpp:1060-1074"},
	{ID: OpSetFavoriteNode, Variant: "set_favorite_node", Risk: RiskWrite,
		Effect:       "marks a known node as favourite (no restart); unknown nodes are ignored by firmware",
		Verification: "a fresh synchronisation reports is_favorite for the node",
		Citation:     "AdminModule.cpp:365-375"},
	{ID: OpRemoveFavoriteNode, Variant: "remove_favorite_node", Risk: RiskWrite,
		Effect:       "clears the favourite mark of a known node (no restart)",
		Verification: "a fresh synchronisation reports is_favorite = false for the node",
		Citation:     "AdminModule.cpp:376-386"},
	{ID: OpSetIgnoredNode, Variant: "set_ignored_node", Risk: RiskWrite,
		Effect:       "ignores a known node and drops its stored position, metrics and public key (no restart)",
		Verification: "a fresh synchronisation reports is_ignored for the node",
		Citation:     "AdminModule.cpp:387-399"},
	{ID: OpRemoveIgnoredNode, Variant: "remove_ignored_node", Risk: RiskWrite,
		Effect:       "stops ignoring a known node (its dropped key and position are not restored) (no restart)",
		Verification: "a fresh synchronisation reports is_ignored = false for the node",
		Citation:     "AdminModule.cpp:400-408"},
	{ID: OpSetFixedPosition, Variant: "set_fixed_position", Risk: RiskWrite,
		Effect:       "stores the position as the local node's position, sets position.fixed_position, saves without restart and broadcasts the position to the mesh",
		Verification: "config.position.fixed_position reads back true and a fresh synchronisation reports the local node at the requested coordinates",
		Citation:     "AdminModule.cpp:419-434"},
	{ID: OpRemoveFixedPosition, Variant: "remove_fixed_position", Risk: RiskWrite,
		Effect:       "clears the local position and position.fixed_position (no restart)",
		Verification: "config.position.fixed_position reads back false and a fresh synchronisation reports no local coordinates",
		Citation:     "AdminModule.cpp:435-441; NodeDB.cpp:1076-1085"},
}

// Operations lists the maintenance operations MeshBridge implements.
func Operations() []OperationInfo { return append([]OperationInfo(nil), operations...) }

// OperationOf returns one operation's description.
func OperationOf(id string) (OperationInfo, error) {
	for _, o := range operations {
		if o.ID == id {
			return o, nil
		}
	}
	return OperationInfo{}, fmt.Errorf("unknown Meshtastic operation %q", id)
}

// FixedPosition is a position for set_fixed_position in the schema's units
// (1e-7 degrees, metres). Coordinates are location data: String and GoString
// never print them.
type FixedPosition struct {
	LatitudeI  int32 `json:"latitudeI"`
	LongitudeI int32 `json:"longitudeI"`
	Altitude   int32 `json:"altitude"`
}

func (FixedPosition) String() string   { return "FixedPosition{redacted}" }
func (FixedPosition) GoString() string { return "FixedPosition{redacted}" }

// Validate checks the coordinates. 0/0 is refused: it is the unset value
// (firmware does not count it as a position update, NodeDB.h:286-288).
func (p FixedPosition) Validate() error {
	if p.LatitudeI < -900000000 || p.LatitudeI > 900000000 || p.LongitudeI < -1800000000 || p.LongitudeI > 1800000000 {
		return errors.New("latitude must be within ±90° and longitude within ±180° (units of 1e-7°)")
	}
	if p.LatitudeI == 0 && p.LongitudeI == 0 {
		return errors.New("0°/0° is the firmware's \"no position\" value")
	}
	if p.Altitude < -1000 || p.Altitude > 10000 {
		return errors.New("altitude must be −1000 to 10000 m (client policy)")
	}
	return nil
}

func validSeconds(s int32) error {
	if s < 0 || s > 3600 {
		return errors.New("delay must be 0–3600 s (negative values cancel a pending command and are not sent)")
	}
	return nil
}

func validNode(local, node uint32) error {
	if node == 0 || node == Broadcast {
		return errors.New("a node number other than 0 and broadcast is required")
	}
	if node == local {
		return errors.New("the local node cannot be the target of this command")
	}
	return nil
}

// OperationArgs are the inputs of a maintenance command.
type OperationArgs struct {
	// Seconds is the delay for reboot and shutdown (0–3600).
	Seconds int32
	// Node is the target of the node database commands.
	Node uint32
	// KeepFavorites keeps favourite nodes on nodedb-reset.
	KeepFavorites bool
	// Position is required for set-fixed-position.
	Position *FixedPosition
}

// OperationMessage builds the AdminMessage of a maintenance operation for a
// radio whose own node number is self (used to refuse targeting itself).
func OperationMessage(op string, self uint32, a OperationArgs, passkey []byte) (*pb.AdminMessage, error) {
	if _, e := OperationOf(op); e != nil {
		return nil, e
	}
	m := &pb.AdminMessage{SessionPasskey: passkey}
	node := func(set func(uint32)) error {
		if e := validNode(self, a.Node); e != nil {
			return e
		}
		set(a.Node)
		return nil
	}
	var e error
	switch op {
	case OpReboot:
		if e = validSeconds(a.Seconds); e == nil {
			m.PayloadVariant = &pb.AdminMessage_RebootSeconds{RebootSeconds: a.Seconds}
		}
	case OpShutdown:
		if e = validSeconds(a.Seconds); e == nil {
			m.PayloadVariant = &pb.AdminMessage_ShutdownSeconds{ShutdownSeconds: a.Seconds}
		}
	case OpFactoryResetConfig:
		// The value is ignored by firmware (AdminModule.cpp:297-304); 1 as the Python client sends.
		m.PayloadVariant = &pb.AdminMessage_FactoryResetConfig{FactoryResetConfig: 1}
	case OpFactoryResetDevice:
		m.PayloadVariant = &pb.AdminMessage_FactoryResetDevice{FactoryResetDevice: 1}
	case OpNodeDBReset:
		// nodedb_reset is the keep-favourites flag (AdminModule.cpp:320).
		m.PayloadVariant = &pb.AdminMessage_NodedbReset{NodedbReset: a.KeepFavorites}
	case OpRemoveNode:
		e = node(func(n uint32) { m.PayloadVariant = &pb.AdminMessage_RemoveByNodenum{RemoveByNodenum: n} })
	case OpSetFavoriteNode:
		e = node(func(n uint32) { m.PayloadVariant = &pb.AdminMessage_SetFavoriteNode{SetFavoriteNode: n} })
	case OpRemoveFavoriteNode:
		e = node(func(n uint32) { m.PayloadVariant = &pb.AdminMessage_RemoveFavoriteNode{RemoveFavoriteNode: n} })
	case OpSetIgnoredNode:
		e = node(func(n uint32) { m.PayloadVariant = &pb.AdminMessage_SetIgnoredNode{SetIgnoredNode: n} })
	case OpRemoveIgnoredNode:
		e = node(func(n uint32) { m.PayloadVariant = &pb.AdminMessage_RemoveIgnoredNode{RemoveIgnoredNode: n} })
	case OpSetFixedPosition:
		if a.Position == nil {
			return nil, errors.New("a position is required")
		}
		if e = a.Position.Validate(); e == nil {
			lat, lon, alt := a.Position.LatitudeI, a.Position.LongitudeI, a.Position.Altitude
			m.PayloadVariant = &pb.AdminMessage_SetFixedPosition{SetFixedPosition: &pb.Position{LatitudeI: &lat, LongitudeI: &lon, Altitude: &alt,
				LocationSource: pb.Position_LOC_MANUAL}}
		}
	case OpRemoveFixedPosition:
		m.PayloadVariant = &pb.AdminMessage_RemoveFixedPosition{RemoveFixedPosition: true}
	}
	if e != nil {
		return nil, fmt.Errorf("%s: %w", op, e)
	}
	return m, nil
}

// OperationRequest builds the framed local request of a maintenance
// operation. Firmware does not check the session passkey of local requests
// (AdminModule.cpp:133); passkey may be nil.
func OperationRequest(local, id uint32, op string, a OperationArgs, passkey []byte) ([]byte, error) {
	m, e := OperationMessage(op, local, a, passkey)
	if e != nil {
		return nil, e
	}
	return localAdminPacket(local, id, m, false)
}

// PositionMatches reports whether a reported position equals the requested
// fixed position (firmware stores the values unchanged, AdminModule.cpp:423).
func PositionMatches(p *pb.Position, want FixedPosition) bool {
	return p != nil && p.LatitudeI != nil && p.LongitudeI != nil && *p.LatitudeI == want.LatitudeI && *p.LongitudeI == want.LongitudeI &&
		(p.Altitude == nil && want.Altitude == 0 || p.Altitude != nil && *p.Altitude == want.Altitude)
}

// HasCoordinates reports whether a reported position carries non-zero coordinates.
func HasCoordinates(p *pb.Position) bool {
	return p != nil && (p.GetLatitudeI() != 0 || p.GetLongitudeI() != 0)
}
