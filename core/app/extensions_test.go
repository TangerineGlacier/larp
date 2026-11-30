package app

import (
	"slices"
	"testing"

	"github.com/TangerineGlacier/larp/core/settings"
)

// TestBuildExtensionsIncludesMCPAndToolSearch checks that the shared builder, which the TUI and
// larp-rpc both use (TUI-012), adds the MCP client and tool_search (CORE-116, CORE-120): after
// the permission layer, with the MCP client ahead of the decision layer so its tools can be
// shortlisted, and tool_search after both.
func TestBuildExtensionsIncludesMCPAndToolSearch(t *testing.T) {
	x, err := BuildExtensions(ExtensionConfig{Home: t.TempDir(), CWD: t.TempDir(), Settings: settings.Settings{}})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range x.List {
		names = append(names, e.Name())
	}
	perms, mcp, decide, search := slices.Index(names, x.Perms.Name()), slices.Index(names, "mcp"), slices.Index(names, x.Decide.Name()), slices.Index(names, "toolsearch")
	if perms != 0 || mcp < 0 || decide < 0 || search < 0 || mcp > decide || decide > search {
		t.Errorf("extensions %v: want the permission layer first, then mcp, the decision layer and toolsearch", names)
	}
}
