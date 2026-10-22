package builtin

import (
	"strings"

	udiff "github.com/aymanbagabas/go-udiff"

	"github.com/sreevatsansridhar/larp/core/tool"
)

// maxDiffBytes caps the diff kept in Details so a huge rewrite cannot bloat the event stream.
const maxDiffBytes = 64 << 10

// unifiedDiff returns a unified diff of a file's old and new content (line endings
// normalized for readability) and whether it was cut to maxDiffBytes.
func unifiedDiff(show string, oldContent, newContent []byte) (string, bool) {
	oldText := tool.NormalizeNewlines(string(oldContent))
	newText := tool.NormalizeNewlines(string(newContent))
	d := udiff.Unified("a/"+show, "b/"+show, oldText, newText)
	if len(d) <= maxDiffBytes {
		return d, false
	}
	cut := tool.CutUTF8(d, maxDiffBytes)
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i+1]
	}
	return cut + "[diff truncated]\n", true
}
