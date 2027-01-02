package tellai

import (
	"os"
	"syscall"
)

const (
	ioctlTCFLSH = 0x540b
	tciflush    = 0
)

func flushInput(f *os.File) error {
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var errno syscall.Errno
	if ctrlErr := raw.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, ioctlTCFLSH, tciflush)
	}); ctrlErr != nil {
		return ctrlErr
	}
	if errno != 0 {
		return errno
	}
	return nil
}
