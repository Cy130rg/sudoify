package tellai

import (
	"os"
	"syscall"
	"unsafe"
)

const fread = 1

func flushInput(f *os.File) error {
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var errno syscall.Errno
	if ctrlErr := raw.Control(func(fd uintptr) {
		flags := int32(fread)
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCFLUSH), uintptr(unsafe.Pointer(&flags)))
	}); ctrlErr != nil {
		return ctrlErr
	}
	if errno != 0 {
		return errno
	}
	return nil
}
