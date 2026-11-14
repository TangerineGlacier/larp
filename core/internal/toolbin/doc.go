// Package toolbin finds ripgrep and fd, and downloads pinned, checksum-verified releases of them
// when the machine has none (D-059). The grep and find tools use the result; when it fails they
// fall back to the Go search backend.
package toolbin
