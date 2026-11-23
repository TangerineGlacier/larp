package task

import (
	"fmt"
	"strings"
)

// Config is a parsed key=value file.
type Config map[string]string

// ParseConfig parses lines of key=value; blank lines and lines starting with # are skipped.
func ParseConfig(text string) (Config, error) {
	c := Config{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: missing =", i+1)
		}
		c[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return c, nil
}
