//go:build windows

package execenv

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isSharingViolation reports a Windows "file in use" error.
func isSharingViolation(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
