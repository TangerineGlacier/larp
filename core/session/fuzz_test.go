package session

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzOpenFile: a corrupt or hostile session file never panics the loader; it either
// fails with an error or yields a session whose context can be built.
func FuzzOpenFile(f *testing.F) {
	header := `{"type":"session","version":3,"id":"s1","timestamp":"2026-11-12T10:00:00.000Z","cwd":"/r"}` + "\n"
	f.Add([]byte(header))
	f.Add([]byte(header + `{"type":"message","id":"e1","parentId":null,"timestamp":2,"message":{"role":"user","id":"u","timestamp":2,"content":[{"type":"text","text":"hi"}]}}` + "\n"))
	f.Add([]byte(header + `{"type":"compaction","id":"e2","parentId":"e1","timestamp":3,"summary":"s","firstKeptEntryId":"e9","systemMessage":{"role":"system","timestamp":1,"sections":{"a":"x"}}}` + "\n"))
	f.Add([]byte(header + `{"type":"branch","id":"e3","parentId":"e3","timestamp":4}` + "\n"))
	f.Add([]byte(header + `{"type":"custom_message","id":"e4","parentId":"e1","timestamp":5,"customType":"n","content":"c","display":true}` + "\n"))
	f.Add([]byte(header + `{"type":"branch_summary","id":"e5","parentId":"e4","timestamp":6,"fromId":"e1","summary":"s"}` + "\n"))
	f.Add([]byte(`{"type":"session","version":99}` + "\n"))
	f.Add([]byte("not json\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		p := filepath.Join(dir, "s.jsonl")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := NewJSONL(dir, Options{}).OpenFile(bg, p)
		if err != nil {
			return
		}
		_, _, _ = s.BuildContext()
		_ = s.Entries()
	})
}
