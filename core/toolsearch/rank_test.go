package toolsearch

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

// The cases below are ported from pi's test/tool-search.test.ts at ab74d4624.

// rk is the default ranker.
var rk Ranker

func spec(name, description string, properties map[string]any) contract.ToolSpec {
	if properties == nil {
		properties = map[string]any{}
	}
	schema, err := json.Marshal(map[string]any{"type": "object", "properties": properties})
	if err != nil {
		panic(err)
	}
	return contract.ToolSpec{Name: name, Description: description, InputSchema: schema}
}

func docs(specs ...contract.ToolSpec) []Document {
	out := make([]Document, len(specs))
	for i, s := range specs {
		out[i] = NewDocument(s, nil)
	}
	return out
}

func names(matches []Match) []string {
	out := []string{}
	for _, m := range matches {
		out = append(out, m.Name)
	}
	return out
}

func TestTokenizeSplitsIdentifiersAndDropsStopWords(t *testing.T) {
	for text, want := range map[string][]string{
		"listIssues for the GitHub_repo":   {"list", "issue", "git", "hub", "repo"},
		"searches queries HTTPServer":      {"search", "query", "http", "server"},
		"repo.issues/search:queries":       {"repo", "issue", "search", "query"},
		"搜索GitHub_repoIssues résumé cafés": {"搜索", "git", "hub", "repo", "issue", "résumé", "cafés"},
		"CAFÉ café":                       {"café", "café"},
		" \t，。!? 😀 ":                       {},
		"Поиск документов":                 {"поиск", "документов"},
		"البحث عن الملفات":                 {"البحث", "عن", "الملفات"},
		"फ़ाइल खोजें":                      {"फ़ाइल", "खोजें"},
		"Éléments cafés":                   {"éléments", "cafés"},
		"문서 검색":                            {"문서", "검색"},
		"文書を検索":                            {"文書", "を", "検索"},
	} {
		if got := Tokenize(text); !slices.Equal(got, want) {
			t.Errorf("Tokenize(%q) = %q, want %q", text, got, want)
		}
	}
}

// Go has no dictionary word segmenter, so text written without spaces (Chinese, Thai) is split
// at script changes and into overlapping pairs of characters; a word in a query is then found
// wherever it appears in a description. pi's Intl.Segmenter finds whole words instead.
func TestTokenizeSplitsUnspacedScriptsIntoPairs(t *testing.T) {
	for text, want := range map[string][]string{
		"搜索仓库问题":      {"搜索", "索仓", "仓库", "库问", "问题"},
		"ค้นหาเอกสาร": {"ค้น", "นห", "หา", "าเ", "เอ", "อก", "กส", "สา", "าร"},
		"问":           {"问"},
	} {
		if got := Tokenize(text); !slices.Equal(got, want) {
			t.Errorf("Tokenize(%q) = %q, want %q", text, got, want)
		}
	}
}

var githubTools = docs(
	spec("mcp__github__list_issues", "List issues in a repository.", map[string]any{
		"state": map[string]any{"type": "string", "description": "open or closed"},
	}),
	spec("mcp__github__create_pull_request", "Open a pull request.", nil),
	spec("mcp__linear__search_issues", "Search Linear issues by text.", nil),
	spec("mcp__docs__search", "Search the documentation.", nil),
)

func TestRankByRelevanceWithinTheLimit(t *testing.T) {
	if got := names(rk.Rank("issue", githubTools, 8)); !slices.Equal(got, []string{"mcp__linear__search_issues", "mcp__github__list_issues"}) {
		t.Errorf("issue: %q", got)
	}
	if got := rk.Rank("pull requests", githubTools, 8); len(got) == 0 || got[0].Name != "mcp__github__create_pull_request" {
		t.Errorf("pull requests: %q", names(got))
	}
	if got := rk.Rank("search", githubTools, 1); len(got) != 1 {
		t.Errorf("limit 1 gave %d", len(got))
	}
	// Property names and descriptions are searchable.
	if got := names(rk.Rank("closed", githubTools, 8)); !slices.Equal(got, []string{"mcp__github__list_issues"}) {
		t.Errorf("closed: %q", got)
	}
}

func TestRankUnicodeQueries(t *testing.T) {
	for description, query := range map[string]string{
		"搜索仓库问题":             "问题",
		"文書を検索":              "検索",
		"문서 검색":              "검색",
		"ค้นหาเอกสาร":        "เอกสาร",
		"Поиск документов":   "документов",
		"البحث عن الملفات":   "الملفات",
		"फ़ाइल खोजें":        "खोजें",
		"Rechercher un café": "café",
	} {
		all := append(slices.Clone(githubTools), NewDocument(spec("localized", description, nil), nil))
		if got := names(rk.Rank(query, all, 8)); !slices.Equal(got, []string{"localized"}) {
			t.Errorf("%q in %q: %q", query, description, got)
		}
	}
}

func TestRankFindsNothingForUnknownOrEmptyQueries(t *testing.T) {
	// "tickets" does not find "issues": there are no synonyms (pi's known limit too).
	for _, q := range []string{"kubernetes", "the", "tickets", "", "  "} {
		if got := rk.Rank(q, githubTools, 8); len(got) != 0 {
			t.Errorf("%q: %q", q, names(got))
		}
	}
	if got := rk.Rank("issue", githubTools, 0); len(got) != 0 {
		t.Errorf("limit 0: %q", names(got))
	}
	if got := rk.Rank("issue", nil, 8); len(got) != 0 {
		t.Errorf("no documents: %q", names(got))
	}
}

// https://github.com/earendil-works/pi/issues/11331
func TestRankExactNameFirst(t *testing.T) {
	named := docs(
		spec("mcp__app__queue_read", "Read a queued message of this thread.", nil),
		spec("mcp__dev-app__thread_read", "Read durable state and a paginated timeline from any thread. The default view returns user messages, assistant messages and plans. Continue with afterPosition until hasMore is false.", nil),
	)
	for _, q := range []string{"thread_read", "dev_app__thread_read", "mcp__dev-app__thread_read", "Thread_Read", "thread read"} {
		if got := names(rk.Rank(q, named, 1)); !slices.Equal(got, []string{"mcp__dev-app__thread_read"}) {
			t.Errorf("%q: %q", q, got)
		}
	}
	// The exact name wins even over a tool with the same words in its name and many mentions.
	swapped := docs(
		spec("mcp__b__read_thread", "Read a thread: read the thread, read every thread message.", nil),
		spec("mcp__a__thread_read", "Get one item.", nil),
	)
	if got := names(rk.Rank("thread_read", swapped, 1)); !slices.Equal(got, []string{"mcp__a__thread_read"}) {
		t.Errorf("thread_read among swapped names: %q", got)
	}
	// Partial names still rank by BM25.
	if got := names(rk.Rank("read", named, 1)); !slices.Equal(got, []string{"mcp__app__queue_read"}) {
		t.Errorf("read: %q", got)
	}
}

func TestRankNameMatchAboveDescriptionMentions(t *testing.T) {
	d := docs(
		spec("mcp__ci__status", "Deploy status: last deploy, deploy log, deploy errors.", nil),
		spec("mcp__ci__deploy_release", "Start a release of the current branch to an environment, run the migrations, switch traffic over, and wait until the new version is live and healthy.", nil),
	)
	if got := names(rk.Rank("deploy", d, 1)); !slices.Equal(got, []string{"mcp__ci__deploy_release"}) {
		t.Errorf("deploy: %q", got)
	}
}

func TestRankWholeNameInQueryFirst(t *testing.T) {
	peekaboo := &Namespace{Name: "mcp__peekaboo", Instructions: "Peekaboo controls macOS apps by app name."}
	specs := []contract.ToolSpec{
		spec("mcp__peekaboo__see", "Capture the app window of the peekaboo app and describe the app.", nil),
		spec("mcp__peekaboo__menu", "Click a menu item of an app.", nil),
		spec("mcp__peekaboo__app", "Launch, quit, relaunch, focus, hide, or switch applications. Targets an application by name, bundle identifier, or process ID, and can wait until it is ready.", nil),
		spec("mcp__app__queue_read", "Read a queued message of this thread.", nil),
		spec("mcp__dev-app__thread_read", "Read durable state and a paginated timeline from any thread. The default view returns user messages, assistant messages and plans.", nil),
	}
	var d []Document
	for i, s := range specs {
		var ns *Namespace
		if i < 3 {
			ns = peekaboo
		}
		d = append(d, NewDocument(s, ns))
	}
	for q, want := range map[string]string{
		"peekaboo app":               "mcp__peekaboo__app",
		"open the peekaboo app tool": "mcp__peekaboo__app",
		"read thread_read state":     "mcp__dev-app__thread_read",
		// Without the whole name, mentions in descriptions decide.
		"describe window": "mcp__peekaboo__see",
	} {
		if got := names(rk.Rank(q, d, 1)); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q, want %s", q, got, want)
		}
	}
}

func TestRankMoreQueryTermsFirst(t *testing.T) {
	d := docs(
		spec("mcp__peekaboo__app", "Launch, quit, focus, or switch applications by name or bundle identifier.", nil),
		spec("mcp__peekaboo__see", "Capture the app window and describe the UI elements of the app.", nil),
		spec("mcp__peekaboo__window", "Move, resize, or close a window of an app.", nil),
		spec("mcp__peekaboo__image", "Take a screenshot of the screen, an app, or a window.", nil),
	)
	for q, want := range map[string]string{
		// `window` and `app` are whole names, but each covers one of the two terms.
		"screenshot window": "mcp__peekaboo__image",
		"describe app":      "mcp__peekaboo__see",
		// An exact name still ranks first.
		"window": "mcp__peekaboo__window",
	} {
		if got := names(rk.Rank(q, d, 1)); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q, want %s", q, got, want)
		}
	}
}

func TestRankSearchesTheNamespace(t *testing.T) {
	d := NewDocument(spec("mcp__x__run", "Run it.", nil), &Namespace{Name: "mcp__x", Description: "Kubernetes cluster tools"})
	got := rk.Rank("kubernetes", []Document{d}, 8)
	if len(got) != 1 || got[0].Name != "mcp__x__run" || got[0].Score <= 0 {
		t.Errorf("%+v", got)
	}
}

func TestRankTiesKeepDocumentOrder(t *testing.T) {
	d := docs(spec("b_tool", "Same words.", nil), spec("a_tool", "Same words.", nil))
	if got := names(rk.Rank("words", d, 8)); !slices.Equal(got, []string{"b_tool", "a_tool"}) {
		t.Errorf("%q", got)
	}
}

// #11803 in pi: names and descriptions behind local $refs are searchable.
func TestDocumentTextFollowsSchemaReferences(t *testing.T) {
	text := func(schema string) string {
		return NewDocument(contract.ToolSpec{Name: "mcp__ledger__inspect", Description: "Inspect records", InputSchema: json.RawMessage(schema)}, nil).Text
	}
	for schema, want := range map[string]string{
		// A local reference.
		`{"type":"object","properties":{"options":{"$ref":"#/$defs/options"}},
		  "$defs":{"options":{"type":"object","properties":{"mode":{"type":"string","description":"reconciliation"}}}}}`: "Inspect records options mode reconciliation",
		// Escaped pointer segments.
		`{"type":"object","properties":{"range":{"$ref":"#/$defs/date~1range"}},
		  "$defs":{"date/range":{"description":"fiscal period"}}}`: "Inspect records range fiscal period",
		// Recursive and shared definitions are read once.
		`{"type":"object","properties":{"root":{"$ref":"#/$defs/node"},"other":{"$ref":"#/$defs/node"},"self":{"$ref":"#"}},
		  "$defs":{"node":{"description":"tree node","properties":{"children":{"type":"array","items":{"$ref":"#/$defs/node"}}}}}}`: "Inspect records root tree node children other self",
		// Unreferenced definitions and remote, missing or malformed references are left out.
		`{"type":"object","properties":{"remote":{"$ref":"https://example.com/schema.json#/$defs/x"},"missing":{"$ref":"#/$defs/missing"},"malformed":{"$ref":"#/$defs/%E0%A4%A"}},
		  "$defs":{"unused":{"description":"reconciliation"}}}`: "Inspect records remote missing malformed",
		// anyOf, oneOf and allOf variants are read.
		`{"type":"object","properties":{"target":{"anyOf":[{"description":"a branch"},{"oneOf":[{"description":"a tag"}]}],"allOf":[{"description":"in git"}]}}}`: "Inspect records target a branch a tag in git",
		// A schema that is not valid JSON leaves the description alone.
		`{`: "Inspect records",
	} {
		if got := text(schema); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
