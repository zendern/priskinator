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
	r := testgit.New(t)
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
			args := []string{"evaluate", "--repo", r.Dir, "--base", tt.base, "--head", head, "--format", "json", "--evidence-dir", dir, "--host", "gitlab.com", "--repo-name", "acme/app", "--change-id", "12"}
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
				if rec.ChangeID != "12" || recorded.String() != printed.String() {
					t.Errorf("record = %s\nwant change 12 and the printed verdict %s", data, stdout)
				}
			}
		})
	}
}

func TestEvaluateEvidenceErrors(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("head")
	args := []string{"evaluate", "--repo", r.Dir, "--base", head, "--head", head}
	for name, tt := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no repo name":     {[]string{"--evidence-dir", t.TempDir(), "--host", "git"}, exitUsage, "usage: priskinator evaluate"},
		"no host":          {[]string{"--evidence-dir", t.TempDir(), "--repo-name", "acme/app"}, exitUsage, "usage: priskinator evaluate"},
		"bad repo name":    {[]string{"--evidence-dir", t.TempDir(), "--host", "git", "--repo-name", "../app"}, exitError, "evaluation record: "},
		"missing dir":      {[]string{"--evidence-dir", filepath.Join(t.TempDir(), "missing"), "--host", "git", "--repo-name", "acme/app"}, exitError, "store evidence git/acme/app/"},
		"name without dir": {[]string{"--repo-name", "acme/app"}, exitOK, ""},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, code := runCLI(append(args, tt.args...)...)
			if code != tt.code || !strings.Contains(stderr, tt.want) || (stderr == "") != (tt.want == "") {
				t.Errorf("exit %d, stderr %q; want %d, %q", code, stderr, tt.code, tt.want)
			}
			if printed := strings.HasPrefix(stdout, "risk: "); printed != (tt.code != exitUsage) {
				t.Errorf("stdout = %q", stdout)
			}
		})
	}
}
