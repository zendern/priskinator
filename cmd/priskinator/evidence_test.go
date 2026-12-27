package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/testgit"
)

// stored returns the only evaluation record under dir for repo, as host/owner/name.
func stored(t *testing.T, dir, repo string) (name string, data []byte) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, filepath.FromSlash(repo), "evaluations", "*.json"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("records = %v, %v; want one", paths, err)
	}
	data, err = os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Base(paths[0]), data
}

func TestEvaluateStoresEvidence(t *testing.T) {
	now = func() time.Time { return time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	// Hide the CI job the tests may run in.
	for _, name := range []string{"CI", "GITHUB_ACTIONS", "TF_BUILD", "CODEBUILD_BUILD_ID", "JENKINS_URL"} {
		t.Setenv(name, "")
	}
	r := testgit.New(t)
	r.Git("remote", "add", "origin", "git@gitlab.com:acme/app.git")
	r.Write("a.md", "one\n")
	base := r.Commit("base")
	r.Write("a.md", "two\n")
	head := r.Commit("head")

	for _, tt := range []struct {
		name, base string
		code       int
	}{{"computed", base, exitOK}, {"failed", "nope", exitError}} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			args := []string{"evaluate", "--repo", r.Dir, "--base", tt.base, "--head", head, "--format", "json", "--evidence-dir", dir, "--change-id", "12"}
			// The second run is a retry within the same second.
			for range 2 {
				stdout, stderr, code := runCLI(args...)
				if code != tt.code || stderr != "" {
					t.Fatalf("exit %d, stderr %q; want %d", code, stderr, tt.code)
				}
				name, data := stored(t, dir, "gitlab.com/acme/app")
				if !strings.HasPrefix(name, "20261224T010203Z-") {
					t.Errorf("record name = %s", name)
				}
				var rec struct {
					ChangeID string `json:"change_id"`
					Run      map[string]any
					Verdict  json.RawMessage
				}
				if err := json.Unmarshal(data, &rec); err != nil {
					t.Fatal(err)
				}
				var printed, recorded bytes.Buffer
				if err := json.Compact(&printed, []byte(stdout)); err != nil {
					t.Fatal(err)
				}
				if err := json.Compact(&recorded, rec.Verdict); err != nil {
					t.Fatal(err)
				}
				if rec.ChangeID != "12" || len(rec.Run) != 1 || rec.Run["platform"] != "local" || recorded.String() != printed.String() {
					t.Errorf("record = %s\nwant change 12, a local run and the printed verdict %s", data, stdout)
				}
			}
		})
	}
}

func TestEvaluateEvidenceErrors(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("head")
	args := []string{"evaluate", "--repo", r.Dir, "--base", head, "--head", head}
	for _, tt := range []struct{ name, origin, dir, want string }{
		{"no origin", "", t.TempDir(), "evaluate: find which repository the evidence is for: find the origin remote: "},
		{"SSH alias", "git@work:acme/app.git", t.TempDir(), "evaluate: find which repository the evidence is for: the origin remote doesn't give"},
		{"bad repo name", "https://git.example.com/acme/a+b", t.TempDir(), "evaluate: evaluation record: "},
		{"missing dir", "https://git.example.com/acme/app", filepath.Join(t.TempDir(), "missing"), "evaluate: store evidence git.example.com/acme/app/"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.origin != "" {
				r.Git("config", "remote.origin.url", tt.origin)
			}
			stdout, stderr, code := runCLI(append(args, "--evidence-dir", tt.dir)...)
			if code != exitError || !strings.HasPrefix(stderr, tt.want) || !strings.HasPrefix(stdout, "risk: ") {
				t.Errorf("exit %d, stdout %q, stderr %q; want the verdict and %q", code, stdout, stderr, tt.want)
			}
		})
	}
}
