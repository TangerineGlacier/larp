package contract

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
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

// TestRPCDocExamplesAreValid checks that each JSON example in rpc.md is a server line or an
// AgentState or SessionStats with no unknown fields.
func TestRPCDocExamplesAreValid(t *testing.T) {
	doc := readDoc(t, "rpc.md")
	blocks := jsonBlock.FindAllStringSubmatch(doc, -1)
	if len(blocks) < 2 {
		t.Fatalf("rpc.md has %d JSON examples", len(blocks))
	}
	for _, b := range blocks {
		if _, err := UnmarshalRPCOutLine([]byte(b[1])); err == nil {
			continue
		}
		var err error
		for _, into := range []any{&AgentState{}, &SessionStats{}} {
			dec := json.NewDecoder(strings.NewReader(b[1]))
			dec.DisallowUnknownFields()
			if err = dec.Decode(into); err == nil {
				break
			}
		}
		if err != nil {
			t.Errorf("rpc.md example is neither a server line, an AgentState nor a SessionStats: %v\n%s", err, b[1])
		}
	}
}

// TestEveryExportedTypeIsDocumented checks that each exported type of this package is named
// in contracts.md, events.md, or rpc.md.
func TestEveryExportedTypeIsDocumented(t *testing.T) {
	docs := readDoc(t, "contracts.md") + readDoc(t, "events.md") + readDoc(t, "rpc.md")
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				name := spec.(*ast.TypeSpec).Name.Name
				if ast.IsExported(name) && !regexp.MustCompile(`\b`+name+`\b`).MatchString(docs) {
					t.Errorf("exported type %s is not mentioned in docs/contracts.md, events.md, or rpc.md", name)
				}
			}
		}
	}
}
