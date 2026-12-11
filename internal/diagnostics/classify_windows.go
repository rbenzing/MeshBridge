//go:build windows

package diagnostics

import "syscall"

// errnoTable maps Win32 system error codes returned by CreateFile/ReadFile on
// a COM port (Microsoft System Error Codes) to troubleshooting codes.
var errnoTable = []struct {
	errno syscall.Errno
	code  string
}{
	{2, connNotFound},   // ERROR_FILE_NOT_FOUND
	{3, connNotFound},   // ERROR_PATH_NOT_FOUND
	{5, connPortInUse},  // ERROR_ACCESS_DENIED: a COM port opened by another process
	{32, connPortInUse}, // ERROR_SHARING_VIOLATION
	{21, connGone},      // ERROR_NOT_READY
	{22, connGone},      // ERROR_BAD_COMMAND: device removed while open
	{31, connGone},      // ERROR_GEN_FAILURE: device removed while open
	{995, connGone},     // ERROR_OPERATION_ABORTED
	{1167, connGone},    // ERROR_DEVICE_NOT_CONNECTED
	{121, connTimeout},  // ERROR_SEM_TIMEOUT
}
