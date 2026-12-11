package meshtastic

// Simulated maintenance commands, modelled on firmware v2.7.26
// (maintenance.go has the citations). Delays are compressed: every restart
// happens after SimOptions.RebootDelay whatever the requested seconds.

import (
	"fmt"
	"slices"
	"time"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

func maintenanceVariant(a *pb.AdminMessage) bool {
	switch a.PayloadVariant.(type) {
	case *pb.AdminMessage_RebootSeconds, *pb.AdminMessage_ShutdownSeconds, *pb.AdminMessage_FactoryResetConfig, *pb.AdminMessage_FactoryResetDevice,
		*pb.AdminMessage_NodedbReset, *pb.AdminMessage_RemoveByNodenum, *pb.AdminMessage_SetFavoriteNode, *pb.AdminMessage_RemoveFavoriteNode,
		*pb.AdminMessage_SetIgnoredNode, *pb.AdminMessage_RemoveIgnoredNode, *pb.AdminMessage_SetFixedPosition, *pb.AdminMessage_RemoveFixedPosition:
		return true
	}
	return false
}

// factoryRadio is the configuration after installDefaultConfig,
// installDefaultModuleConfig, installDefaultChannels and the first boot
// (NodeDB.cpp:565-700, 1026-1031, 1111-1140): region UNSET, LONG_FAST,
// default names derived from the node number, one primary channel with the
// default key, no PKI keys.
func factoryRadio(node uint32) *simRadio {
	r := newSimRadio()
	r.owner = &pb.User{Id: fmt.Sprintf("!%08x", node), LongName: fmt.Sprintf("Meshtastic %04x", node&0xffff), ShortName: fmt.Sprintf("%04x", node&0xffff),
		HwModel: pb.HardwareModel_HELTEC_V3, IsUnmessagable: proto.Bool(false)}
	lora := &pb.Config_LoRaConfig{UsePreset: true, HopLimit: 3, TxEnabled: true, Sx126XRxBoostedGain: true}
	normalizeLoRa(lora, lora)
	r.configs["config.lora"] = &pb.Config{PayloadVariant: &pb.Config_Lora{Lora: lora}}
	r.configs["config.device"] = &pb.Config{PayloadVariant: &pb.Config_Device{Device: &pb.Config_DeviceConfig{RebroadcastMode: pb.Config_DeviceConfig_ALL, NodeInfoBroadcastSecs: 10800}}}
	r.configs["config.security"] = &pb.Config{PayloadVariant: &pb.Config_Security{Security: &pb.Config_SecurityConfig{SerialEnabled: true}}}
	r.channels[0] = &pb.Channel{Index: 0, Role: pb.Channel_PRIMARY, Settings: &pb.ChannelSettings{Psk: []byte{1}}}
	return r
}

// maintenance applies a maintenance command; the caller holds d.mu and has
// checked the passkey.
func (d *SimDevice) maintenance(a *pb.AdminMessage) {
	switch v := a.PayloadVariant.(type) {
	case *pb.AdminMessage_RebootSeconds:
		if v.RebootSeconds >= 0 {
			d.rebootLocked()
		}
	case *pb.AdminMessage_ShutdownSeconds:
		if v.ShutdownSeconds >= 0 {
			// Firmware powers down whether or not the client stays connected.
			time.AfterFunc(d.opts.RebootDelay, func() {
				d.mu.Lock()
				defer d.mu.Unlock()
				d.shutdowns++
				conn := d.conn
				d.down, d.conn = true, nil
				if conn != nil {
					conn.Close()
				}
			})
		}
	case *pb.AdminMessage_FactoryResetConfig, *pb.AdminMessage_FactoryResetDevice:
		_, device := v.(*pb.AdminMessage_FactoryResetDevice)
		d.radio, d.saved, d.editOpen = factoryRadio(d.opts.NodeNum), nil, false
		d.nodes, d.position, d.hasKeys = nil, nil, false
		if device {
			d.keyGen++        // private key erased: a new pair at the next region set
			d.rebootCount = 0 // ESP32: nvs_flash_erase clears the reboot counter
		}
		d.rebootLocked()
	case *pb.AdminMessage_NodedbReset:
		role := d.radio.configs["config.device"].GetDevice().GetRole()
		keep := v.NodedbReset || role == pb.Config_DeviceConfig_CLIENT_BASE || role == pb.Config_DeviceConfig_ROUTER || role == pb.Config_DeviceConfig_ROUTER_LATE
		d.nodes = slices.DeleteFunc(d.nodes, func(n *pb.NodeInfo) bool { return !keep || !n.GetIsFavorite() })
		if !d.radio.configs["config.position"].GetPosition().GetFixedPosition() {
			d.position = nil
		}
		d.rebootLocked()
	case *pb.AdminMessage_RemoveByNodenum:
		d.nodes = slices.DeleteFunc(d.nodes, func(n *pb.NodeInfo) bool { return n.GetNum() == v.RemoveByNodenum })
	case *pb.AdminMessage_SetFavoriteNode:
		d.node(v.SetFavoriteNode, func(n *pb.NodeInfo) { n.IsFavorite = true })
	case *pb.AdminMessage_RemoveFavoriteNode:
		d.node(v.RemoveFavoriteNode, func(n *pb.NodeInfo) { n.IsFavorite = false })
	case *pb.AdminMessage_SetIgnoredNode:
		d.node(v.SetIgnoredNode, func(n *pb.NodeInfo) {
			n.IsIgnored, n.Position, n.DeviceMetrics = true, nil, nil
			if n.User != nil {
				n.User.PublicKey = nil
			}
		})
	case *pb.AdminMessage_RemoveIgnoredNode:
		d.node(v.RemoveIgnoredNode, func(n *pb.NodeInfo) { n.IsIgnored = false })
	case *pb.AdminMessage_SetFixedPosition:
		p := v.SetFixedPosition
		d.position = &pb.Position{LatitudeI: p.LatitudeI, LongitudeI: p.LongitudeI, Altitude: p.Altitude, LocationSource: p.LocationSource}
		d.radio.configs["config.position"].GetPosition().FixedPosition = true
	case *pb.AdminMessage_RemoveFixedPosition:
		d.position = nil
		d.radio.configs["config.position"].GetPosition().FixedPosition = false
	}
}

// node applies f to a known node; firmware ignores unknown node numbers.
func (d *SimDevice) node(num uint32, f func(*pb.NodeInfo)) {
	for _, n := range d.nodes {
		if n.GetNum() == num {
			f(n)
		}
	}
}
