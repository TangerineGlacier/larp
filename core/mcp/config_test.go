package mcp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// write creates path with content, making its directory.
func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func serverNames(c Config) []string {
	var out []string
	for _, s := range c.Servers {
		out = append(out, s.Name)
	}
	return out
}

func TestLoadReadsBothFilesInOrder(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, "mcp.json"), `{"mcpServers": {
		"github": {"command": "npx", "args": ["-y", "server-github"], "env": {"TOKEN": "${GH}"}, "description": "GitHub"},
		"docs":   {"url": "https://example.com/mcp", "headers": {"Authorization": "Bearer x"}, "timeout": 5, "exposure": "direct"},
		"off":    {"command": "x", "enabled": false}
	}}`)
	write(t, filepath.Join(project, ".larp", "mcp.json"), `{"mcpServers": {
		"local": {"type": "stdio", "command": "./tool", "cwd": "tools"},
		"docs":  {"url": "https://other.example/mcp"}
	}}`)
	c := Load(home, project)
	if len(c.Errors) > 0 {
		t.Fatalf("errors %q", c.Errors)
	}
	if got := serverNames(c); !slices.Equal(got, []string{"github", "docs", "off", "local"}) {
		t.Fatalf("servers %q", got)
	}
	gh, docs, off, local := c.Servers[0], c.Servers[1], c.Servers[2], c.Servers[3]
	if gh.Command != "npx" || !slices.Equal(gh.Args, []string{"-y", "server-github"}) || gh.Env["TOKEN"] != "${GH}" ||
		gh.Description != "GitHub" || !gh.Enabled || gh.Timeout != DefaultTimeout || gh.Exposure != ExposureDeferred || gh.Project {
		t.Errorf("github %+v", gh)
	}
	// A project entry with the same name replaces the global one.
	if docs.URL != "https://other.example/mcp" || !docs.Project || docs.Exposure != ExposureDeferred || docs.Timeout != DefaultTimeout {
		t.Errorf("docs %+v", docs)
	}
	if off.Enabled {
		t.Errorf("off %+v", off)
	}
	if local.Command != "./tool" || local.Dir != filepath.Join(project, "tools") || !local.Project {
		t.Errorf("local %+v", local)
	}
	if c.ProjectFile != filepath.Join(project, ".larp", "mcp.json") || len(c.ProjectDigest) != 64 {
		t.Errorf("project file %q digest %q", c.ProjectFile, c.ProjectDigest)
	}
}

func TestLoadTimeoutAndExposure(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, "mcp.json"), `{"mcpServers": {
		"a": {"command": "a", "timeout": 2.5, "exposure": "hidden"},
		"b": {"command": "b", "exposure": "codemode"}
	}}`)
	c := Load(home, "")
	if len(c.Errors) > 0 {
		t.Fatal(c.Errors)
	}
	if c.Servers[0].Timeout != 2500*time.Millisecond || c.Servers[0].Exposure != ExposureHidden {
		t.Errorf("a %+v", c.Servers[0])
	}
	// pi's default exposure, codemode, has no larp equivalent: its tools are deferred.
	if c.Servers[1].Exposure != ExposureDeferred {
		t.Errorf("b %+v", c.Servers[1])
	}
}

func TestLoadWithoutFiles(t *testing.T) {
	c := Load(t.TempDir(), t.TempDir())
	if len(c.Servers) != 0 || len(c.Errors) != 0 || c.ProjectFile != "" {
		t.Errorf("%+v", c)
	}
}

// A project entry without command or url changes only enabled and exposure of the global
// server; it starts nothing, so it is not a project server.
func TestProjectOverride(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, "mcp.json"), `{"mcpServers": {"tools": {"command": "t", "env": {"K": "v"}}}}`)
	write(t, filepath.Join(project, ".larp", "mcp.json"), `{"mcpServers": {"tools": {"enabled": false, "exposure": "direct"}}}`)
	c := Load(home, project)
	if len(c.Errors) > 0 {
		t.Fatal(c.Errors)
	}
	s := c.Servers[0]
	if s.Enabled || s.Exposure != ExposureDirect || s.Command != "t" || s.Env["K"] != "v" || s.Project {
		t.Errorf("%+v", s)
	}
	if c.StartsProjectServers() {
		t.Error("an override starts nothing")
	}
}

func TestLoadReportsMistakes(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, "mcp.json"), `{"mcpServers": {
		"bad name!": {"command": "x"},
		"notobject": 3,
		"neither": {"description": "nothing to start"},
		"sse": {"type": "sse", "url": "https://x/sse"},
		"ftp": {"url": "ftp://x"},
		"args": {"command": "x", "args": "one"},
		"env": {"command": "x", "env": {"A": 1}},
		"cwd": {"command": "x", "cwd": 3},
		"headers": {"url": "https://x", "headers": ["a"]},
		"enabled": {"command": "x", "enabled": "yes"},
		"desc": {"command": "x", "description": 1},
		"timeout": {"command": "x", "timeout": 0},
		"exposure": {"command": "x", "exposure": "sometimes"},
		"my-tools": {"command": "x"},
		"my_tools": {"command": "x"},
		"good": {"command": "x", "toolExposure": {"y": "hidden"}}
	}}`)
	write(t, filepath.Join(project, ".larp", "mcp.json"), `{"mcpServers": {
		"ghost": {"enabled": false},
		"good": {"enabled": false, "args": ["x"]}
	}}`)
	c := Load(home, project)
	want := []string{
		`invalid server name "bad name!"`,
		`server "notobject" must be an object`,
		`server "neither" needs either "command" (stdio) or "url" (streamable HTTP)`,
		`server "sse": legacy SSE transport is not supported`,
		`server "ftp": url must be an http or https URL`,
		`server "args": args must be an array of strings`,
		`server "env": env must map names to strings`,
		`server "cwd": cwd must be a string`,
		`server "headers": headers must map names to strings`,
		`server "enabled": enabled must be a boolean`,
		`server "desc": description must be a string`,
		`server "timeout": timeout must be a positive number of seconds`,
		`server "exposure": exposure must be one of "deferred", "direct", "hidden"`,
		`server "my_tools" conflicts with "my-tools"`,
		`server "good": toolExposure is not supported yet and is ignored`,
		`server "ghost" needs "command" or "url", or a global server to override`,
		`server "good": an override can only set enabled and exposure`,
	}
	all := strings.Join(c.Errors, "\n")
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("missing error %q", w)
		}
	}
	if len(c.Errors) != len(want) {
		t.Errorf("%d errors, want %d:\n%s", len(c.Errors), len(want), all)
	}
	// Valid entries are kept; good still runs (toolExposure is only ignored).
	if got := serverNames(c); !slices.Equal(got, []string{"my-tools", "good"}) {
		t.Errorf("servers %q", got)
	}
}

func TestLoadBrokenFiles(t *testing.T) {
	home := t.TempDir()
	for content, want := range map[string]string{
		`{not json`:                    "mcp.json:",
		`{"mcpServers": []}`:           `expected an object with an "mcpServers" object`,
		`[1]`:                          `expected an object with an "mcpServers" object`,
		"\ufeff" + `{"mcpServers":{}}`: "",
	} {
		write(t, filepath.Join(home, "mcp.json"), content)
		c := Load(home, "")
		got := strings.Join(c.Errors, "\n")
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%q: errors %q, want %q", content, got, want)
		}
	}
}

func TestExpand(t *testing.T) {
	t.Setenv("LARP_MCP_TEST_A", "alpha")
	got, missing := expand("Bearer ${LARP_MCP_TEST_A}-${LARP_MCP_TEST_NONE}$x${}")
	if got != "Bearer alpha-$x${}" || !slices.Equal(missing, []string{"LARP_MCP_TEST_NONE"}) {
		t.Errorf("%q %q", got, missing)
	}
}

func TestToolName(t *testing.T) {
	none := func(string) bool { return false }
	if got := ToolName("github", "list_issues", none); got != "mcp__github__list_issues" {
		t.Errorf("%q", got)
	}
	if got := ToolName("dev-app", "thread.read", none); got != "mcp__dev_app__thread_read" {
		t.Errorf("sanitized %q", got)
	}
	long := ToolName("server", strings.Repeat("x", 80), none)
	if len(long) != 64 || !strings.HasPrefix(long, "mcp__server__xxx") || long == ToolName("server", strings.Repeat("x", 81), none) {
		t.Errorf("long %q", long)
	}
	// A clash with another tool's sanitized name gets a hash suffix.
	taken := ToolName("a", "b-c", func(n string) bool { return n == "mcp__a__b_c" })
	if taken == "mcp__a__b_c" || !strings.HasPrefix(taken, "mcp__a__b_c_") || len(taken) != len("mcp__a__b_c_")+8 {
		t.Errorf("taken %q", taken)
	}
}
