// Command covercheck enforces per-package statement-coverage thresholds on a Go coverage
// profile.
//
//	go test -coverprofile=coverage.txt ./... && go run ./internal/cmd/covercheck -profile coverage.txt
//
// Thresholds live in coverage.json at the module root:
//
//	{"overall": 80, "packages": {"github.com/…/core/agent": 90},
//	 "unchecked": {"github.com/…/core/examples/tea": "why it has no threshold"}}
//
// A package listed in the config but absent from the profile is an error, so typos and
// untested packages cannot silently pass. Every package in the profile needs either a
// threshold or an entry in "unchecked" with the reason, so no exclusion is silent.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Config holds coverage thresholds in percent.
type Config struct {
	Overall  float64            `json:"overall"`
	Packages map[string]float64 `json:"packages"`
	// Unchecked maps packages without a threshold to the reason they have none.
	Unchecked map[string]string `json:"unchecked"`
}

// Stats counts covered and total statements.
type Stats struct{ Covered, Total int }

// Percent returns coverage in percent (100 for an empty package).
func (s Stats) Percent() float64 {
	if s.Total == 0 {
		return 100
	}
	return 100 * float64(s.Covered) / float64(s.Total)
}

func main() {
	profile := flag.String("profile", "coverage.txt", "coverage profile from go test -coverprofile")
	config := flag.String("config", "coverage.json", "thresholds file")
	flag.Parse()
	if err := run(*profile, *config, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "covercheck:", err)
		os.Exit(1)
	}
}

func run(profilePath, configPath string, out io.Writer) error {
	cfgData, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	var cfg Config
	if err := json.Unmarshal(cfgData, &cfg); err != nil {
		return fmt.Errorf("%s: %w", configPath, err)
	}
	f, err := os.Open(profilePath)
	if err != nil {
		return err
	}
	defer f.Close()
	perPkg, overall, err := Parse(f)
	if err != nil {
		return err
	}
	failures := Check(cfg, perPkg, overall)
	Report(out, cfg, perPkg, overall)
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "\n"))
	}
	return nil
}

// Parse reads a coverage profile and returns per-package and overall statement counts.
// Blocks reported more than once (e.g. by several test binaries) count once, as covered
// if any report covered them.
func Parse(r io.Reader) (map[string]Stats, Stats, error) {
	type block struct {
		stmts   int
		covered bool
	}
	blocks := map[string]*block{}
	sc := bufio.NewScanner(r)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "mode:") {
			continue
		}
		// file.go:12.34,15.2 3 1
		fields := strings.Fields(text)
		if len(fields) != 3 {
			return nil, Stats{}, fmt.Errorf("profile line %d: malformed %q", line, text)
		}
		stmts, err1 := strconv.Atoi(fields[1])
		count, err2 := strconv.Atoi(fields[2])
		if err1 != nil || err2 != nil || !strings.Contains(fields[0], ":") {
			return nil, Stats{}, fmt.Errorf("profile line %d: malformed %q", line, text)
		}
		b, ok := blocks[fields[0]]
		if !ok {
			b = &block{stmts: stmts}
			blocks[fields[0]] = b
		}
		b.covered = b.covered || count > 0
	}
	if err := sc.Err(); err != nil {
		return nil, Stats{}, err
	}
	perPkg := map[string]Stats{}
	var overall Stats
	for key, b := range blocks {
		file := key[:strings.LastIndex(key, ":")]
		pkg := path.Dir(file)
		s := perPkg[pkg]
		s.Total += b.stmts
		overall.Total += b.stmts
		if b.covered {
			s.Covered += b.stmts
			overall.Covered += b.stmts
		}
		perPkg[pkg] = s
	}
	return perPkg, overall, nil
}

// Check returns one message per threshold that is not met.
func Check(cfg Config, perPkg map[string]Stats, overall Stats) []string {
	var failures []string
	names := make([]string, 0, len(cfg.Packages))
	for name := range cfg.Packages {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		want := cfg.Packages[name]
		s, ok := perPkg[name]
		if !ok {
			failures = append(failures, fmt.Sprintf("%s: no coverage data (threshold %.1f%%)", name, want))
			continue
		}
		if s.Percent() < want {
			failures = append(failures, fmt.Sprintf("%s: %.1f%% < %.1f%%", name, s.Percent(), want))
		}
	}
	var pkgs []string
	for name := range perPkg {
		pkgs = append(pkgs, name)
	}
	sort.Strings(pkgs)
	for _, name := range pkgs {
		_, gated := cfg.Packages[name]
		reason, excused := cfg.Unchecked[name]
		switch {
		case gated && excused:
			failures = append(failures, fmt.Sprintf("%s: has a threshold and an \"unchecked\" entry", name))
		case !gated && strings.TrimSpace(reason) == "":
			failures = append(failures, fmt.Sprintf("%s: no threshold; add one, or a reason under \"unchecked\"", name))
		}
	}
	if overall.Percent() < cfg.Overall {
		failures = append(failures, fmt.Sprintf("overall: %.1f%% < %.1f%%", overall.Percent(), cfg.Overall))
	}
	return failures
}

// Report prints a coverage table.
func Report(w io.Writer, cfg Config, perPkg map[string]Stats, overall Stats) {
	names := make([]string, 0, len(perPkg))
	for name := range perPkg {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		s := perPkg[name]
		gate := "     "
		if want, ok := cfg.Packages[name]; ok {
			gate = fmt.Sprintf("≥%3.0f%%", want)
		}
		fmt.Fprintf(w, "%6.1f%% %s  %s\n", s.Percent(), gate, name)
	}
	fmt.Fprintf(w, "%6.1f%% ≥%3.0f%%  overall\n", overall.Percent(), cfg.Overall)
}
