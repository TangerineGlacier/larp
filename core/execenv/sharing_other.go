//go:build !windows

package execenv

// isSharingViolation is a Windows-only condition.
func isSharingViolation(error) bool { return false }
