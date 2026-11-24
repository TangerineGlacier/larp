package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
)

// hookKeys are the keys a hook's object may have.
var hookKeys = []string{"mode", "tiers", "floors", "thresholds", "timeout", "actions", "questions"}

// questionKeys are the keys a question's object may have.
var questionKeys = []string{"enabled", "floors"}

// Parse reads one policy file. data is the file's content and name is used in errors. Unknown
// keys, bad values and tiers that are not in backends are errors that name the file; an
// unknown key also names its line.
func Parse(name string, data []byte, backends []string) (Policy, error) {
	if err := checkKeys(name, data); err != nil {
		return Policy{}, err
	}
	var p Policy
	if err := json.Unmarshal(data, &p); err != nil {
		return Policy{}, jsonError(name, data, err)
	}
	for _, h := range sortedHooks(p.Hooks) {
		if err := checkHook(p.Hooks[h], backends); err != nil {
			return Policy{}, fmt.Errorf("%s: hooks.%s: %w", name, h, err)
		}
	}
	return p, nil
}

func sortedHooks(m map[Hook]HookPolicy) []Hook {
	hs := make([]Hook, 0, len(m))
	for h := range m {
		hs = append(hs, h)
	}
	slices.Sort(hs)
	return hs
}

func checkHook(h HookPolicy, backends []string) error {
	if h.Mode != "" && h.Mode.rank() < 0 {
		return fmt.Errorf("mode %q is not off, shadow or on", h.Mode)
	}
	for i, t := range h.Tiers {
		if !slices.Contains(backends, t) {
			return fmt.Errorf("tiers[%d]: unknown backend %q%s", i, t, knownBackends(backends))
		}
	}
	if len(h.Floors) > 0 && h.Tiers != nil && len(h.Floors) > len(h.Tiers) {
		return fmt.Errorf("%d floors for %d tiers", len(h.Floors), len(h.Tiers))
	}
	for i, f := range h.Floors {
		if !unit(f) {
			return fmt.Errorf("floors[%d] is %v, not in [0, 1]", i, f)
		}
	}
	for k, v := range h.Thresholds {
		if !unit(v) {
			return fmt.Errorf("thresholds.%s is %v, not in [0, 1]", k, v)
		}
	}
	if h.Timeout < 0 {
		return fmt.Errorf("timeout %s is negative", time.Duration(h.Timeout))
	}
	for mode, byClass := range h.Actions {
		for class, a := range byClass {
			if a.looseness() < 0 {
				return fmt.Errorf("actions.%s.%s: %q is not allow, ask or block", mode, class, a)
			}
		}
	}
	for _, q := range slices.Sorted(maps.Keys(h.Questions)) {
		qp := h.Questions[q]
		if h.Tiers != nil && len(qp.Floors) > len(h.Tiers) {
			return fmt.Errorf("questions.%s: %d floors for %d tiers", q, len(qp.Floors), len(h.Tiers))
		}
		for i, f := range qp.Floors {
			if !unit(f) {
				return fmt.Errorf("questions.%s.floors[%d] is %v, not in [0, 1]", q, i, f)
			}
		}
	}
	return nil
}

func unit(x float64) bool { return x >= 0 && x <= 1 }

func knownBackends(backends []string) string {
	if len(backends) == 0 {
		return " (settings.json defines no decide.backends)"
	}
	b := slices.Clone(backends)
	slices.Sort(b)
	return " (defined: " + strings.Join(b, ", ") + ")"
}

// checkKeys walks the JSON and rejects keys the format does not have: at the top level, in
// "hooks", and in each hook's object. Deeper keys (threshold names, action classes) are free.
// It reports syntax errors with a line number too.
func checkKeys(name string, data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	w := walker{name: name, data: data, dec: dec}
	if err := w.value(nil); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			return jsonError(name, data, err)
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			if len(bytes.TrimSpace(data)) == 0 {
				return fmt.Errorf("%s: the file is empty", name)
			}
			return fmt.Errorf("%s:%d: unexpected end of file", name, lineAt(data, int64(len(data))))
		}
		return err
	}
	return nil
}

type walker struct {
	name string
	data []byte
	dec  *json.Decoder
}

func (w *walker) allowed(path []string) []string {
	switch len(path) {
	case 0:
		return []string{"hooks"}
	case 1:
		if path[0] != "hooks" {
			return nil
		}
		hs := make([]string, len(Hooks))
		for i, h := range Hooks {
			hs[i] = string(h)
		}
		return hs
	case 2:
		if path[0] == "hooks" {
			return hookKeys
		}
	case 4:
		if path[0] == "hooks" && path[2] == "questions" {
			return questionKeys
		}
	}
	return nil
}

func (w *walker) value(path []string) error {
	tok, err := w.dec.Token()
	if err != nil {
		return err
	}
	switch tok {
	case json.Delim('{'):
		for w.dec.More() {
			kt, err := w.dec.Token()
			if err != nil {
				return err
			}
			key, _ := kt.(string)
			if allowed := w.allowed(path); allowed != nil && !slices.Contains(allowed, key) {
				line := 1 + bytes.Count(w.data[:w.dec.InputOffset()], []byte("\n"))
				where := "the file"
				if len(path) > 0 {
					where = strings.Join(path, ".")
				}
				return fmt.Errorf("%s:%d: unknown key %q in %s (allowed: %s)", w.name, line, key, where, strings.Join(allowed, ", "))
			}
			if err := w.value(append(slices.Clone(path), key)); err != nil {
				return err
			}
		}
		_, err := w.dec.Token() // the closing brace
		return err
	case json.Delim('['):
		for w.dec.More() {
			if err := w.value(append(slices.Clone(path), "[]")); err != nil {
				return err
			}
		}
		_, err := w.dec.Token()
		return err
	}
	return nil
}

// jsonError adds the line of a JSON error's offset.
func jsonError(name string, data []byte, err error) error {
	var offset int64 = -1
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &se):
		offset = se.Offset
	case errors.As(err, &te):
		offset = te.Offset
		if te.Field != "" {
			return fmt.Errorf("%s:%d: %s: expected %s, got %s", name, lineAt(data, offset), te.Field, te.Type, te.Value)
		}
	}
	if offset >= 0 {
		return fmt.Errorf("%s:%d: %w", name, lineAt(data, offset), err)
	}
	return fmt.Errorf("%s: %w", name, err)
}

func lineAt(data []byte, offset int64) int {
	offset = min(max(offset, 0), int64(len(data)))
	return 1 + bytes.Count(data[:offset], []byte("\n"))
}
