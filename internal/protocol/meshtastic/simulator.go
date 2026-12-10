package meshtastic

import (
	"io"
	"net"
)

// Simulated radio uses the same stream framing, but is not independent firmware validation.
func Simulate() io.ReadWriteCloser {
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		d := new(Decoder)
		buf := make([]byte, 4096)
		display := varf(varf(varf(nil, 1, 60), 7, 1), 16, 1)
		configs := map[uint64][]byte{1: varf(varf(nil, 1, 0), 7, 10800), 2: varf(varf(nil, 1, 3600), 5, 120), 3: varf(nil, 8, 10), 5: display}
		send := func(p []byte) { f, _ := Frame(p); _, _ = b.Write(f) }
		for {
			n, e := b.Read(buf)
			if e != nil {
				return
			}
			d.Feed(buf[:n], func(p []byte) {
				f, e := parse(p)
				if e != nil {
					return
				}
				if nonce, ok := get(f, 3, 0); ok {
					send(bytesf(nil, 3, varf(nil, 1, 0x12345678)))
					u := bytesf(bytesf(nil, 2, []byte("Simulated Heltec")), 3, []byte("SIM"))
					send(bytesf(nil, 4, bytesf(varf(nil, 1, 0x12345678), 2, u)))
					u = bytesf(bytesf(nil, 2, []byte("Demo peer")), 3, []byte("PEER"))
					pos := fix(fix(nil, 1, 265620000), 2, uint32(3476347296))
					send(bytesf(nil, 4, bytesf(bytesf(varf(nil, 1, 0x87654321), 2, u), 3, pos)))
					send(bytesf(nil, 10, varf(bytesf(nil, 2, bytesf(bytesf(nil, 2, []byte{1}), 3, []byte("Demo"))), 3, 1)))
					send(bytesf(nil, 5, bytesf(nil, 1, varf(nil, 1, 1))))
					send(bytesf(nil, 5, bytesf(nil, 6, varf(nil, 7, 1))))
					send(bytesf(nil, 5, bytesf(nil, 5, display)))
					send(varf(nil, 7, nonce.v))
					return
				}
				if g, ok := get(f, 1, 2); ok {
					fields, e := parse(g.b)
					if e != nil {
						return
					}
					msg, e := parse(bfield(fields, 4))
					if e == nil && v(msg, 1, 0) == 6 {
						if v(fields, 2, 5) != 0x12345678 {
							return
						}
						admin, err := parse(bfield(msg, 2))
						if err != nil {
							return
						}
						id := uint32(v(fields, 6, 5))
						key := []byte{1, 2, 3, 4, 5, 6, 7, 8}
						var data []byte
						if request, ok := get(admin, 5, 0); ok {
							variant := request.v + 1
							cfg, ok := configs[variant]
							if !ok {
								return
							}
							data = bytesf(varf(nil, 1, 6), 2, bytesf(bytesf(nil, 6, bytesf(nil, variant, cfg)), 101, key))
						} else if cfg := bfield(admin, 34); cfg != nil {
							if variant := AdminConfigVariant(cfg); variant == 0 || string(bfield(admin, 101)) != string(key) {
								data = bytesf(varf(nil, 1, 5), 2, varf(nil, 3, 33))
							} else {
								c, _ := parse(cfg)
								configs[variant] = append([]byte(nil), bfield(c, variant)...)
								if variant == 5 {
									display = configs[variant]
								}
								data = bytesf(varf(nil, 1, 5), 2, varf(nil, 3, 0))
							}
						} else {
							return
						}
						data = fix(data, 6, id)
						pkt := bytesf(fix(fix(nil, 1, 0x12345678), 2, 0x12345678), 4, data)
						send(bytesf(nil, 2, pkt))
						return
					}
					if e != nil || v(msg, 1, 0) != 1 {
						return
					}
					data := bytesf(varf(nil, 1, 1), 2, append([]byte("Echo: "), bfield(msg, 2)...))
					pkt := fix(fix(nil, 1, 0x87654321), 2, 0x12345678)
					pkt = bytesf(pkt, 4, data)
					pkt = fix(pkt, 6, uint32(v(fields, 6, 5))+1)
					send(bytesf(nil, 2, pkt))
				}
			})
		}
	}()
	return a
}
func bfield(f []field, n uint64) []byte { return b(f, n) }
