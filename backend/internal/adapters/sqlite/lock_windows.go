package sqlite

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

const errSharingViolation = syscall.Errno(32)

// Opening with no share mode makes every other open of the file fail until the handle closes.
func tryLock(path string) (io.Closer, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, fmt.Errorf("reading the lock path: %w", err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if errors.Is(err, errSharingViolation) {
		return nil, errLockBusy
	}
	if err != nil {
		return nil, fmt.Errorf("opening the lock file: %w", err)
	}
	return os.NewFile(uintptr(handle), path), nil
}
