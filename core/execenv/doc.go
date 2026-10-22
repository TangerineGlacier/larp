// Package execenv provides the local execution backend for tools (filesystem access,
// atomic writes, process execution with process-tree kill) and the FileTracker used for
// stale-write protection. It is one of only two packages allowed to touch the OS directly.
package execenv
