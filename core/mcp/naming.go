package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
)

// maxToolName is the longest tool name providers accept ([A-Za-z0-9_-]{1,64}).
const maxToolName = 64

var notNameChar = regexp.MustCompile(`[^A-Za-z0-9_]`)

// ToolName is pi's name for a server's tool: mcp__<server>__<tool> with every character but
// [A-Za-z0-9_] turned into "_". A name longer than 64 characters, or one taken by another
// tool (two tools can sanitize to the same name), ends in "_" and 8 hex digits of a hash of
// the server and tool instead.
func ToolName(server, tool string, taken func(string) bool) string {
	name := notNameChar.ReplaceAllString("mcp__"+server+"__"+tool, "_")
	if len(name) <= maxToolName && !taken(name) {
		return name
	}
	sum := sha256.Sum256([]byte(server + "\x00" + tool))
	hash := hex.EncodeToString(sum[:])[:8]
	return name[:min(len(name), maxToolName-len(hash)-1)] + "_" + hash
}
