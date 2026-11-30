// Package archtest enforces the architecture rules from docs/ARCHITECTURE.md §2:
// the package layering, the OS-access rule for tools, the Charm-at-the-edges rule,
// and the ban on any/interface{} as a value type in exported APIs.
//
// The rules are pure functions over package metadata and parsed source so they can be
// tested against fixtures; archtest_test.go applies them to the real module.
package archtest

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// Module is the import path of the core module.
const Module = "github.com/TangerineGlacier/larp/core"

// Package is the subset of `go list -json` output the rules need.
type Package struct {
	ImportPath string
	Imports    []string // direct, non-test imports
	Deps       []string // transitive, non-test dependencies
}

// Violation is one broken rule.
type Violation struct {
	Package string
	Rule    string
	Detail  string
}

func (v Violation) String() string {
	return fmt.Sprintf("%s: [%s] %s", v.Package, v.Rule, v.Detail)
}

// ranks orders core packages into layers. A package may import only core packages with a
// strictly lower rank. Paths are relative to Module; the longest matching prefix wins.
var ranks = map[string]int{
	"contract":       0,
	"internal":       1, // internal helpers (textedit, …) depend only on contract
	"event":          1,
	"execenv":        1,
	"execenv/docker": 2, // builds on execenv's helpers
	"catalog":        1, // pi's embedded model catalog
	"auth":           1, // stored provider credentials ($LARP_HOME/auth.json)
	"cache":          1, // prompt-cache breakpoints, a TransformContext extension (CORE-113, D-094)
	"bifrostx":       2, // the Bifrost adapter: contract, catalog and Bifrost (D-061)
	"larptest":       1,
	"tool":           2,
	"toolsearch":     2, // tool_search and its BM25 ranker (CORE-116); decide's tools hook ranks with it
	"tool/builtin":   3,
	"prompt":         3,
	"compaction":     3,
	"background":     3, // background-job tools (contract and tool only)
	"mcp":            3, // MCP servers as deferred tools (CORE-120); the only importer of the MCP SDK
	"extension":      3,
	"permission":     3, // modes, rules and grants for tool calls (CORE-101); settings embeds its Config
	"session":        3,
	"agent":          4,
	"settings":       4, // user settings and model resolution for the binaries
	// The decision layer (PLAN D0-D3, CORE-089). Hook packages register through
	// contract.ExtensionAPI, so the engine never imports them; nothing under decide/
	// imports settings: the binaries resolve backends and model tiers and pass them in.
	"decide":              4, // decide.Setup: loads policy, wires the hook packages
	"decide/policy":       1, // hooks.json loading and merging
	"decide/classify":     2, // classifier backends and the tiered classifier
	"decide/decisionlog":  2, // decision records as session entries
	"decide/permission":   3, // hook packages, next to extension and session
	"decide/route":        3,
	"decide/context":      3,
	"decide/tools":        3,
	"headless":            5,
	"app":                 5, // the larp binary's composition root (no UI)
	"teabridge":           5,
	"rpc":                 6,
	"cmd":                 7,
	"cmd/larp/internal":   6, // larp's front ends (the TUI), imported by its main (D-088)
	"subagent":            4, // the subagent tool; takes the headless runner as a TaskRunner, so it does not import it
	"examples":            7,
	"examples/extensions": 6, // example extension libraries, used by the demo binaries
	"internal/archtest":   7, // test-only tooling, may look at everything
	"internal/cmd":        7,
}

// bifrostModule is Bifrost's module path; only bifrostx may import it (D-061).
const bifrostModule = "github.com/maximhq/bifrost"

// edgePrefixes are the only core packages allowed to depend on Charm (D-024).
var edgePrefixes = []string{"teabridge", "cmd", "examples"}

// Rank returns the layer of a core package path relative to Module, and false if the
// package is not covered by the layering table.
func Rank(rel string) (int, bool) {
	best, bestLen, ok := 0, -1, false
	for prefix, r := range ranks {
		if (rel == prefix || strings.HasPrefix(rel, prefix+"/")) && len(prefix) > bestLen {
			best, bestLen, ok = r, len(prefix), true
		}
	}
	return best, ok
}

func rel(importPath string) (string, bool) {
	if importPath == Module {
		return "", true
	}
	r, ok := strings.CutPrefix(importPath, Module+"/")
	return r, ok
}

// IsStdlib reports whether an import path belongs to the standard library
// (its first element has no dot).
func IsStdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func hasPrefixPath(rel string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool {
		return rel == p || strings.HasPrefix(rel, p+"/")
	})
}

// CheckPackage applies the import rules to one package.
func CheckPackage(p Package) []Violation {
	r, ok := rel(p.ImportPath)
	if !ok {
		return nil
	}
	var out []Violation
	add := func(rule, format string, args ...any) {
		out = append(out, Violation{Package: r, Rule: rule, Detail: fmt.Sprintf(format, args...)})
	}

	myRank, ranked := Rank(r)
	if !ranked {
		add("layering", "package is missing from the layering table in archtest.go")
	}

	for _, imp := range p.Imports {
		ir, isCore := rel(imp)
		if hasPrefixPath(r, []string{"contract"}) && !IsStdlib(imp) && !isCore {
			add("contract-stdlib-only", "imports %s; contract may import only the standard library", imp)
		}
		if !hasPrefixPath(r, []string{"bifrostx"}) && (imp == bifrostModule || strings.HasPrefix(imp, bifrostModule+"/")) {
			add("bifrost-only-in-bifrostx", "imports %s; only bifrostx may import Bifrost", imp)
		}
		if hasPrefixPath(r, []string{"tool"}) && (imp == "os" || imp == "os/exec" || imp == "syscall") {
			add("tools-no-os", "imports %s; tools must go through contract.ExecEnv", imp)
		}
		if isCore && ranked {
			if ir == r {
				continue
			}
			impRank, ok := Rank(ir)
			if !ok {
				add("layering", "imports %s, which is missing from the layering table", ir)
			} else if impRank >= myRank {
				add("layering", "imports %s (rank %d) but is rank %d; only lower layers may be imported", ir, impRank, myRank)
			}
		}
	}

	if !hasPrefixPath(r, edgePrefixes) {
		for _, d := range p.Deps {
			if d == "charm.land" || strings.HasPrefix(d, "charm.land/") {
				add("engine-no-charm", "depends on %s; only teabridge, cmd and examples may use Charm", d)
				break
			}
		}
	}
	return out
}

// CheckNoAny reports exported API positions in a parsed (non-test) file that use any or
// interface{} as a value type. Type-parameter constraints are allowed.
func CheckNoAny(fset *token.FileSet, file *ast.File) []string {
	var found []string
	report := func(n ast.Node, where string) {
		found = append(found, fmt.Sprintf("%s: %s uses any/interface{}", fset.Position(n.Pos()), where))
	}
	check := func(expr ast.Expr, where string) {
		if expr == nil {
			return
		}
		ast.Inspect(expr, func(n ast.Node) bool {
			switch t := n.(type) {
			case *ast.Ident:
				if t.Name == "any" {
					report(t, where)
				}
			case *ast.InterfaceType:
				if t.Methods == nil || len(t.Methods.List) == 0 {
					report(t, where)
				}
				return false // methods of a non-empty interface are checked separately
			case *ast.FuncType:
				// Type parameters of a func literal type are constraints; skip them.
				checkFieldList(t.Params, where, report)
				checkFieldList(t.Results, where, report)
				return false
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if !d.Name.IsExported() {
				continue
			}
			if d.Recv != nil && !receiverExported(d.Recv) {
				continue
			}
			where := "func " + d.Name.Name
			for _, f := range fieldsOf(d.Type.Params) {
				check(f.Type, where)
			}
			for _, f := range fieldsOf(d.Type.Results) {
				check(f.Type, where)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if !s.Name.IsExported() {
						continue
					}
					checkTypeSpec(s, check)
				case *ast.ValueSpec:
					for _, name := range s.Names {
						if name.IsExported() {
							check(s.Type, "var/const "+name.Name)
							break
						}
					}
				}
			}
		}
	}
	return found
}

func checkTypeSpec(s *ast.TypeSpec, check func(ast.Expr, string)) {
	where := "type " + s.Name.Name
	switch t := s.Type.(type) {
	case *ast.StructType:
		for _, f := range t.Fields.List {
			if len(f.Names) == 0 || slices.ContainsFunc(f.Names, func(n *ast.Ident) bool { return n.IsExported() }) {
				check(f.Type, where+" field")
			}
		}
	case *ast.InterfaceType:
		for _, m := range t.Methods.List {
			if len(m.Names) == 0 {
				continue // embedded interface or type-set term (constraint interface)
			}
			if m.Names[0].IsExported() {
				check(m.Type, where+"."+m.Names[0].Name)
			}
		}
	default:
		check(s.Type, where)
	}
}

func checkFieldList(fl *ast.FieldList, where string, report func(ast.Node, string)) {
	for _, f := range fieldsOf(fl) {
		ast.Inspect(f.Type, func(n ast.Node) bool {
			switch t := n.(type) {
			case *ast.Ident:
				if t.Name == "any" {
					report(t, where)
				}
			case *ast.InterfaceType:
				if t.Methods == nil || len(t.Methods.List) == 0 {
					report(t, where)
				}
				return false
			}
			return true
		})
	}
}

func fieldsOf(fl *ast.FieldList) []*ast.Field {
	if fl == nil {
		return nil
	}
	return fl.List
}

func receiverExported(recv *ast.FieldList) bool {
	if len(recv.List) == 0 {
		return false
	}
	t := recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.IsExported()
		default:
			return false
		}
	}
}

// CheckSkipReasons reports Skip and SkipNow calls in a test file that give no reason.
// Every skip must say why (see "Skipping tests" in the README). Fuzz targets are exempt:
// there t.Skip() discards an uninteresting input.
func CheckSkipReasons(fset *token.FileSet, file *ast.File) []string {
	var found []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || strings.HasPrefix(fn.Name.Name, "Fuzz") {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch sel.Sel.Name {
			case "SkipNow":
				found = append(found, fmt.Sprintf("%s: SkipNow gives no reason; use Skip(reason)", fset.Position(call.Pos())))
			case "Skip", "Skipf":
				if len(call.Args) == 0 {
					found = append(found, fmt.Sprintf("%s: %s without a reason", fset.Position(call.Pos()), sel.Sel.Name))
				}
			}
			return true
		})
	}
	return found
}
