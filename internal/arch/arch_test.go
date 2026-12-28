// Package arch holds only this test, which reads the module's import graph
// with go list and fails when a package imports outside its layer, or when the
// offline layers pull in the network or the adapters, even indirectly (ADR
// 0022). depguard checks each file's direct imports; this test checks every
// package, including new ones, and their transitive dependencies. It has no
// non-test files, so mutation testing skips it.
package arch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/zendern/priskinator/"

// allowed lists, for each package in the module, the module packages it may
// import outside its tests (ADR 0022). The layers depend in one direction:
// cmd -> gate -> engine and report -> the core -> nothing. A package missing from this
// table fails the test, so a new package must be placed in a layer, and
// widening an entry needs the ADR that allows it.
var allowed = map[string][]string{
	"cmd/priskinator": {"internal/engine", "internal/evidence", "internal/evidence/sink", "internal/evidence/sink/file", "internal/gate", "internal/report"},

	// The gate connects the engine and report to the adapters (ADR 0022).
	"internal/gate": {"internal/broker", "internal/engine", "internal/fetch", "internal/forge/github", "internal/report", "internal/verdict"},

	"internal/engine": {"internal/changeset", "internal/content", "internal/fixture", "internal/fixture/changes", "internal/policy", "internal/scoring", "internal/triggers", "internal/verdict"},
	"internal/report": {"internal/fixture", "internal/policy", "internal/scoring", "internal/verdict"},

	"internal/verdict":   {"internal/changeset", "internal/policy", "internal/scoring", "internal/triggers"},
	"internal/scoring":   {"internal/changeset", "internal/policy"},
	"internal/triggers":  {"internal/changeset", "internal/policy"},
	"internal/content":   {"internal/changeset", "internal/policy"},
	"internal/changeset": {},
	"internal/policy":    {},

	// Adapters take the core's types as data (ADR 0011).
	"internal/ai":                       {"internal/ai/provider", "internal/changeset", "internal/content", "internal/policy", "internal/verdict"},
	"internal/ai/provider":              {},
	"internal/ai/provider/anthropic":    {"internal/ai/provider"},
	"internal/ai/provider/bedrock":      {"internal/ai/provider", "internal/ai/provider/anthropic"},
	"internal/ai/provider/openai":       {"internal/ai/provider"},
	"internal/ai/provider/providertest": {"internal/ai/provider"},
	"internal/ai/provider/vertex":       {"internal/ai/provider", "internal/ai/provider/anthropic"},
	"internal/broker":                   {},
	"internal/evidence":                 {"internal/policy", "internal/report", "internal/verdict"},
	"internal/evidence/sink":            {"internal/evidence"},
	"internal/evidence/sink/file":       {"internal/evidence", "internal/evidence/sink"},
	"internal/fetch":                    {},
	"internal/forge/github":             {"internal/changeset", "internal/policy", "internal/report", "internal/verdict"},

	// Fixtures, the test helpers and this package. internal/testgit and
	// internal/fixture/fixturetest are imported only by tests, so no entry lists
	// them and depguard's test-helpers rule checks the files.
	"internal/fixture":             {},
	"internal/testgit":             {},
	"internal/fixture/changes":     {"internal/changeset", "internal/fixture"},
	"internal/fixture/fixturetest": {"internal/fixture"},
	"internal/arch":                {},
	"internal/e2e":                 {},
}

// offline are the packages that must not reach the network or the adapters,
// even through a dependency: the evaluation core (ADR 0011) and the renderer
// (ADR 0022).
var offline = []string{
	"internal/changeset", "internal/content", "internal/engine", "internal/policy",
	"internal/report", "internal/scoring", "internal/triggers", "internal/verdict",
}

// forbiddenOffline are dependencies an offline package may not have. An entry
// ending in "/" matches every package under it.
var forbiddenOffline = []string{
	"net", "net/http/", "net/http", "net/rpc", "net/smtp", "crypto/tls",
	"github.com/google/go-github/", "github.com/anthropics/anthropic-sdk-go/",
	module + "internal/forge", module + "internal/forge/",
	module + "internal/broker", module + "internal/broker/",
	module + "internal/fetch", module + "internal/fetch/",
	module + "internal/ai", module + "internal/ai/",
	module + "internal/evidence", module + "internal/evidence/",
}

// pkg is the part of go list's output the checks read.
type pkg struct {
	ImportPath string
	Imports    []string
	Deps       []string
}

func TestLayers(t *testing.T) {
	pkgs, err := listModule()
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) < len(allowed)/2 {
		t.Fatalf("go list found %d packages; is the test running inside the module?", len(pkgs))
	}
	for _, v := range check(pkgs) {
		t.Error(v)
	}
}

// listModule runs go list over every package in the module.
func listModule() ([]pkg, error) {
	cmd := exec.Command("go", "list", "-json=ImportPath,Imports,Deps", module+"...")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("go list: %w\n%s", err, exit.Stderr)
		}
		return nil, fmt.Errorf("go list: %w", err)
	}
	return decode(strings.NewReader(string(out)))
}

// decode reads go list's stream of JSON objects.
func decode(r io.Reader) ([]pkg, error) {
	var pkgs []pkg
	dec := json.NewDecoder(r)
	for {
		var p pkg
		err := dec.Decode(&p)
		if errors.Is(err, io.EOF) {
			return pkgs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}

// check returns one message per broken rule.
func check(pkgs []pkg) []string {
	var out []string
	for _, p := range pkgs {
		name, ok := strings.CutPrefix(p.ImportPath, module)
		if !ok {
			continue
		}
		may, known := allowed[name]
		if !known {
			out = append(out, fmt.Sprintf("%s is in no layer: add it to allowed in internal/arch (ADR 0022)", name))
			continue
		}
		for _, imp := range p.Imports {
			dep, inModule := strings.CutPrefix(imp, module)
			if inModule && !slices.Contains(may, dep) {
				out = append(out, fmt.Sprintf("%s imports %s, outside its layer (ADR 0022)", name, dep))
			}
		}
		if strings.HasPrefix(name, "cmd/") && slices.Contains(p.Deps, "testing") {
			out = append(out, fmt.Sprintf("%s depends on testing, which must stay out of the binary: run fixtures through internal/fixture, not a test helper (ADR 0010)", name))
		}
		if !slices.Contains(offline, name) {
			continue
		}
		for _, dep := range p.Deps {
			if forbidden(dep) {
				out = append(out, fmt.Sprintf("%s depends on %s, but it must stay offline and adapter-free (ADR 0011, ADR 0022)", name, dep))
			}
		}
	}
	return out
}

func forbidden(dep string) bool {
	for _, f := range forbiddenOffline {
		if dep == f || (strings.HasSuffix(f, "/") && strings.HasPrefix(dep, f)) {
			return true
		}
	}
	return false
}

func TestCheckFindsViolations(t *testing.T) {
	pkgs := []pkg{
		{ImportPath: module + "cmd/priskinator", Imports: []string{"fmt", module + "internal/engine", module + "internal/changeset"}, Deps: []string{"flag", "testing"}},
		{ImportPath: module + "internal/fixture/fixturetest", Deps: []string{"testing"}},
		{ImportPath: module + "internal/report", Imports: []string{module + "internal/verdict"}, Deps: []string{"io", "net/http/httptrace"}},
		{ImportPath: module + "internal/policy", Deps: []string{"net/netip", "net/url", "github.com/google/go-github/v70/github"}},
		{ImportPath: module + "internal/engine", Deps: []string{module + "internal/evidence", "net"}},
		{ImportPath: module + "internal/forge/github", Imports: []string{module + "internal/verdict"}, Deps: []string{"net/http"}},
		{ImportPath: module + "internal/unplaced", Imports: []string{module + "internal/engine"}},
		{ImportPath: "golang.org/x/text/language", Imports: []string{module + "internal/policy"}},
	}
	want := []string{
		"cmd/priskinator imports internal/changeset, outside its layer (ADR 0022)",
		"cmd/priskinator depends on testing, which must stay out of the binary: run fixtures through internal/fixture, not a test helper (ADR 0010)",
		"internal/report depends on net/http/httptrace, but it must stay offline and adapter-free (ADR 0011, ADR 0022)",
		"internal/policy depends on github.com/google/go-github/v70/github, but it must stay offline and adapter-free (ADR 0011, ADR 0022)",
		"internal/engine depends on " + module + "internal/evidence, but it must stay offline and adapter-free (ADR 0011, ADR 0022)",
		"internal/engine depends on net, but it must stay offline and adapter-free (ADR 0011, ADR 0022)",
		"internal/unplaced is in no layer: add it to allowed in internal/arch (ADR 0022)",
	}
	if got := check(pkgs); !slices.Equal(got, want) {
		t.Errorf("check =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestForbidden(t *testing.T) {
	for dep, want := range map[string]bool{
		"net":                          true,
		"net/http":                     true,
		"net/http/httputil":            true,
		"net/url":                      false,
		"net/netip":                    false,
		"network":                      false,
		"crypto/tls":                   true,
		"crypto/sha256":                false,
		module + "internal/forge":      true,
		module + "internal/forge/x":    true,
		module + "internal/forgery":    false,
		module + "internal/ai":         true,
		module + "internal/ai/x":       true,
		module + "internal/evidence":   true,
		module + "internal/broker":     true,
		module + "internal/fetch":      true,
		"github.com/google/go-github/": true,
		"github.com/anthropics/anthropic-sdk-go/v2": true,
	} {
		if got := forbidden(dep); got != want {
			t.Errorf("forbidden(%q) = %v, want %v", dep, got, want)
		}
	}
}

func TestDecode(t *testing.T) {
	got, err := decode(strings.NewReader(`{"ImportPath":"a","Imports":["b"]}{"ImportPath":"c","Deps":["d"]}`))
	if err != nil || len(got) != 2 || got[0].ImportPath != "a" || got[0].Imports[0] != "b" || got[1].Deps[0] != "d" {
		t.Errorf("decode = %+v, %v", got, err)
	}
	if _, err := decode(strings.NewReader(`{"ImportPath":`)); err == nil {
		t.Error("decode accepted truncated output")
	}
}
