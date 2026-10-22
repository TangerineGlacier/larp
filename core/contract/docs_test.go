package contract

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var jsonBlock = regexp.MustCompile("(?s)```json\n(.*?)```")

func readDoc(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../docs/" + name)
	if err != nil {
		t.Fatalf("read docs/%s: %v", name, err)
	}
	return string(data)
}

// TestEventsDocExamplesAreValid keeps docs/events.md honest: every JSON example must decode
// as an event of the type documented in its section, and every event type must have a
// section.
func TestEventsDocExamplesAreValid(t *testing.T) {
	doc := readDoc(t, "events.md")
	sections := strings.Split(doc, "\n### `")
	documented := map[EventType]bool{}
	examples := 0
	for _, sec := range sections[1:] {
		name, _, _ := strings.Cut(sec, "`")
		typ := EventType(name)
		documented[typ] = true
		blocks := jsonBlock.FindAllStringSubmatch(sec, -1)
		if len(blocks) == 0 {
			t.Errorf("section %s has no JSON example", name)
		}
		for _, b := range blocks {
			examples++
			e, err := UnmarshalEvent([]byte(b[1]))
			if err != nil {
				t.Errorf("section %s: example does not decode: %v\n%s", name, err, b[1])
				continue
			}
			if e.Type() != typ {
				t.Errorf("section %s contains a %s example", name, e.Type())
			}
		}
	}
	for typ := range eventFactories {
		if !documented[typ] {
			t.Errorf("event type %s is not documented in docs/events.md", typ)
		}
	}
	if examples < len(eventFactories) {
		t.Errorf("only %d examples for %d event types", examples, len(eventFactories))
	}
}

// TestContractsDocMessageExamplesAreValid checks the JSON message examples in contracts.md.
func TestContractsDocMessageExamplesAreValid(t *testing.T) {
	doc := readDoc(t, "contracts.md")
	blocks := jsonBlock.FindAllStringSubmatch(doc, -1)
	if len(blocks) == 0 {
		t.Fatal("contracts.md has no JSON examples")
	}
	for _, b := range blocks {
		if _, err := UnmarshalMessage([]byte(b[1])); err != nil {
			t.Errorf("contracts.md example does not decode as a message: %v\n%s", err, b[1])
		}
	}
}
