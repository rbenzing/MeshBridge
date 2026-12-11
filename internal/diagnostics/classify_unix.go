//go:build !windows

package diagnostics

import "syscall"

// errnoTable maps POSIX error numbers returned by open/read on a tty to
// troubleshooting codes (errno(3)).
var errnoTable = []struct {
	errno syscall.Errno
	code  string
}{
	{syscall.EBUSY, connPortInUse},
	{syscall.EACCES, connAccessDenied},
	{syscall.EPERM, connAccessDenied},
	{syscall.ENOENT, connNotFound},
	{syscall.ENODEV, connGone},
	{syscall.ENXIO, connGone},
	{syscall.EIO, connGone},
	{syscall.ETIMEDOUT, connTimeout},
}
