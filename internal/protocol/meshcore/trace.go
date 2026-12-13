package meshcore

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
)

// Trace of a saved repeater along its stored out_path (CMD_SEND_TRACE_PATH,
// MyMesh.cpp:1804-1829 at the pin; PUSH_CODE_TRACE_DATA, MyMesh.cpp:842-873;
// forwarding in src/Mesh.cpp:42-65).
//
// Firmware semantics: the command carries [36, tag u32, auth u32, flags,
// hashes...]; flags bits 0-1 give the hash size as 2^path_sz bytes (v1.11+).
// The companion sends the TRACE packet direct; each node whose public key
// starts with the next hash appends the SNR it measured (dB x4) and forwards
// it. When the hashes are used up, the receiving node reports the trace
// (onTraceRecv). Only repeaters forward, so MeshBridge traces a saved
// repeater out and back along the stored path: out_path hashes, the
// repeater's own hash, then the out_path hashes reversed. The companion is in
// range of the first hop, so it receives the final retransmission and pushes
// [0x89, 0, path_len, flags, tag, auth, hashes, SNR per forwarded hop, final
// SNR]. Hops are identified only by hash prefixes.
const (
	cmdSendTracePath = 36
	pushTraceData    = 0x89
	maxTraceHashes   = 63 // Mesh.cpp:43 forwards while path_len < MAX_PATH_SIZE (64)
)

// TraceResult is one completed trace. Path holds the hash of every hop as
// sent (hex); TargetIndex is the position of the traced repeater in Path.
// SNR[i] was measured by Path[i] receiving the trace; Final was measured by
// this companion receiving the last retransmission.
type TraceResult struct {
	Target      string    `json:"target"`
	Path        []string  `json:"path"`
	TargetIndex int       `json:"targetIndex"`
	SNR         []float64 `json:"snr"`
	Final       float64   `json:"final"`
}

// tracePath returns the out-and-back hash list and the flags byte for a
// contact. The stored out_path uses the packet path_len encoding (hash size
// in bits 6-7 from FIRMWARE_VER_CODE 10, src/Packet.h:79-81); the trace uses
// 1-byte hashes, or 2-byte hashes when the stored path has hashes of 2 or
// more bytes (only reported from code 10, after trace path_sz support in v1.11).
func tracePath(c Contact, version byte) ([][]byte, byte, error) {
	if byte(c.PathLen) == 0xFF { // OUT_PATH_UNKNOWN (src/helpers/ContactInfo.h:6)
		return nil, 0, errors.New("no stored path to this repeater (it is reached by flood); nothing to trace")
	}
	raw, e := hex.DecodeString(c.OutPath)
	key, ke := hex.DecodeString(c.Key)
	if e != nil || ke != nil || len(key) != 32 {
		return nil, 0, errors.New("invalid contact path")
	}
	size, count := 1, int(byte(c.PathLen))
	if version >= 10 {
		size, count = int(byte(c.PathLen)>>6)+1, int(byte(c.PathLen)&63)
	}
	if size == 4 || size*count > len(raw) || size*count > 64 {
		return nil, 0, errors.New("invalid contact path")
	}
	tsize, flags := 1, byte(0)
	if size >= 2 {
		tsize, flags = 2, 1
	}
	out := make([][]byte, count)
	for i := range out {
		out[i] = raw[i*size : i*size+tsize]
	}
	path := append(append([][]byte{}, out...), key[:tsize])
	for i := len(out) - 1; i >= 0; i-- {
		path = append(path, out[i])
	}
	if len(path) > maxTraceHashes {
		return nil, 0, errors.New("stored path too long to trace")
	}
	return path, flags, nil
}

// TracePath traces a saved repeater along its stored path. It transmits on the
// mesh; the caller confirms and rate-limits. identity must be this radio's key.
func (c *Client) TracePath(identity, key string) (TraceResult, error) {
	return runOp(c, remoteOpWait, func() (TraceResult, error, bool) {
		k, contact, caps, e, fatal := c.remoteTarget(RemoteRequest{Identity: identity, Key: key})
		if e != nil {
			return TraceResult{}, e, fatal
		}
		if contact.Role != 2 {
			return TraceResult{}, errors.New("trace needs a repeater: only repeaters forward trace packets"), false // src/Mesh.cpp:42-65
		}
		hashes, flags, e := tracePath(contact, caps.Version)
		if e != nil {
			return TraceResult{}, e, false
		}
		var tag, auth [4]byte
		if _, e = rand.Read(tag[:]); e != nil {
			return TraceResult{}, e, false
		}
		flat := bytes.Join(hashes, nil)
		cmd := append(append(append(append([]byte{cmdSendTracePath}, tag[:]...), auth[:]...), flags), flat...)
		// Correlate the push by [path_len, flags, tag] (bytes 2..7 of the push).
		w := &remoteWait{codes: []byte{pushTraceData}, prefix: append([]byte{byte(len(flat)), flags}, tag[:]...)}
		if e, fatal = c.sendRemote(cmd, w, tag[:], false); e != nil {
			return TraceResult{}, e, fatal
		}
		return parseTrace(w.frame, hex.EncodeToString(k), flat, len(hashes), flags)
	})
}

func parseTrace(p []byte, target string, sent []byte, hops int, flags byte) (TraceResult, error, bool) {
	n := len(sent)
	if len(p) != 12+n+hops+1 || p[0] != pushTraceData || int(p[2]) != n || p[3] != flags || !bytes.Equal(p[12:12+n], sent) {
		return TraceResult{}, errors.New("trace reply does not match the request"), false
	}
	size := n / hops
	r := TraceResult{Target: target, Path: make([]string, hops), TargetIndex: hops / 2, SNR: make([]float64, hops), Final: float64(int8(p[len(p)-1])) / 4}
	for i := range r.Path {
		r.Path[i] = hex.EncodeToString(sent[i*size : (i+1)*size])
		r.SNR[i] = float64(int8(p[12+n+i])) / 4
	}
	return r, nil, false
}
