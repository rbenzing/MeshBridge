package meshcore

import (
	"time"
)

// Simulated observation traffic (synthetic). After every contact inventory
// the simulator pushes two PUSH_CODE_LOG_RX_DATA frames (MyMesh.cpp:292-303):
//   - a flood ADVERT from Demo peer heard directly (path count 0),
//     SNR 7.25 dB, RSSI -68 dBm: attributable to Demo peer;
//   - a flood ADVERT from the pending contact relayed over two 1-byte path
//     hashes: its SNR/RSSI describe the last relay, so it is not attributed.
//
// Demo peer's contact record carries a recent last_advert time with its
// advertised position. With SimulateWithRemoteNodes, Sim repeater advertises
// a position just east of the antimeridian (16.6°S 179.9°E) and every remote
// node has a one-hop stored path through hash ab (no contact matches it).

const (
	simRxSNR  = 29   // 7.25 dB ×4
	simRxRSSI = 0xbc // -68 dBm as int8
)

// simAdvertPacket returns a raw flood ADVERT packet (src/Packet.cpp:61-80):
// header (route type FLOOD=1, payload type ADVERT=4), path_len, path hashes,
// then public key, timestamp and a dummy signature.
func simAdvertPacket(key byte, path []byte) []byte {
	p := []byte{1 | 4<<2, byte(len(path))}
	p = append(p, path...)
	p = append(p, simKey(key)...)
	p = le.AppendUint32(p, uint32(time.Now().Unix()))
	return append(p, make([]byte, 64)...)
}

func (s *sim) rxLog() {
	s.send(append([]byte{0x88, simRxSNR, simRxRSSI}, simAdvertPacket(simPeerByte, nil)...))
	s.send(append([]byte{0x88, 12, 0x9b /* -101 dBm */}, simAdvertPacket(simPendingByte, []byte{0xab, 0xcd})...))
}

func simDatelineAdvert(c []byte) {
	le.PutUint32(c[132:], uint32(time.Now().Unix())-900)
	lat, lon := int32(-16600000), int32(179900000) // microdegrees
	le.PutUint32(c[136:], uint32(lat))
	le.PutUint32(c[140:], uint32(lon))
}
