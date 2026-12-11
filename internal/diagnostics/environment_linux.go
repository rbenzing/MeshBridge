//go:build linux

package diagnostics

import (
	"context"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/rbenzing/meshbridge/internal/transport"
)

// platformDevices lists USB serial device nodes (transport.Discover) and adds
// the bound driver, the node's group and mode, and whether this process may
// open it for reading and writing (access(2); nothing is opened).
func platformDevices(ctx context.Context) ([]SerialAdapter, []BluetoothAdapter, bool, error) {
	devs, err := transport.Discover(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	out := []SerialAdapter{}
	for _, d := range devs {
		if strings.HasPrefix(d.Address, "/dev/ttyS") && d.VID == "" {
			continue // on-board UARTs, not USB radios
		}
		out = append(out, linuxAdapter(d, nodeInfo(d.Address)))
	}
	return out, nil, false, nil
}

type node struct {
	mode, group, driver string
	accessible          *bool
}

func nodeInfo(path string) node {
	var n node
	if fi, err := os.Stat(path); err == nil {
		n.mode = fi.Mode().Perm().String()
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			n.group = strconv.FormatUint(uint64(st.Gid), 10)
			if g, err := user.LookupGroupId(n.group); err == nil {
				n.group = g.Name
			}
		}
		ok := syscall.Access(path, 0x4|0x2) == nil // R_OK|W_OK
		n.accessible = &ok
	}
	if l, err := filepath.EvalSymlinks("/sys/class/tty/" + filepath.Base(path) + "/device/driver"); err == nil {
		n.driver = filepath.Base(l)
	}
	return n
}

func linuxAdapter(d transport.Device, n node) SerialAdapter {
	a := SerialAdapter{Port: d.Address, Name: d.Name, VID: d.VID, PID: d.PID, Driver: n.driver, DriverBound: n.driver != "",
		Mode: n.mode, Group: n.group, Accessible: n.accessible}
	a.Bridge = Bridge(d.VID, d.PID, n.driver)
	return a
}
