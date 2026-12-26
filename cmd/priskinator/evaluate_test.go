package main

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/zendern/priskinator/internal/report"
	"github.com/zendern/priskinator/internal/testgit"
)

var update = flag.Bool("update", false, "rewrite golden files")

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "org.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// golden compares got with testdata/evaluate/<name>, or rewrites it with -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "evaluate", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s mismatch (run go test -update to accept)\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func runCLI(args ...string) (string, string, int) {
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return stdout.String(), stderr.String(), code
}

func TestEvaluateGolden(t *testing.T) {
	docs := testgit.New(t)
	docs.Write("README.md", "# readme\n")
	docs.Write("gen/api.go", "package gen\n")
	docs.Write(".gitattributes", "gen/** linguist-generated\n")
	docsBase := docs.Commit("base")
	docs.Write("README.md", "# readme\n\nMore words.\n")
	docs.Write("gen/api.go", "package gen\n\nvar X = 1\n")
	docsHead := docs.Commit("docs")

	loose := testgit.New(t)
	loose.Write(".priskinator/policy.yaml", "version: 1\nlimits:\n  max_changed_lines: 4000\n")
	looseBase := loose.Commit("base")
	loose.Write(".priskinator/policy.yaml", "version: 1\nlimits:\n  max_changed_lines: 9000\n")
	looseHead := loose.Commit("loosen")

	gone := testgit.New(t)
	gone.Write(".priskinator/policy.yaml", "version: 1\nlimits:\n  max_changed_lines: 4000\ntriggers:\n  repo.payments:\n    paths: [\"payments/**\"]\n    risk: high\n")
	goneBase := gone.Commit("base")
	gone.Git("rm", "-q", ".priskinator/policy.yaml")
	goneHead := gone.Commit("delete policy")
	gone.Write(".priskinator/policy.yaml", "version: 1\nlimits:\n  max_changed_lines: four thousand\n")
	brokenHead := gone.Commit("break policy")

	org := writeFile(t, "version: 99\n")

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"docs.txt", []string{"--repo", docs.Dir, "--base", docsBase, "--head", docsHead}, exitOK},
		{"docs.json", []string{"--repo", docs.Dir, "--base", docsBase, "--head", docsHead, "--format", "json"}, exitOK},
		{"loosening.txt", []string{"--repo", loose.Dir, "--base", looseBase, "--head", looseHead}, exitOK},
		{"loosening.json", []string{"--repo", loose.Dir, "--base", looseBase, "--head", looseHead, "--format", "json"}, exitOK},
		{"org-invalid.txt", []string{"--repo", docs.Dir, "--base", docsBase, "--head", docsHead, "--org-policy", org}, exitError},
		{"org-invalid.json", []string{"--repo", docs.Dir, "--base", docsBase, "--head", docsHead, "--org-policy", org, "--format", "json"}, exitError},
		{"docs.md", []string{"--repo", docs.Dir, "--base", docsBase, "--head", docsHead, "--format", "markdown"}, exitOK},
		{"loosening.md", []string{"--repo", loose.Dir, "--base", looseBase, "--head", looseHead, "--format", "markdown"}, exitOK},
		{"policy-deleted.txt", []string{"--repo", gone.Dir, "--base", goneBase, "--head", goneHead}, exitOK},
		{"policy-invalid.txt", []string{"--repo", gone.Dir, "--base", goneBase, "--head", brokenHead}, exitOK},
		{"org-invalid.md", []string{"--repo", docs.Dir, "--base", docsBase, "--head", docsHead, "--org-policy", org, "--format", "markdown"}, exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, code := runCLI(append([]string{"evaluate"}, tt.args...)...)
			if code != tt.code {
				t.Errorf("exit code = %d, want %d (stderr: %q)", code, tt.code, stderr)
			}
			if strings.HasSuffix(tt.name, ".json") {
				checkJSON(t, stdout)
			}
			if again, _, _ := runCLI(append([]string{"evaluate"}, tt.args...)...); again != stdout {
				t.Errorf("a second run printed different output:\n%s\n---\n%s", stdout, again)
			}
			golden(t, tt.name, stdout)
		})
	}
}

// checkJSON fails the test unless out is a JSON verdict that matches the
// published schema.
func checkJSON(t *testing.T, out string) {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(report.SchemaJSON()))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("verdict.json", doc); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile("verdict.json")
	if err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(strings.NewReader(out))
	if err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if err := schema.Validate(inst); err != nil {
		t.Errorf("output does not match the verdict schema: %v\n%s", err, out)
	}
}

// TestEvaluateRuleWithoutRisk checks that a custom rule with no risk still
// gives a verdict that rates high and matches the schema.
func TestEvaluateRuleWithoutRisk(t *testing.T) {
	r := testgit.New(t)
	r.Write(".priskinator/policy.yaml", "version: 1\ntriggers:\n  repo.docs:\n    paths: [\"docs/**\"]\n")
	base := r.Commit("base")
	r.Write("docs/a.md", "a\n")
	head := r.Commit("head")
	stdout, stderr, code := runCLI("evaluate", "--repo", r.Dir, "--base", base, "--head", head, "--format", "json")
	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	checkJSON(t, stdout)
	if !strings.Contains(stdout, `"risk": "high"`) || !strings.Contains(stdout, `"repo.docs"`) {
		t.Errorf("output = %s, want repo.docs fired at high risk", stdout)
	}
}

func TestEvaluateUsage(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--base", "main"},
		{"--head", "main"},
		{"--base", "main", "--head", "main", "--format", "yaml"},
		{"--base", "main", "--head", "main", "extra"},
		{"--bogus"},
	} {
		stdout, stderr, code := runCLI(append([]string{"evaluate"}, args...)...)
		if code != exitUsage || stdout != "" || !strings.Contains(stderr, "usage: priskinator evaluate") {
			t.Errorf("evaluate %v = %d, stdout %q, stderr %q; want usage", args, code, stdout, stderr)
		}
	}
}

func TestEvaluateTakesTheAstGrepFlag(t *testing.T) {
	_, stderr, code := runCLI("evaluate", "--bogus")
	if code != exitUsage || !strings.Contains(stderr, "-ast-grep string") || !strings.Contains(stderr, "default: ast-grep on PATH") {
		t.Fatalf("usage = %q, want the --ast-grep flag listed", stderr)
	}
	r := testgit.New(t)
	head := r.Commit("head")
	if _, stderr, code := runCLI("evaluate", "--repo", r.Dir, "--base", head, "--head", head, "--ast-grep", "/nonexistent/ast-grep"); code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}

func TestEvaluateTakesTheGitleaksFlag(t *testing.T) {
	r := testgit.New(t)
	base := r.Commit("base")
	r.Write("a.txt", "a\n")
	head := r.Commit("head")
	stdout, _, code := runCLI("evaluate", "--repo", r.Dir, "--base", base, "--head", head, "--gitleaks", "/nonexistent/gitleaks")
	if code != exitOK || !strings.Contains(stdout, "find gitleaks") {
		t.Fatalf("exit %d, output %q; want the given gitleaks looked for", code, stdout)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestEvaluateWriteFailure(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("head")
	for _, format := range []string{"human", "json", "markdown"} {
		var stderr bytes.Buffer
		code := run([]string{"evaluate", "--repo", r.Dir, "--base", head, "--head", head, "--format", format}, failingWriter{}, &stderr)
		if code != exitError || !strings.Contains(stderr.String(), "write verdict: disk full") {
			t.Errorf("%s: exit %d, stderr %q", format, code, stderr.String())
		}
	}
}
