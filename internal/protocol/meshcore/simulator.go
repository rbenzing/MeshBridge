package meshcore

import (
	"bytes"
	"io"
	"net"
	"time"
)

// Synthetic companion; not a substitute for firmware interoperability tests.
func Simulate() io.ReadWriteCloser { return simulateVersion(7) }
func simulateVersion(version byte) io.ReadWriteCloser {
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		d := Decoder{Marker: '<'}
		buf := make([]byte, 512)
		queued := false
		name := "Demo local"
		clockOffset := int64(0)
		var position AdvertPosition
		var policy DevicePolicy
		rf := RFSettings{910525, 62500, 7, 5, 20}
		saved := map[string][]byte{}
		peer := make([]byte, 148)
		peer[0] = 3
		copy(peer[1:], bytes.Repeat([]byte{0x22}, 32))
		peer[33] = 1
		peer[35] = 255
		copy(peer[100:], "Demo peer")
		le.PutUint32(peer[136:], 26562000)
		le.PutUint32(peer[140:], uint32(4213051296))
		saved[string(peer[1:33])] = peer
		pending := append([]byte(nil), peer...)
		pending[0] = 0x8a
		copy(pending[1:33], bytes.Repeat([]byte{0x33}, 32))
		clear(pending[100:132])
		copy(pending[100:], "Demo pending")
		var channels [4][48]byte
		copy(channels[0][:32], "Public")
		copy(channels[0][32:], bytes.Repeat([]byte{0x11}, 16))
		send := func(p []byte) { f, _ := frame('>', p); _, _ = b.Write(f) }
		for {
			n, e := b.Read(buf)
			if e != nil {
				return
			}
			d.Feed(buf[:n], func(p []byte) {
				switch p[0] {
				case 22:
					v := make([]byte, 80)
					v[0] = 13
					v[1] = version
					v[2] = 10
					v[3] = 4
					copy(v[20:], "Simulated MeshCore")
					copy(v[60:], "demo")
					send(v)
				case 1:
					v := make([]byte, 58)
					v[0] = 5
					v[1] = 1
					v[2] = byte(rf.Power)
					v[3] = 22
					copy(v[4:], bytes.Repeat([]byte{0x11}, 32))
					le.PutUint32(v[36:40], uint32(position.LatE6))
					le.PutUint32(v[40:44], uint32(position.LonE6))
					v[44], v[45], v[46], v[47] = policy.MultiACK, policy.Location, policy.Telemetry, policy.ManualContacts
					le.PutUint32(v[48:], rf.FrequencyKHz)
					le.PutUint32(v[52:], rf.BandwidthHz)
					v[56] = rf.SF
					v[57] = rf.CR
					send(append(v, name...))
				case 5:
					v := make([]byte, 5)
					v[0] = 9
					le.PutUint32(v[1:], uint32(time.Now().Unix()+clockOffset))
					send(v)
				case 6:
					if len(p) != 5 {
						send([]byte{1})
						break
					}
					clockOffset = int64(le.Uint32(p[1:])) - time.Now().Unix()
					send([]byte{0})
				case 8:
					if len(p) < 2 || len(p) > 32 {
						send([]byte{1})
						break
					}
					name = string(p[1:])
					send([]byte{0})
				case 38:
					n := 2
					if version >= 5 {
						n = 4
					}
					if version >= 7 {
						n = 5
					}
					if len(p) != n {
						send([]byte{1})
						break
					}
					next := policy
					next.ManualContacts = p[1]
					if n >= 4 {
						next.Telemetry = p[2]
						next.Location = p[3]
					}
					if n == 5 {
						next.MultiACK = p[4]
					}
					if _, e := policyCommand(version, policy, next); e != nil {
						send([]byte{1})
						break
					}
					policy = next
					send([]byte{0})
					if policy.ManualContacts == 1 {
						send(pending)
					}
				case 11:
					if len(p) != 11 {
						send([]byte{1})
						break
					}
					next := RFSettings{le.Uint32(p[1:5]), le.Uint32(p[5:9]), p[9], p[10], rf.Power}
					if _, e := rfCommand(rf, next, 22); e != nil {
						send([]byte{1})
						break
					}
					rf = next
					send([]byte{0})
				case 12:
					if len(p) != 2 {
						send([]byte{1})
						break
					}
					next := rf
					next.Power = int8(p[1])
					if _, e := rfCommand(rf, next, 22); e != nil {
						send([]byte{1})
						break
					}
					rf = next
					send([]byte{0})
				case 14:
					if len(p) != 9 {
						send([]byte{1})
						break
					}
					v := AdvertPosition{int32(le.Uint32(p[1:5])), int32(le.Uint32(p[5:9]))}
					if !v.valid() {
						send([]byte{1})
						break
					}
					position = v
					send([]byte{0})
				case 4:
					v := make([]byte, 5)
					v[0] = 2
					le.PutUint32(v[1:], uint32(len(saved)))
					send(v)
					for _, p := range saved {
						send(p)
					}
					send([]byte{4, 0, 0, 0, 0})
				case 9:
					if len(p) != 144 {
						send([]byte{1})
						break
					}
					v := make([]byte, 148)
					copy(v, p)
					v[0] = 3
					saved[string(v[1:33])] = v
					send([]byte{0})
				case 15:
					if len(p) != 33 {
						send([]byte{1})
						break
					}
					delete(saved, string(p[1:]))
					send([]byte{0})
				case 10:
					if queued {
						queued = false
						v := []byte{17, 0xf8, 0, 0, 0, 1, 0, 1, 0, 0, 0}
						send(append(v, "Demo channel reply"...))
					} else {
						send([]byte{10})
					}
				case 2:
					send([]byte{6, 0, 1, 2, 3, 4, 0xe8, 3, 0, 0})
					send([]byte{0x82, 1, 2, 3, 4, 25, 0, 0, 0})
				case 3:
					queued = true
					send([]byte{0})
					send([]byte{0x83})
				case 0x1f:
					if len(p) != 2 || p[1] >= 4 {
						send([]byte{1})
						break
					}
					send(append([]byte{0x12, p[1]}, channels[p[1]][:]...))
				case 0x20:
					if len(p) != 50 || p[1] >= 4 {
						send([]byte{1})
						break
					}
					copy(channels[p[1]][:], p[2:])
					send([]byte{0})
				case 20:
					send([]byte{12, 0x74, 0x0e})
				default:
					send([]byte{1})
				}
			})
		}
	}()
	return a
}
