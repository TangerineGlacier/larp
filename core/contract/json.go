package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// peekString returns the string value of a top-level field ("type" or "role") of a JSON
// object. It decodes into a one-field struct, so large sibling values are skipped rather
// than copied (this matters for big session files).
func peekString(data []byte, field string) (string, error) {
	var (
		v   *string
		err error
	)
	switch field {
	case "type":
		var probe struct {
			V *string `json:"type"`
		}
		err, v = json.Unmarshal(data, &probe), probe.V
	case "role":
		var probe struct {
			V *string `json:"role"`
		}
		err, v = json.Unmarshal(data, &probe), probe.V
	default:
		return "", fmt.Errorf("peekString: unsupported field %q", field)
	}
	if err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) && te.Field == field {
			return "", fmt.Errorf("%q field must be a string", field)
		}
		if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			return "", errors.New("not a JSON object")
		}
		return "", err
	}
	if v == nil {
		if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			return "", errors.New("not a JSON object")
		}
		return "", fmt.Errorf("missing %q field", field)
	}
	return *v, nil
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
