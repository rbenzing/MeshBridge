//go:build windows

package diagnostics

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

// platformDevices lists the present devices of every class from SetupAPI and the Configuration Manager,
// so a bridge chip without a driver, which has no Ports class yet, is seen. It only reads what Windows
// already knows: no device is opened.
func platformDevices(ctx context.Context) ([]SerialAdapter, []BluetoothAdapter, bool, error) {
	set, err := windows.SetupDiGetClassDevsEx(nil, "", 0, windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return nil, nil, false, fmt.Errorf("list devices: %w", err)
	}
	defer set.Close()
	var list []pnpDevice
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, false, err
		}
		info, err := set.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			break
		}
		if err != nil {
			return nil, nil, false, fmt.Errorf("list devices: %w", err)
		}
		if d, ok := readPnP(set, info); ok {
			list = append(list, d)
		}
	}
	serial, bt := classifyPnP(list)
	return serial, bt, true, nil
}

// readPnP reads one device. It reports false for a device that was removed while the list was read.
func readPnP(set windows.DevInfo, info *windows.DevInfoData) (pnpDevice, bool) {
	// A device without the property (no driver, so no class or service) gives an empty text.
	text := func(p windows.SPDRP) string {
		v, err := set.DeviceRegistryProperty(info, p)
		if err != nil {
			return ""
		}
		s, _ := v.(string)
		return s
	}
	id, err := set.DeviceInstanceID(info)
	if err != nil {
		return pnpDevice{}, false
	}
	var status, problem uint32
	if err := windows.CM_Get_DevNode_Status(&status, &problem, info.DevInst, 0); err != nil {
		return pnpDevice{}, false
	}
	if status&windows.DN_HAS_PROBLEM == 0 {
		problem = 0
	}
	name := text(windows.SPDRP_FRIENDLYNAME)
	if name == "" {
		name = text(windows.SPDRP_DEVICEDESC)
	}
	return pnpDevice{Name: name, InstanceID: id, Class: text(windows.SPDRP_CLASS), Service: text(windows.SPDRP_SERVICE), Problem: int(problem)}, true
}
