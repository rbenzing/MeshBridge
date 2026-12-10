package vault

import (
	"crypto/rand"
	"errors"
)

// Settings bundles use a distinct domain from portable key recovery. Header,
// salt and nonce are authenticated; size is bounded before key derivation.
const settingsMagic = "MBCFG001"
const settingsHeader = 36
const MaxSettingsPayload = 32 * 1024

func SealSettings(payload, password []byte) ([]byte, error) {
	if len(payload) == 0 || len(payload) > MaxSettingsPayload {
		return nil, errors.New("invalid settings bundle payload size")
	}
	header := make([]byte, settingsHeader)
	copy(header, settingsMagic)
	if _, err := rand.Read(header[8:]); err != nil {
		return nil, err
	}
	a, err := recoveryCipher(password, header[8:24])
	if err != nil {
		return nil, err
	}
	return a.Seal(header, header[24:36], payload, header), nil
}
func OpenSettings(bundle, password []byte) ([]byte, error) {
	if len(bundle) <= settingsHeader+16 || len(bundle) > settingsHeader+16+MaxSettingsPayload || string(bundle[:8]) != settingsMagic {
		return nil, errors.New("invalid settings bundle")
	}
	a, err := recoveryCipher(password, bundle[8:24])
	if err != nil {
		return nil, err
	}
	p, err := a.Open(nil, bundle[24:36], bundle[36:], bundle[:36])
	if err != nil {
		return nil, errors.New("settings backup authentication failed")
	}
	return p, nil
}
