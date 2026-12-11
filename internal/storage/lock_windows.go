//go:build windows

package storage

import (
	"errors"
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

const (
	processQueryLimitedInformation = 0x1000
	stillActive                    = 259
)

// osProcessStart is the process creation time (FILETIME, 100 ns units).
func osProcessStart(pid int) (string, error) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(h)
	var creation, exit, kernel, user syscall.Filetime
	if err = syscall.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return "", err
	}
	return strconv.FormatInt(creation.Nanoseconds(), 10), nil
}

func osProcessAlive(pid int, start string) (bool, error) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			return true, nil // exists, owned by another account
		}
		if errors.Is(err, syscall.Errno(87)) { // ERROR_INVALID_PARAMETER: no such process
			return false, nil
		}
		return false, err
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err = syscall.GetExitCodeProcess(h, &code); err != nil {
		return false, err
	}
	if code != stillActive {
		return false, nil
	}
	if start != "" {
		if now, err := osProcessStart(pid); err == nil && now != start {
			return false, nil // the PID was reused by another process
		}
	}
	return true, nil
}

func osLiveMeshBridge() (bool, error) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	self := uint32(os.Getpid())
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if e.ProcessID != self && isMeshBridge(syscall.UTF16ToString(e.ExeFile[:])) {
			return true, nil
		}
	}
	if errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
		return false, nil
	}
	return false, err
}
