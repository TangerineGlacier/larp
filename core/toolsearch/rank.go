package toolsearch

import (
	"bytes"
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Document is a tool as the ranker sees it.
type Document struct {
	// Name is the tool's name.
	Name string
	// Text is the description, the schema's descriptions and its property names.
	Text string
	// Namespace is the name, description and instructions of the tool's namespace (an MCP
	// server, for example), or empty.
	Namespace string
}

// Namespace groups tools, as an MCP server groups its tools. Its words help find the group
// but not a tool within it.
type Namespace struct {
	Name         string
	Description  string
	Instructions string
}

// Match is a ranked tool.
type Match struct {
	Name  string
	Score float64
}

// NewDocument builds the search text of a tool: its description, and its schema's
// descriptions and property names, following local $refs; ns may be nil.
func NewDocument(spec contract.ToolSpec, ns *Namespace) Document {
	parts := []string{spec.Description}
	if root, err := decodeOrdered(spec.InputSchema); err == nil {
		seen := map[*object]bool{}
		if o, ok := root.(*object); ok {
			seen[o] = true
		}
		schemaText(root, root, &parts, seen)
	}
	var kept []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, p)
		}
	}
	d := Document{Name: spec.Name, Text: strings.Join(kept, " ")}
	if ns != nil {
		d.Namespace = strings.Join([]string{ns.Name, ns.Description, ns.Instructions}, " ")
	}
	return d
}

// schemaText adds a schema's descriptions and property names, recursively, following local
// $refs into root. seen holds the subschemas already reached through a reference, so
// recursive and shared definitions are read once and unreferenced ones not at all.
func schemaText(schema, root any, parts *[]string, seen map[*object]bool) {
	o, ok := schema.(*object)
	if !ok {
		return
	}
	if ref, ok := o.get("$ref").(string); ok {
		if target, ok := resolveRef(ref, root).(*object); ok && !seen[target] {
			seen[target] = true
			schemaText(target, root, parts, seen)
		}
	}
	if d, ok := o.get("description").(string); ok {
		*parts = append(*parts, d)
	}
	if props, ok := o.get("properties").(*object); ok {
		for _, name := range props.keys {
			*parts = append(*parts, name)
			schemaText(props.vals[name], root, parts, seen)
		}
	}
	schemaText(o.get("items"), root, parts, seen)
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if variants, ok := o.get(key).([]any); ok {
			for _, v := range variants {
				schemaText(v, root, parts, seen)
			}
		}
	}
}

// resolveRef follows a local JSON pointer ("#" or "#/a/b") into root. A remote, missing or
// malformed reference resolves to nil: schemas come from tools and MCP servers, so a bad one
// names nothing instead of failing.
func resolveRef(ref string, root any) any {
	if ref != "#" && !strings.HasPrefix(ref, "#/") {
		return nil
	}
	cur := root
	for seg := range strings.SplitSeq(strings.TrimPrefix(ref, "#"), "/") {
		if seg == "" {
			continue
		}
		decoded, err := url.PathUnescape(seg)
		if err != nil || !utf8.ValidString(decoded) {
			return nil
		}
		key := strings.ReplaceAll(strings.ReplaceAll(decoded, "~1", "/"), "~0", "~")
		o, ok := cur.(*object)
		if !ok {
			return nil
		}
		v, ok := o.vals[key]
		if !ok {
			return nil
		}
		cur = v
	}
	if _, ok := cur.(*object); !ok {
		return nil
	}
	return cur
}

// object is a JSON object that keeps its keys in order, so a document's text follows the
// schema as written.
type object struct {
	keys []string
	vals map[string]any
}

func (o *object) get(key string) any { return o.vals[key] }

// decodeOrdered decodes JSON with objects as *object.
func decodeOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return decodeValue(dec)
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
		_, err := dec.Token() // }
		return o, err
	case json.Delim('['):
		var arr []any
		for dec.More() {
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		_, err := dec.Token() // ]
		return arr, err
	}
	return tok, nil
}

var stopWords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true, "be": true, "by": true,
	"for": true, "from": true, "in": true, "is": true, "it": true, "of": true, "on": true, "or": true,
	"that": true, "the": true, "this": true, "to": true, "with": true,
}

var (
	lowerThenUpper = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	acronymThenCap = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	notWord        = regexp.MustCompile(`[^\p{L}\p{M}\p{N}]+`)
	plainASCII     = regexp.MustCompile(`^[a-z0-9 ]*$`)
	asciiWord      = regexp.MustCompile(`^[a-z0-9]+$`)
	pluralES       = regexp.MustCompile(`(ches|shes|sses|xes|zes)$`)
)

// stem is a naive singular form, so "issues" matches "issue" and "searches" "search".
func stem(term string) string {
	switch {
	case len(term) > 4 && strings.HasSuffix(term, "ies"):
		return term[:len(term)-3] + "y"
	case len(term) > 4 && pluralES.MatchString(term):
		return term[:len(term)-2]
	case len(term) > 3 && strings.HasSuffix(term, "s") && !strings.HasSuffix(term, "ss"):
		return term[:len(term)-1]
	}
	return term
}

// Tokenize splits text into search terms: identifiers at case changes and underscores,
// lowercased, without English stop words, and with ASCII plurals folded to the singular.
// Text in scripts written without spaces (Chinese, Japanese, Thai, …) is split where the
// script changes and into overlapping pairs of characters.
func Tokenize(text string) []string {
	s := norm.NFC.String(text)
	s = lowerThenUpper.ReplaceAllString(s, "$1 $2")
	s = acronymThenCap.ReplaceAllString(s, "$1 $2")
	s = notWord.ReplaceAllString(strings.ToLower(s), " ")
	var words []string
	if plainASCII.MatchString(s) {
		words = strings.Split(s, " ")
	} else {
		for _, f := range strings.Fields(s) {
			words = append(words, segment(f)...)
		}
	}
	out := []string{}
	for _, w := range words {
		if w == "" || stopWords[w] {
			continue
		}
		if asciiWord.MatchString(w) {
			w = stem(w)
		}
		out = append(out, w)
	}
	return out
}

// unspaced are scripts written without spaces between words.
var unspaced = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar}

// scriptOf returns the index of r's script in unspaced, or -1.
func scriptOf(r rune) int {
	for i, t := range unspaced {
		if unicode.Is(t, r) {
			return i
		}
	}
	return -1
}

// segment splits one space-free word where it changes between an unspaced script and other
// text; runs in an unspaced script longer than two characters become overlapping pairs. A
// character is a base rune with the marks that follow it.
func segment(word string) []string {
	type char struct {
		text   string
		script int
	}
	var chars []char
	for _, r := range word {
		if unicode.Is(unicode.M, r) && len(chars) > 0 {
			chars[len(chars)-1].text += string(r)
			continue
		}
		chars = append(chars, char{string(r), scriptOf(r)})
	}
	var out []string
	for start := 0; start < len(chars); {
		end := start + 1
		for end < len(chars) && chars[end].script == chars[start].script {
			end++
		}
		run := chars[start:end]
		join := func(cs []char) string {
			var b strings.Builder
			for _, c := range cs {
				b.WriteString(c.text)
			}
			return b.String()
		}
		if run[0].script < 0 || len(run) <= 2 {
			out = append(out, join(run))
		} else {
			for i := 0; i+1 < len(run); i++ {
				out = append(out, join(run[i:i+2]))
			}
		}
		start = end
	}
	return out
}

// normalizeName lowercases a name and turns characters other than a-z, 0-9, _ and $ into _,
// so "dev-app" matches "dev_app".
func normalizeName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '$' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// isExactName reports whether the whole (normalized) query is the tool's name: the full name
// or the part after a "__", so "thread_read" names "mcp__app__thread_read".
func isExactName(query, name string) bool {
	n := normalizeName(name)
	return n == query || strings.HasSuffix(n, "__"+query)
}

type indexed struct {
	name       string
	nameTerms  map[string]bool
	localTerms []string // terms of the last "__" segment of the name
	textCounts map[string]int
	textLength int
	nsTerms    map[string]bool
}

func set(terms []string) map[string]bool {
	m := make(map[string]bool, len(terms))
	for _, t := range terms {
		m[t] = true
	}
	return m
}

func index(d Document) indexed {
	counts := map[string]int{}
	n := 0
	for _, t := range Tokenize(d.Text) {
		counts[t]++
		n++
	}
	segs := strings.Split(d.Name, "__")
	var local []string
	for _, t := range Tokenize(segs[len(segs)-1]) {
		if !slices.Contains(local, t) {
			local = append(local, t)
		}
	}
	return indexed{
		name: d.Name, nameTerms: set(Tokenize(d.Name)), localTerms: local,
		textCounts: counts, textLength: n, nsTerms: set(Tokenize(d.Namespace)),
	}
}

const (
	// nameWeight: a query term in the name counts this many times its IDF. The text part of a
	// term is at most k1+1 (2.2) times its IDF, so a name match beats any number of mentions.
	nameWeight = 3
	// namespaceWeight: namespace words are shared by every tool of the namespace, so they help
	// find the namespace but not the tool in it.
	namespaceWeight = 0.5
)

// Ranker ranks tools for a query with Okapi BM25 over the description, and the name and the
// namespace as separate fields (pi's Bm25Ranker):
//   - a tool that matches more of the query's terms, in any field, ranks above one that matches
//     fewer, whatever their scores;
//   - a query term in the name scores more than any number of mentions in the description;
//   - a tool whose whole local name (after the last "__") is in the query gets a bonus worth
//     one more match of every query term;
//   - a query that is exactly a tool's name ranks that tool first.
//
// Only the description is length-normalized. Ties keep document order. The zero value uses
// k1 = 1.2 and b = 0.75.
type Ranker struct {
	K1, B float64
}

// Rank returns up to limit tools that match query, best first. Tools matching no term are
// left out.
func (r Ranker) Rank(query string, docs []Document, limit int) []Match {
	k1, b := r.K1, r.B
	if k1 == 0 {
		k1 = 1.2
	}
	if b == 0 {
		b = 0.75
	}
	var terms []string
	for _, t := range Tokenize(query) {
		if !slices.Contains(terms, t) {
			terms = append(terms, t)
		}
	}
	if len(terms) == 0 || len(docs) == 0 || limit <= 0 {
		return nil
	}
	idx := make([]indexed, len(docs))
	total := 0
	for i, d := range docs {
		idx[i] = index(d)
		total += idx[i].textLength
	}
	avg := float64(total) / float64(len(idx))
	if avg == 0 {
		avg = 1
	}
	idf := make(map[string]float64, len(terms))
	bonus := 0.0
	for _, t := range terms {
		f := 0
		for _, d := range idx {
			if d.nameTerms[t] || d.textCounts[t] > 0 || d.nsTerms[t] {
				f++
			}
		}
		idf[t] = math.Log(1 + (float64(len(idx)-f)+0.5)/(float64(f)+0.5))
		bonus += idf[t]
	}
	exactQuery := normalizeName(query)
	type scored struct {
		Match
		covered int
		exact   bool
	}
	var matches []scored
	for _, d := range idx {
		lengthNorm := k1 * (1 - b + b*float64(d.textLength)/avg)
		score, covered := 0.0, 0
		for _, t := range terms {
			count := float64(d.textCounts[t])
			weight := count * (k1 + 1) / (count + lengthNorm)
			if d.nameTerms[t] {
				weight += nameWeight
			}
			if d.nsTerms[t] {
				weight += namespaceWeight
			}
			if weight > 0 {
				covered++
			}
			score += idf[t] * weight
		}
		if score == 0 {
			continue
		}
		if len(d.localTerms) > 0 && allIn(d.localTerms, terms) {
			score += bonus
		}
		matches = append(matches, scored{Match{d.name, score}, covered, isExactName(exactQuery, d.name)})
	}
	slices.SortStableFunc(matches, func(x, y scored) int {
		switch {
		case x.exact != y.exact:
			if x.exact {
				return -1
			}
			return 1
		case x.covered != y.covered:
			return y.covered - x.covered
		case x.Score != y.Score:
			if x.Score > y.Score {
				return -1
			}
			return 1
		}
		return 0
	})
	out := make([]Match, 0, min(limit, len(matches)))
	for _, m := range matches[:min(limit, len(matches))] {
		out = append(out, m.Match)
	}
	return out
}

func allIn(needles, haystack []string) bool {
	for _, n := range needles {
		if !slices.Contains(haystack, n) {
			return false
		}
	}
	return true
}
