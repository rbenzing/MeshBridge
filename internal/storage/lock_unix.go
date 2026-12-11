//go:build unix

package storage

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// osProcessStart is field 22 of /proc/<pid>/stat (start time in clock ticks
// since boot) on Linux, "" elsewhere.
func osProcessStart(pid int) (string, error) {
	if runtime.GOOS != "linux" {
		return "", nil
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", err
	}
	// The command name (field 2) may contain spaces; fields follow its ')'.
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return "", errors.New("unparseable process status")
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 20 {
		return "", errors.New("unparseable process status")
	}
	return f[19], nil
}

func osProcessAlive(pid int, start string) (bool, error) {
	err := syscall.Kill(pid, 0)
	if err != nil && !errors.Is(err, syscall.EPERM) {
		if errors.Is(err, syscall.ESRCH) {
			return false, nil
		}
		return false, err
	}
	if start != "" {
		if now, err := osProcessStart(pid); err == nil && now != "" && now != start {
			return false, nil // the PID was reused by another process
		}
	}
	return true, nil
}

func osLiveMeshBridge() (bool, error) {
	if runtime.GOOS != "linux" {
		return false, errors.New("listing processes is not implemented on " + runtime.GOOS)
	}
	dirs, err := filepath.Glob("/proc/[0-9]*/comm")
	if err != nil || len(dirs) == 0 {
		return false, errors.New("/proc is not available")
	}
	self := strconv.Itoa(os.Getpid())
	for _, p := range dirs {
		if filepath.Base(filepath.Dir(p)) == self {
			continue
		}
		if b, err := os.ReadFile(p); err == nil && isMeshBridge(strings.TrimSpace(string(b))) {
			return true, nil
		}
	}
	return false, nil
}
