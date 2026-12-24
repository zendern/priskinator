package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

// repo is a scratch git repository for the CLI tests.
type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.git("commit", "-q", "--allow-empty", "-m", "root")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{
		"-c", "user.name=test", "-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null",
	}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) commit(msg string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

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
	docs := newRepo(t)
	docs.write("README.md", "# readme\n")
	docs.write("gen/api.go", "package gen\n")
	docs.write(".gitattributes", "gen/** linguist-generated\n")
	docsBase := docs.commit("base")
	docs.write("README.md", "# readme\n\nMore words.\n")
	docs.write("gen/api.go", "package gen\n\nvar X = 1\n")
	docsHead := docs.commit("docs")

	loose := newRepo(t)
	loose.write(".priskinator/policy.yaml", "version: 1\nlimits:\n  max_changed_lines: 4000\n")
	looseBase := loose.commit("base")
	loose.write(".priskinator/policy.yaml", "version: 1\nlimits:\n  max_changed_lines: 9000\n")
	looseHead := loose.commit("loosen")

	org := writeFile(t, "version: 99\n")

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"docs.txt", []string{"--repo", docs.dir, "--base", docsBase, "--head", docsHead}, exitOK},
		{"docs.json", []string{"--repo", docs.dir, "--base", docsBase, "--head", docsHead, "--format", "json"}, exitOK},
		{"loosening.txt", []string{"--repo", loose.dir, "--base", looseBase, "--head", looseHead}, exitOK},
		{"loosening.json", []string{"--repo", loose.dir, "--base", looseBase, "--head", looseHead, "--format", "json"}, exitOK},
		{"org-invalid.txt", []string{"--repo", docs.dir, "--base", docsBase, "--head", docsHead, "--org-policy", org}, exitError},
		{"org-invalid.json", []string{"--repo", docs.dir, "--base", docsBase, "--head", docsHead, "--org-policy", org, "--format", "json"}, exitError},
		{"docs.md", []string{"--repo", docs.dir, "--base", docsBase, "--head", docsHead, "--format", "markdown"}, exitOK},
		{"loosening.md", []string{"--repo", loose.dir, "--base", looseBase, "--head", looseHead, "--format", "markdown"}, exitOK},
		{"org-invalid.md", []string{"--repo", docs.dir, "--base", docsBase, "--head", docsHead, "--org-policy", org, "--format", "markdown"}, exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, code := runCLI(append([]string{"evaluate"}, tt.args...)...)
			if code != tt.code {
				t.Errorf("exit code = %d, want %d (stderr: %q)", code, tt.code, stderr)
			}
			if strings.HasSuffix(tt.name, ".json") && !json.Valid([]byte(stdout)) {
				t.Errorf("output is not JSON: %s", stdout)
			}
			golden(t, tt.name, stdout)
		})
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

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestEvaluateWriteFailure(t *testing.T) {
	r := newRepo(t)
	head := r.commit("head")
	for _, format := range []string{"human", "json", "markdown"} {
		var stderr bytes.Buffer
		code := run([]string{"evaluate", "--repo", r.dir, "--base", head, "--head", head, "--format", format}, failingWriter{}, &stderr)
		if code != exitError || !strings.Contains(stderr.String(), "write verdict: disk full") {
			t.Errorf("%s: exit %d, stderr %q", format, code, stderr.String())
		}
	}
}
