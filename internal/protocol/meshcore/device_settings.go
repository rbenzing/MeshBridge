package meshcore

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// DeviceChange is restricted to local companion name, position, privacy policy and clock operations.
// The expected identity and name are checked against a fresh device response.
type DeviceChange struct {
	Identity         string          `json:"identity"`
	ExpectedName     string          `json:"expectedName"`
	Name             string          `json:"name"`
	Confirm          bool            `json:"confirm"`
	SyncClock        bool            `json:"syncClock"`
	Position         *AdvertPosition `json:"position,omitempty"`
	ExpectedPosition *AdvertPosition `json:"expectedPosition,omitempty"`
	Policy           *DevicePolicy   `json:"policy,omitempty"`
	ExpectedPolicy   *DevicePolicy   `json:"expectedPolicy,omitempty"`
	RF               *RFSettings     `json:"rf,omitempty"`
	ExpectedRF       *RFSettings     `json:"expectedRF,omitempty"`
}

// AdvertPosition is a firmware position in signed millionths of a degree.
// Zero/zero is the firmware convention for no advertised coordinates.
type AdvertPosition struct {
	LatE6 int32 `json:"latE6"`
	LonE6 int32 `json:"lonE6"`
}

func (p AdvertPosition) valid() bool {
	return p.LatE6 >= -90000000 && p.LatE6 <= 90000000 && p.LonE6 >= -180000000 && p.LonE6 <= 180000000
}
func positionCommand(p AdvertPosition) ([]byte, error) {
	if !p.valid() {
		return nil, errors.New("advertised coordinates outside geographic bounds")
	}
	b := make([]byte, 9)
	b[0] = 14
	le.PutUint32(b[1:5], uint32(p.LatE6))
	le.PutUint32(b[5:9], uint32(p.LonE6))
	return b, nil
}

type DeviceSettings struct {
	Position AdvertPosition `json:"position"`
	Self     Self           `json:"self"`
	Clock    uint32         `json:"clock"`
	RF       RFSettings     `json:"rf"`
}
type deviceRequest struct {
	change *DeviceChange
	result chan deviceResult
}
type deviceResult struct {
	settings DeviceSettings
	err      error
}

func (c *Client) DeviceSettings(change *DeviceChange) (DeviceSettings, error) {
	if !c.Snapshot().Ready {
		return DeviceSettings{}, errors.New("MeshCore not synchronized")
	}
	if change != nil {
		v := *change
		if v.Position != nil {
			p := *v.Position
			v.Position = &p
		}
		if v.ExpectedPosition != nil {
			p := *v.ExpectedPosition
			v.ExpectedPosition = &p
		}
		if v.Policy != nil {
			p := *v.Policy
			v.Policy = &p
		}
		if v.ExpectedPolicy != nil {
			p := *v.ExpectedPolicy
			v.ExpectedPolicy = &p
		}
		if v.RF != nil {
			p := *v.RF
			v.RF = &p
		}
		if v.ExpectedRF != nil {
			p := *v.ExpectedRF
			v.ExpectedRF = &p
		}
		change = &v
	}
	r := deviceRequest{change, make(chan deviceResult, 1)}
	select {
	case c.settings <- r:
	case <-c.done:
		return DeviceSettings{}, errClosed
	case <-c.stop:
		return DeviceSettings{}, errClosed
	case <-time.After(2 * time.Second):
		return DeviceSettings{}, errors.New("radio busy")
	}
	select {
	case v := <-r.result:
		return v.settings, v.err
	case <-c.done:
		return DeviceSettings{}, errors.New("device operation interrupted; verify before retry")
	case <-time.After(25 * time.Second):
		c.Close()
		return DeviceSettings{}, errors.New("device operation uncertain; reconnect and verify")
	}
}
func (c *Client) freshSelf() (Self, error) {
	p, e := c.exchange(append([]byte{1, 3, 0, 0, 0, 0, 0, 0}, []byte("MeshBridge")...), 5)
	if e != nil {
		return Self{}, e
	}
	s, e := self(p)
	if e != nil {
		return Self{}, e
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.s.Self
	if s.Key != old.Key {
		return Self{}, errors.New("radio identity changed; reconnect")
	}
	if s.Frequency == old.Frequency && s.Bandwidth == old.Bandwidth && s.SF == old.SF && s.CR == old.CR {
		s.Network = old.Network
	} else {
		clear(c.networkSlots)
	}
	c.s.Self = s
	return s, nil
}
func (c *Client) readClock() (uint32, error) {
	p, e := c.exchange([]byte{5}, 9)
	if e != nil {
		return 0, e
	}
	if len(p) != 5 {
		return 0, errors.New("invalid device clock response")
	}
	return le.Uint32(p[1:]), nil
}
func (c *Client) executeDevice(r deviceRequest) (DeviceSettings, error, bool) {
	v := r.change
	if v != nil {
		if !v.Confirm || v.Identity == "" {
			return DeviceSettings{}, errors.New("invalid or unconfirmed device change"), false
		}
		if (v.Policy == nil) != (v.ExpectedPolicy == nil) {
			return DeviceSettings{}, errors.New("fresh policy required"), false
		}
		if (v.RF == nil) != (v.ExpectedRF == nil) {
			return DeviceSettings{}, errors.New("fresh RF settings required"), false
		}
		switch {
		case v.RF != nil:
			if v.Position != nil || v.ExpectedPosition != nil || v.Policy != nil || v.SyncClock || v.Name != "" {
				return DeviceSettings{}, errors.New("ambiguous RF edit"), false
			}
		case v.Policy != nil:
			if v.Position != nil || v.ExpectedPosition != nil || v.SyncClock || v.Name != "" {
				return DeviceSettings{}, errors.New("ambiguous policy edit"), false
			}
		case v.Position != nil:
			if v.SyncClock || v.Name != "" || v.ExpectedPosition == nil || !v.Position.valid() || !v.ExpectedPosition.valid() {
				return DeviceSettings{}, errors.New("invalid position edit"), false
			}
		case v.SyncClock:
			if v.Name != "" || v.ExpectedPosition != nil {
				return DeviceSettings{}, errors.New("ambiguous clock edit"), false
			}
		default:
			if v.ExpectedPosition != nil || len(v.Name) == 0 || len(v.Name) > 31 || !utf8.ValidString(v.Name) || strings.ContainsRune(v.Name, 0) {
				return DeviceSettings{}, errors.New("invalid name edit"), false
			}
		}
	}
	s, e := c.freshSelf()
	if e != nil {
		return DeviceSettings{}, e, true
	}
	if v != nil {
		if v.Identity != s.Key || v.ExpectedName != s.Name {
			return DeviceSettings{}, errors.New("device identity or name changed; refresh before editing"), false
		}
		if v.RF != nil {
			if s.RF() != *v.ExpectedRF {
				return DeviceSettings{}, errors.New("RF settings changed; refresh before editing"), false
			}
			p, e := rfCommand(s.RF(), *v.RF, s.MaxPower)
			if e != nil {
				return DeviceSettings{}, e, false
			}
			// From FIRMWARE_VER_CODE 9 an omitted repeat byte disables client
			// repeat (MyMesh.cpp:1425-1438); resend the reported value instead.
			if p[0] == cmdSetRadioParams && c.Snapshot().Device.Version >= 9 {
				d, e := c.freshDevice()
				if e != nil {
					return DeviceSettings{}, e, true
				}
				if d.ClientRepeat == nil {
					return DeviceSettings{}, errors.New("client repeat state not reported"), false
				}
				// With client repeat on, the firmware rejects any frequency outside
				// its allowed repeat ranges (MyMesh.cpp:1430, 1017-1037); refuse
				// before the network proof is discarded.
				if *d.ClientRepeat {
					rp, e := c.exchange([]byte{cmdGetAllowedRepeatFq}, respAllowedRepeatFreq)
					if e != nil {
						return DeviceSettings{}, e, true
					}
					ranges, e := decodeRepeatFrequencies(rp)
					if e != nil {
						return DeviceSettings{}, e, true
					}
					if !inRanges(v.RF.FrequencyKHz, ranges) {
						return DeviceSettings{}, errors.New("client repeat is on and the new frequency is not an allowed repeat frequency; turn client repeat off first"), false
					}
				}
				p = modemCommand(*v.RF, *d.ClientRepeat)
			}
			// A modem edit may change the logical network. Discard the old
			// proof before sending even if the firmware later rejects it.
			if p[0] == 11 {
				c.mu.Lock()
				clear(c.networkSlots)
				c.s.Self.Network = ""
				c.mu.Unlock()
			}
			reply, e := c.exchange(p, 0, 1)
			if e != nil {
				return DeviceSettings{}, e, true
			}
			if reply[0] != 0 {
				return DeviceSettings{}, errors.New("radio rejected RF change"), false
			}
			s, e = c.freshSelf()
			if e != nil {
				return DeviceSettings{}, e, true
			}
			if s.RF() != *v.RF {
				return DeviceSettings{}, errors.New("RF readback mismatch; reconnect and verify"), true
			}
			clock, e := c.readClock()
			return DeviceSettings{Self: s, Clock: clock, Position: s.Position, RF: s.RF()}, e, e != nil
		}
		if v.Policy != nil {
			if s.Policy != *v.ExpectedPolicy {
				return DeviceSettings{}, errors.New("device policy changed; refresh before editing"), false
			}
			p, e := policyCommand(c.Snapshot().Device.Version, s.Policy, *v.Policy)
			if e != nil {
				return DeviceSettings{}, e, false
			}
			reply, e := c.exchange(p, 0, 1)
			if e != nil {
				return DeviceSettings{}, e, true
			}
			if reply[0] != 0 {
				return DeviceSettings{}, errors.New("radio rejected policy change"), false
			}
			s, e = c.freshSelf()
			if e != nil {
				return DeviceSettings{}, e, true
			}
			if s.Policy != *v.Policy {
				return DeviceSettings{}, errors.New("policy readback mismatch; refresh before retry"), false
			}
			clock, e := c.readClock()
			return DeviceSettings{Self: s, Clock: clock, Position: s.Position, RF: s.RF()}, e, e != nil
		}
		if v.Position != nil {
			if *v.ExpectedPosition != s.Position {
				return DeviceSettings{}, errors.New("advertised position changed; refresh before editing"), false
			}
			p, e := positionCommand(*v.Position)
			if e != nil {
				return DeviceSettings{}, e, false
			}
			reply, e := c.exchange(p, 0, 1)
			if e != nil {
				return DeviceSettings{}, e, true
			}
			if reply[0] != 0 {
				return DeviceSettings{}, errors.New("radio rejected position change"), false
			}
			s, e = c.freshSelf()
			if e != nil {
				return DeviceSettings{}, e, true
			}
			if s.Position != *v.Position {
				return DeviceSettings{}, errors.New("position readback mismatch"), false
			}
			clock, e := c.readClock()
			return DeviceSettings{Self: s, Clock: clock, Position: s.Position, RF: s.RF()}, e, e != nil
		}
		if v.SyncClock {
			now := time.Now().Unix()
			if now < 0 || now > int64(^uint32(0))-10 {
				return DeviceSettings{}, errors.New("host clock outside firmware range"), false
			}
			p := make([]byte, 5)
			p[0] = 6
			le.PutUint32(p[1:], uint32(now))
			reply, e := c.exchange(p, 0, 1)
			if e != nil {
				return DeviceSettings{}, e, true
			}
			if reply[0] != 0 {
				return DeviceSettings{}, errors.New("radio rejected clock change"), false
			}
			clock, e := c.readClock()
			if e != nil {
				return DeviceSettings{}, e, true
			}
			if int64(clock) < now || int64(clock) > time.Now().Unix()+2 {
				return DeviceSettings{}, errors.New("clock readback mismatch"), false
			}
			return DeviceSettings{Self: s, Clock: clock, Position: s.Position, RF: s.RF()}, nil, false
		}
		reply, e := c.exchange(append([]byte{8}, []byte(v.Name)...), 0, 1)
		if e != nil {
			return DeviceSettings{}, e, true
		}
		if reply[0] != 0 {
			return DeviceSettings{}, errors.New("radio rejected name change"), false
		}
		s, e = c.freshSelf()
		if e != nil {
			return DeviceSettings{}, e, true
		}
		if s.Name != v.Name {
			return DeviceSettings{}, errors.New("name readback mismatch"), false
		}
	}
	clock, e := c.readClock()
	return DeviceSettings{Self: s, Clock: clock, Position: s.Position, RF: s.RF()}, e, e != nil
}
