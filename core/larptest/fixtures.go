package larptest

import (
	"bufio"
	"bytes"
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/sreevatsansridhar/larp/core/contract"
)

//go:embed testdata/streams/*.jsonl
var streamFiles embed.FS

// FixtureNames returns the names of the recorded fixture streams, sorted:
// abort_mid_tool, bash_streaming, parallel_tools, provider_error, text_reply.
func FixtureNames() []string {
	entries, err := streamFiles.ReadDir("testdata/streams")
	if err != nil {
		panic(err) // embedded at build time; cannot fail
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, strings.TrimSuffix(e.Name(), ".jsonl"))
	}
	sort.Strings(names)
	return names
}

// FixtureStreamJSONL returns the raw JSON lines of a fixture stream, for UIs that consume
// the wire format directly.
func FixtureStreamJSONL(name string) ([]byte, error) {
	data, err := streamFiles.ReadFile(path.Join("testdata/streams", name+".jsonl"))
	if err != nil {
		return nil, fmt.Errorf("unknown fixture stream %q (have %v)", name, FixtureNames())
	}
	return data, nil
}

// FixtureStream returns a recorded event stream that satisfies every ordering guarantee
// in docs/events.md. UI work can start from these before a live engine is available.
// It panics if name is unknown; see FixtureNames.
func FixtureStream(name string) []contract.Event {
	data, err := FixtureStreamJSONL(name)
	if err != nil {
		panic(err)
	}
	events, err := DecodeEventLines(data)
	if err != nil {
		panic(fmt.Sprintf("fixture %s: %v", name, err))
	}
	return events
}

// DecodeEventLines decodes newline-delimited JSON events (blank lines are skipped).
func DecodeEventLines(data []byte) ([]contract.Event, error) {
	var events []contract.Event
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	line := 0
	for sc.Scan() {
		line++
		text := bytes.TrimSpace(sc.Bytes())
		if len(text) == 0 {
			continue
		}
		e, err := contract.UnmarshalEvent(text)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		events = append(events, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return events, nil
}
