package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// peekString returns the string value of a top-level field of a JSON object.
func peekString(data []byte, field string) (string, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return "", err
	}
	if obj == nil {
		return "", errors.New("not a JSON object")
	}
	raw, ok := obj[field]
	if !ok {
		return "", fmt.Errorf("missing %q field", field)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("%q field must be a string", field)
	}
	return s, nil
}

// isJSONObject reports whether raw is a JSON object (after leading whitespace).
func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimLeft(raw, " \t\r\n")
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(raw)
}

// marshalTagged encodes v (a struct without its own MarshalJSON) as a JSON object whose
// first field is key: tag.
func marshalTagged(key, tag string, v any) ([]byte, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(body) < 2 || body[0] != '{' {
		return nil, fmt.Errorf("marshalTagged: %T does not encode as an object", v)
	}
	head, err := json.Marshal(map[string]string{key: tag})
	if err != nil {
		return nil, err
	}
	if string(body) == "{}" {
		return head, nil
	}
	out := make([]byte, 0, len(head)+len(body))
	out = append(out, head[:len(head)-1]...) // {"key":"tag"
	out = append(out, ',')
	out = append(out, body[1:]...)
	return out, nil
}
