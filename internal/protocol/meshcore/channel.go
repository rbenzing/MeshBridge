package meshcore

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// ChannelInfo intentionally excludes the secret, even from JSON and logs.
type ChannelInfo struct {
	Index         byte   `json:"index"`
	Name          string `json:"name"`
	KeyConfigured bool   `json:"keyConfigured"`
	Revision      string `json:"revision"`
}
type ChannelChange struct {
	Index            byte   `json:"index"`
	Name             string `json:"name"`
	Secret           string `json:"secret"`
	Delete           bool   `json:"delete"`
	Confirm          bool   `json:"confirm"`
	ExpectedName     string `json:"expectedName"`
	Revision         string `json:"revision"`
	ExpectedIdentity string `json:"-"`
}
type channelRequest struct {
	index    byte
	change   *ChannelChange
	result   chan channelResult
	capture  *[16]byte
	identity string
}
type channelResult struct {
	info ChannelInfo
	err  error
}

func decodeChannel(p []byte, index byte) (ChannelInfo, error) {
	if len(p) != 50 || p[0] != 0x12 || p[1] != index {
		return ChannelInfo{}, errors.New("invalid channel response or mismatched index")
	}
	name := bytes.TrimRight(p[2:34], "\x00")
	if !utf8.Valid(name) || bytes.IndexByte(name, 0) >= 0 {
		return ChannelInfo{}, errors.New("invalid channel name")
	}
	return ChannelInfo{Index: index, Name: string(name), KeyConfigured: !bytes.Equal(p[34:50], make([]byte, 16))}, nil
}
func channelCommand(v ChannelChange, max byte) ([]byte, error) {
	if !v.Confirm || v.Index >= max {
		return nil, errors.New("confirmation and valid channel index required")
	}
	p := make([]byte, 50)
	p[0] = 0x20
	p[1] = v.Index
	if v.Delete {
		if v.Name != "" || v.Secret != "" || v.Index == 0 {
			return nil, errors.New("deletion requires empty name and key; primary channel deletion prohibited")
		}
		return p, nil
	}
	if len(v.Name) == 0 || len(v.Name) > 32 || !utf8.ValidString(v.Name) || strings.ContainsRune(v.Name, 0) {
		return nil, errors.New("channel name must be 1–32 UTF-8 bytes without NUL")
	}
	key, e := hex.DecodeString(v.Secret)
	if e != nil || len(key) != 16 || bytes.Equal(key, make([]byte, 16)) {
		return nil, errors.New("nonzero 16-byte channel secret required (32 hex characters)")
	}
	copy(p[2:34], v.Name)
	copy(p[34:], key)
	clear(key)
	return p, nil
}
func (c *Client) Channel(index byte) (ChannelInfo, error) {
	return c.channelRequest(channelRequest{index: index})
}

// ReadChannelForBackup is an internal secret-bearing read. Never expose its key
// through JSON, logs or the ordinary Channel API.
func (c *Client) ReadChannelForBackup(index byte, identity string) (ChannelInfo, [16]byte, error) {
	key := new([16]byte)
	if identity == "" {
		return ChannelInfo{}, [16]byte{}, errors.New("missing backup radio identity")
	}
	info, err := c.channelRequest(channelRequest{index: index, capture: key, identity: identity})
	if err != nil {
		return ChannelInfo{}, [16]byte{}, err
	}
	out := *key
	clear(key[:])
	return info, out, nil
}
func (c *Client) SetChannel(v ChannelChange) (ChannelInfo, error) {
	return c.channelRequest(channelRequest{index: v.Index, change: &v})
}
func (c *Client) channelRequest(r channelRequest) (ChannelInfo, error) {
	if !c.Snapshot().Ready {
		return ChannelInfo{}, errors.New("MeshCore not synchronized")
	}
	r.result = make(chan channelResult, 1)
	select {
	case c.channels <- r:
	case <-c.done:
		return ChannelInfo{}, errClosed
	case <-c.stop:
		return ChannelInfo{}, errClosed
	case <-time.After(2 * time.Second):
		return ChannelInfo{}, errors.New("radio busy")
	}
	select {
	case v := <-r.result:
		return v.info, v.err
	case <-c.done:
		return ChannelInfo{}, errors.New("channel operation interrupted; read settings before retrying")
	case <-time.After(25 * time.Second):
		_ = c.Close() // prevent late completion from being confused with a subsequent operation
		return ChannelInfo{}, errors.New("channel outcome uncertain; reconnect and verify")
	}
}
func (c *Client) executeChannel(r channelRequest) (ChannelInfo, error, bool) {
	max := c.Snapshot().Device.MaxChannels
	if r.index >= max {
		return ChannelInfo{}, errors.New("channel out of range"), false
	}
	identity := r.identity
	if r.change != nil {
		identity = r.change.ExpectedIdentity
	}
	if identity != "" {
		s, err := c.freshSelf()
		if err != nil {
			return ChannelInfo{}, err, true
		}
		if s.Key != identity {
			return ChannelInfo{}, errors.New("channel radio identity changed"), false
		}
	}
	var command []byte
	if r.change != nil {
		var e error
		command, e = channelCommand(*r.change, max)
		if e != nil {
			return ChannelInfo{}, e, false
		}
		defer clear(command)
	}
	read := func() ([]byte, ChannelInfo, error, bool) {
		p, e := c.exchange([]byte{0x1f, r.index}, 0x12, 1)
		if e != nil {
			return nil, ChannelInfo{}, e, true
		}
		if p[0] == 1 {
			c.invalidateNetworkChannel(r.index)
			return nil, ChannelInfo{}, errors.New("radio rejected channel read"), false
		}
		v, e := decodeChannel(p, r.index)
		if e == nil {
			c.rememberNetworkChannel(r.index, p)
			mac := hmac.New(sha256.New, c.channelKey[:])
			mac.Write(p)
			v.Revision = hex.EncodeToString(mac.Sum(nil))
		}
		return p, v, e, e != nil
	}
	before, info, e, fatal := read()
	if before != nil {
		defer clear(before)
	}
	if e == nil && r.capture != nil {
		copy(r.capture[:], before[34:50])
	}
	if e != nil || r.change == nil {
		return info, e, fatal
	}
	if info.Name != r.change.ExpectedName || subtle.ConstantTimeCompare([]byte(info.Revision), []byte(r.change.Revision)) != 1 {
		return info, errors.New("channel changed or session restarted; refresh before editing"), false
	}
	c.invalidateNetworkChannel(r.index)
	reply, e := c.exchange(command, 0, 1)
	if e != nil {
		return ChannelInfo{}, e, true
	}
	if reply[0] == 1 {
		return info, errors.New("radio rejected channel change"), false
	}
	after, actual, e, fatal := read()
	if after != nil {
		defer clear(after)
	}
	if e != nil {
		return ChannelInfo{}, errors.New("write accepted but readback failed; verify before retry"), fatal
	}
	if actual.Name != r.change.Name || subtle.ConstantTimeCompare(after[34:50], command[34:50]) != 1 {
		return actual, errors.New("channel readback mismatch; verify radio settings"), false
	}
	return actual, nil, false
}
