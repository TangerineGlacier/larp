package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const profile = `mode: atomic
example.com/m/a/x.go:1.1,2.2 4 1
example.com/m/a/x.go:3.1,4.2 6 0
example.com/m/a/x.go:3.1,4.2 6 2
example.com/m/b/y.go:1.1,2.2 5 0
`

func TestParseMergesDuplicateBlocks(t *testing.T) {
	per, overall, err := Parse(strings.NewReader(profile))
	if err != nil {
		t.Fatal(err)
	}
	if got := per["example.com/m/a"]; got != (Stats{Covered: 10, Total: 10}) {
		t.Errorf("a = %+v, want 10/10 (duplicate block covered by one report)", got)
	}
	if got := per["example.com/m/b"]; got != (Stats{Covered: 0, Total: 5}) {
		t.Errorf("b = %+v", got)
	}
	if overall != (Stats{Covered: 10, Total: 15}) {
		t.Errorf("overall = %+v", overall)
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	for _, bad := range []string{"x.go:1.1,2.2 4\n", "x.go:1.1,2.2 a 1\n", "nocolon 1 1\n"} {
		if _, _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("Parse(%q) succeeded", bad)
		}
	}
}

func TestCheck(t *testing.T) {
	per := map[string]Stats{"p/a": {9, 10}, "p/b": {5, 10}}
	overall := Stats{14, 20}
	cfg := Config{Overall: 80, Packages: map[string]float64{"p/a": 90, "p/b": 60, "p/missing": 50}}
	got := strings.Join(Check(cfg, per, overall), "\n")
	for _, want := range []string{"p/b: 50.0% < 60.0%", "p/missing: no coverage data", "overall: 70.0% < 80.0%"} {
		if !strings.Contains(got, want) {
			t.Errorf("failures missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "p/a") {
		t.Errorf("p/a meets its threshold but was reported:\n%s", got)
	}
	if fails := Check(Config{Packages: map[string]float64{"p/a": 90}, Unchecked: map[string]string{"p/b": "demo code"}}, per, overall); len(fails) != 0 {
		t.Errorf("unexpected failures %v", fails)
	}
}

func TestEveryPackageNeedsAThresholdOrAReason(t *testing.T) {
	per := map[string]Stats{"p/a": {9, 10}, "p/b": {5, 10}}
	cases := map[string]Config{
		"missing": {Packages: map[string]float64{"p/a": 90}},
		"blank":   {Packages: map[string]float64{"p/a": 90}, Unchecked: map[string]string{"p/b": "  "}},
		"both":    {Packages: map[string]float64{"p/a": 90, "p/b": 10}, Unchecked: map[string]string{"p/b": "x"}},
	}
	for name, cfg := range cases {
		if fails := Check(cfg, per, Stats{14, 20}); len(fails) != 1 || !strings.Contains(fails[0], "p/b") {
			t.Errorf("%s: %v", name, fails)
		}
	}
}

func TestEmptyPackageIsFullyCovered(t *testing.T) {
	if (Stats{}).Percent() != 100 {
		t.Fatal("empty package should count as 100%")
	}
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	prof := filepath.Join(dir, "c.txt")
	cfg := filepath.Join(dir, "c.json")
	must(t, os.WriteFile(prof, []byte(profile), 0o600))

	must(t, os.WriteFile(cfg, []byte(`{"overall": 50, "packages": {"example.com/m/a": 100}, "unchecked": {"example.com/m/b": "fixture"}}`), 0o600))
	var out bytes.Buffer
	if err := run(prof, cfg, &out); err != nil {
		t.Fatalf("run: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "100.0% ≥100%  example.com/m/a") {
		t.Errorf("report:\n%s", out.String())
	}

	must(t, os.WriteFile(cfg, []byte(`{"overall": 90}`), 0o600))
	if err := run(prof, cfg, &out); err == nil {
		t.Error("run passed despite overall 66.7% < 90%")
	}
	must(t, os.WriteFile(cfg, []byte(`{not json`), 0o600))
	if err := run(prof, cfg, &out); err == nil {
		t.Error("run accepted invalid config")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
