package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// FileName is the configuration file, in $LARP_HOME and in a project's .larp directory.
const FileName = "mcp.json"

// DefaultTimeout is how long one request to a server may take unless its entry sets timeout.
const DefaultTimeout = 60 * time.Second

// Exposure says how a server's tools reach the model.
type Exposure string

// Exposures.
const (
	// ExposureDeferred tools are found through tool_search (the default).
	ExposureDeferred Exposure = "deferred"
	// ExposureDirect tools are declared to the model like built-in tools.
	ExposureDirect Exposure = "direct"
	// ExposureHidden tools are not registered.
	ExposureHidden Exposure = "hidden"
)

// Server is one validated entry of an mcpServers object.
type Server struct {
	// Name is the entry's key: letters, digits, "_" and "-".
	Name string
	// Command, Args, Env and Dir start a stdio server. Env values may name variables (${NAME}).
	// Dir is absolute: a relative cwd resolves against the file's project (or $LARP_HOME).
	Command string
	Args    []string
	Env     map[string]string
	Dir     string
	// URL and Headers reach a streamable HTTP server. Header values may name variables.
	URL     string
	Headers map[string]string
	// Description says what the server offers.
	Description string
	// Enabled is false for entries kept but not connected.
	Enabled bool
	// Timeout bounds each request to the server.
	Timeout time.Duration
	// Exposure says how the server's tools reach the model.
	Exposure Exposure
	// Source is the file that defined the entry.
	Source string
	// Project is true for entries from the project's file that start something: they need
	// the person's approval.
	Project bool
}

// Config is the servers of both files: global first, then the project's, which replace global
// entries of the same name.
type Config struct {
	Servers []Server
	// ProjectFile is the project's mcp.json when it exists, and ProjectDigest the SHA-256 of its
	// content: approval of the project's servers is remembered for this content only.
	ProjectFile   string
	ProjectDigest string
	// Errors are problems with the files or entries; the entries concerned are left out.
	Errors []string
}

// StartsProjectServers reports whether the project's file starts servers of its own.
func (c Config) StartsProjectServers() bool {
	for _, s := range c.Servers {
		if s.Project && s.Enabled {
			return true
		}
	}
	return false
}

var serverName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// utf8BOM starts files some Windows editors save; it is skipped.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Load reads $LARP_HOME/mcp.json and, when project is not empty, project/.larp/mcp.json, in the
// mcpServers shape pi and other MCP clients share. Missing files are not errors.
func Load(home, project string) Config {
	var c Config
	if home != "" {
		c.read(filepath.Join(home, FileName), home, false)
	}
	if project != "" {
		path := filepath.Join(project, ".larp", FileName)
		if data, err := os.ReadFile(path); err == nil {
			sum := sha256.Sum256(data)
			c.ProjectFile, c.ProjectDigest = path, hex.EncodeToString(sum[:])
		}
		c.read(path, project, true)
	}
	return c
}

func (c *Config) errorf(format string, args ...any) {
	c.Errors = append(c.Errors, fmt.Sprintf(format, args...))
}

func (c *Config) index(name string) int {
	for i, s := range c.Servers {
		if s.Name == name {
			return i
		}
	}
	return -1
}

// read adds the entries of one file. base resolves relative cwd values.
func (c *Config) read(path, base string, project bool) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		c.errorf("%s: %v", path, err)
		return
	}
	root, err := decodeOrdered(bytes.TrimPrefix(data, utf8BOM))
	if err != nil {
		c.errorf("%s: %v", path, err)
		return
	}
	file, ok := root.(*object)
	servers, isObj := file.get("mcpServers").(*object)
	if !ok || (file.has("mcpServers") && !isObj) {
		c.errorf(`%s: expected an object with an "mcpServers" object`, path)
		return
	}
	if servers == nil {
		return
	}
	for _, name := range servers.keys {
		entry := servers.vals[name]
		if project {
			if o, ok := entry.(*object); ok && !o.has("command") && !o.has("url") && !o.has("type") {
				c.override(path, name, o)
				continue
			}
		}
		s, err := parseServer(name, entry, base)
		if err != nil {
			c.errorf("%s: %v", path, err)
			continue
		}
		if o, ok := entry.(*object); ok && o.has("toolExposure") {
			c.errorf("%s: server %q: toolExposure is not supported yet and is ignored", path, name)
		}
		s.Source, s.Project = path, project
		if i := c.index(name); i >= 0 {
			c.Servers[i] = s
			continue
		}
		if clash := c.clash(name); clash != "" {
			c.errorf("%s: server %q conflicts with %q", path, name, clash)
			continue
		}
		c.Servers = append(c.Servers, s)
	}
}

// clash returns another server whose tools would get the same names (names that differ only
// in "-" and "_").
func (c *Config) clash(name string) string {
	key := strings.ReplaceAll(name, "-", "_")
	for _, s := range c.Servers {
		if s.Name != name && strings.ReplaceAll(s.Name, "-", "_") == key {
			return s.Name
		}
	}
	return ""
}

// override applies a project entry without command or url to the global server of that name:
// it may set only enabled and exposure.
func (c *Config) override(path, name string, o *object) {
	i := c.index(name)
	if i < 0 {
		c.errorf(`%s: server %q needs "command" or "url", or a global server to override`, path, name)
		return
	}
	for _, k := range o.keys {
		if k != "enabled" && k != "exposure" {
			c.errorf("%s: server %q: an override can only set enabled and exposure", path, name)
			return
		}
	}
	s := c.Servers[i]
	if err := s.common(o); err != nil {
		c.errorf("%s: server %q: %v", path, name, err)
		return
	}
	c.Servers[i] = s
}

func parseServer(name string, raw any, base string) (Server, error) {
	if !serverName.MatchString(name) {
		return Server{}, fmt.Errorf(`invalid server name %q (use letters, digits, "_" and "-")`, name)
	}
	o, ok := raw.(*object)
	if !ok {
		return Server{}, fmt.Errorf("server %q must be an object", name)
	}
	s := Server{Name: name, Enabled: true, Timeout: DefaultTimeout, Exposure: ExposureDeferred}
	fail := func(err error) (Server, error) { return Server{}, fmt.Errorf("server %q: %w", name, err) }
	if err := s.common(o); err != nil {
		return fail(err)
	}
	typ, _ := o.get("type").(string)
	u, isURL := o.get("url").(string)
	cmd, isCmd := o.get("command").(string)
	switch {
	case typ == "sse":
		return fail(errors.New("legacy SSE transport is not supported; use the streamable HTTP URL"))
	case isURL && (typ == "" || typ == "http" || typ == "streamable-http"):
		p, err := url.Parse(u)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
			return fail(errors.New("url must be an http or https URL"))
		}
		s.URL = u
		if s.Headers, ok = stringMap(o, "headers"); !ok {
			return fail(errors.New("headers must map names to strings"))
		}
	case isCmd && (typ == "" || typ == "stdio"):
		s.Command = cmd
		if s.Args, ok = stringList(o, "args"); !ok {
			return fail(errors.New("args must be an array of strings"))
		}
		if s.Env, ok = stringMap(o, "env"); !ok {
			return fail(errors.New("env must map names to strings"))
		}
		dir, ok := o.get("cwd").(string)
		if o.has("cwd") && !ok {
			return fail(errors.New("cwd must be a string"))
		}
		switch {
		case dir == "":
		case filepath.IsAbs(dir):
			s.Dir = filepath.Clean(dir)
		default:
			s.Dir = filepath.Join(base, dir)
		}
	default:
		return Server{}, fmt.Errorf(`server %q needs either "command" (stdio) or "url" (streamable HTTP)`, name)
	}
	return s, nil
}

// common reads the fields every entry may have.
func (s *Server) common(o *object) error {
	if v := o.get("enabled"); v != nil {
		b, ok := v.(bool)
		if !ok {
			return errors.New("enabled must be a boolean")
		}
		s.Enabled = b
	}
	if v := o.get("description"); v != nil {
		d, ok := v.(string)
		if !ok {
			return errors.New("description must be a string")
		}
		s.Description = d
	}
	if v := o.get("timeout"); v != nil {
		n, ok := v.(json.Number)
		f, err := n.Float64()
		if !ok || err != nil || f <= 0 || f > math.MaxInt64/float64(time.Second) {
			return errors.New("timeout must be a positive number of seconds")
		}
		s.Timeout = time.Duration(f * float64(time.Second))
	}
	if v := o.get("exposure"); v != nil {
		e, _ := v.(string)
		switch Exposure(e) {
		case ExposureDeferred, ExposureDirect, ExposureHidden:
			s.Exposure = Exposure(e)
		case "codemode", "codemode-deferred": // pi's: larp has no code mode, so these are deferred
			s.Exposure = ExposureDeferred
		default:
			return errors.New(`exposure must be one of "deferred", "direct", "hidden"`)
		}
	}
	return nil
}

func stringList(o *object, key string) ([]string, bool) {
	v := o.get(key)
	if v == nil {
		return nil, true
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func stringMap(o *object, key string) (map[string]string, bool) {
	v := o.get(key)
	if v == nil {
		return nil, true
	}
	m, ok := v.(*object)
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(m.keys))
	for _, k := range m.keys {
		s, ok := m.vals[k].(string)
		if !ok {
			return nil, false
		}
		out[k] = s
	}
	return out, true
}

var variable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// expand replaces ${NAME} with the environment variable NAME and reports the names that are
// not set (they become empty).
func expand(s string) (string, []string) {
	var missing []string
	out := variable.ReplaceAllStringFunc(s, func(m string) string {
		name := m[2 : len(m)-1]
		v, ok := os.LookupEnv(name)
		if !ok {
			missing = append(missing, name)
		}
		return v
	})
	return out, missing
}

// object is a JSON object that keeps its keys in order, so entries keep the file's order.
type object struct {
	keys []string
	vals map[string]any
}

func (o *object) get(key string) any {
	if o == nil {
		return nil
	}
	return o.vals[key]
}

func (o *object) has(key string) bool {
	if o == nil {
		return false
	}
	_, ok := o.vals[key]
	return ok
}

// decodeOrdered decodes one JSON value with objects as *object and numbers as json.Number.
func decodeOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("unexpected data after the JSON value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'):
		o := &object{vals: map[string]any{}}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := kt.(string)
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			if _, dup := o.vals[key]; !dup {
				o.keys = append(o.keys, key)
			}
			o.vals[key] = v
		}
		_, err := dec.Token()
		return o, err
	case json.Delim('['):
		arr := []any{}
		for dec.More() {
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		_, err := dec.Token()
		return arr, err
	}
	return tok, nil
}
