package tool

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// maxMessageRunes caps each validation message so huge values do not flood the context.
const maxMessageRunes = 200

var (
	schemaCache sync.Map // string(schema bytes) -> *jsonschema.Schema
	printer     = message.NewPrinter(language.English)
)

func compileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	key := string(raw)
	if s, ok := schemaCache.Load(key); ok {
		return s.(*jsonschema.Schema), nil
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("input schema is empty")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("input schema is not valid JSON: %w", err)
	}
	obj, ok := doc.(map[string]any)
	if !ok || obj["type"] != "object" {
		return nil, errors.New(`input schema must be an object schema ("type": "object")`)
	}
	c := jsonschema.NewCompiler()
	const url = "mem://tool-schema.json"
	if err := c.AddResource(url, doc); err != nil {
		return nil, fmt.Errorf("input schema: %w", err)
	}
	s, err := c.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("input schema is invalid: %w", err)
	}
	schemaCache.Store(key, s)
	return s, nil
}

// ArgsError is a model-readable argument validation failure.
type ArgsError struct {
	Tool string
	// Problems lists one line per violation, e.g. "params.edits[0]: missing property 'oldText'".
	Problems []string
}

func (e *ArgsError) Error() string {
	return fmt.Sprintf("Invalid arguments for tool %q:\n- %s\nFix the arguments to match the tool's schema and call it again.",
		e.Tool, strings.Join(e.Problems, "\n- "))
}

// ValidateArgs checks args against spec.InputSchema. It returns nil or an *ArgsError.
// Values are never coerced and schema defaults are never applied (DECISIONS D-022).
func ValidateArgs(spec contract.ToolSpec, args json.RawMessage) error {
	s, err := compileSchema(spec.InputSchema)
	if err != nil {
		return &ArgsError{Tool: spec.Name, Problems: []string{"the tool's own schema is broken: " + err.Error()}}
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(args))
	if err != nil {
		return &ArgsError{Tool: spec.Name, Problems: []string{"arguments are not valid JSON: " + err.Error()}}
	}
	err = s.Validate(inst)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return &ArgsError{Tool: spec.Name, Problems: []string{err.Error()}}
	}
	var problems []string
	collectLeaves(ve, &problems)
	return &ArgsError{Tool: spec.Name, Problems: problems}
}

func collectLeaves(e *jsonschema.ValidationError, out *[]string) {
	if len(e.Causes) > 0 {
		for _, c := range e.Causes {
			collectLeaves(c, out)
		}
		return
	}
	*out = append(*out, instancePath(e.InstanceLocation)+": "+truncateRunes(e.ErrorKind.LocalizedString(printer), maxMessageRunes))
}

// instancePath renders ["edits","0","oldText"] as params.edits[0].oldText.
func instancePath(loc []string) string {
	var sb strings.Builder
	sb.WriteString("params")
	for _, p := range loc {
		if _, err := strconv.Atoi(p); err == nil {
			sb.WriteString("[" + p + "]")
		} else {
			sb.WriteString("." + p)
		}
	}
	return sb.String()
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}
