package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/testgit"
)

func simulated(t *testing.T) *testgit.Repo {
	t.Helper()
	real := now
	t.Cleanup(func() { now = real })
	now = func() time.Time { return time.Date(2026, time.June, 10, 12, 0, 0, 0, time.UTC) }

	r := testgit.New(t)
	for _, c := range []struct{ date, path, subject string }{
		{"2026-03-12T11:59:59Z", "README.md", "docs: over 90 days ago (#1)"},
		{"2026-03-12T12:00:00Z", "README.md", "docs: 90 days ago (#2)"},
		{"2026-06-01T00:00:00Z", ".github/workflows/ci.yml", "ci: add a workflow (#3)"},
		{"2026-06-02T00:00:00Z", "README.md", "docs: pushed to main"},
		{"2026-06-10T12:00:00Z", "README.md", "docs: right now (#4)"},
	} {
		r.At(c.date)
		r.Write(c.path, c.subject+"\n")
		r.Commit(c.subject)
	}
	return r
}

func TestSimulateGolden(t *testing.T) {
	r := simulated(t)
	for name, args := range map[string][]string{
		"simulate-human.txt": {},
		"simulate-csv.csv":   {"--format", "csv"},
	} {
		out, stderr, code := runCLI(append([]string{"simulate", "--repo", r.Dir}, args...)...)
		if code != exitOK || stderr != "" {
			t.Fatalf("%s: exit %d, stderr %q", name, code, stderr)
		}
		golden(t, name, out)
	}
}

func TestSimulateFlags(t *testing.T) {
	r := simulated(t)
	r.Git("branch", "old", "HEAD~3")
	strict := writeFile(t, "version: 1\nscoring:\n  floors:\n    - {paths: [\"**/*.md\"], risk: high}\n")
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"dates":      {[]string{"--since", "2026-06-01", "--until", "2026-06-02"}, "merged pull requests: 1\ncommits skipped: 0"},
		"times":      {[]string{"--since", "2026-06-01T00:00:01Z", "--until", "2026-06-10T12:00:01Z"}, "merged pull requests: 1\ncommits skipped: 1"},
		"days":       {[]string{"--since", "91d", "--until", "20d"}, "merged pull requests: 2\ncommits skipped: 0"},
		"branch":     {[]string{"--branch", "old"}, "merged pull requests: 1\n"},
		"policy":     {[]string{"--policy", strict}, "high               2  100%"},
		"org policy": {[]string{"--org-policy", strict}, "high               2  100%"},
		"json":       {[]string{"--format", "json"}, `"version": "dev"`},
		"gitleaks":   {[]string{"--gitleaks", "/nonexistent/gitleaks", "--format", "json"}, "find gitleaks"},
	} {
		out, stderr, code := runCLI(append([]string{"simulate", "--repo", r.Dir}, tc.args...)...)
		if code != exitOK || !strings.Contains(out, tc.want) {
			t.Errorf("%s: exit %d, stderr %q, want %q in\n%s", name, code, stderr, tc.want, out)
		}
	}
}

func TestSimulateFromGitHub(t *testing.T) {
	r := simulated(t)
	direct := r.Git("rev-parse", "HEAD~1")
	replies := map[string]string{
		"/repos/o/r/pulls":           fmt.Sprintf(`[{"number":8,"title":"Rebased","updated_at":"2026-06-02T00:00:00Z","merged_at":"2026-06-02T00:00:00Z","merge_commit_sha":%q}]`, direct),
		"/repos/o/r/pulls/8/commits": `[{"commit":{"message":"docs: pushed to main","author":{"date":"2026-06-02T00:00:00Z"}}}]`,
	}
	github(t, replies)
	args := []string{"simulate", "--repo", r.Dir, "--github"}
	if _, stderr, code := runCLI(args...); code != exitError || !strings.HasPrefix(stderr, "simulate: name the repository with --repository: ") {
		t.Errorf("no remote: exit %d, stderr %q", code, stderr)
	}
	r.Git("remote", "add", "origin", "https://github.com/o/r.git")
	const want = "merged pull requests: 1\ncommits skipped: 2 "
	for _, args := range [][]string{args, append(args, "--repository", "o/r")} {
		if out, stderr, code := runCLI(args...); code != exitOK || !strings.Contains(out, want) {
			t.Errorf("%v: exit %d, stderr %q, want %q in\n%s", args, code, stderr, want, out)
		}
	}
	if _, stderr, code := runCLI(append(args, "--repository", "o/other")...); code != exitError || !strings.Contains(stderr, "simulate: merged pull requests in o/other") {
		t.Errorf("another repository: exit %d, stderr %q", code, stderr)
	}
}

func TestSimulateUsageErrors(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{"--nope", "usage: priskinator simulate"},
		{"extra", "usage: priskinator simulate"},
		{"--repository o/r", "usage: priskinator simulate"},
		{"--format markdown", "usage: priskinator simulate"},
		{"--since soon", `--since: "soon" is not a date`},
		{"--since -5d", `--since: "-5d" is not a number of days`},
		{"--until xd", `--until: "xd" is not a number of days`},
		{"--until 2026-13-01", `--until: "2026-13-01" is not a date`},
	} {
		out, stderr, code := runCLI(append([]string{"simulate"}, strings.Fields(tc.args)...)...)
		if code != exitUsage || out != "" || !strings.Contains(stderr, tc.want) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want %q", tc.args, code, out, stderr, tc.want)
		}
	}
}

func TestSimulateErrors(t *testing.T) {
	r := simulated(t)
	_, stderr, code := runCLI("simulate", "--repo", r.Dir, "--branch", "nope")
	if code != exitError || !strings.Contains(stderr, "simulate: resolve nope") {
		t.Errorf("unknown branch: exit %d, stderr %q", code, stderr)
	}
	var errs strings.Builder
	if code := run([]string{"simulate", "--repo", r.Dir}, failingWriter{}, &errs); code != exitError || !strings.Contains(errs.String(), "write simulation:") {
		t.Errorf("failed write: exit %d, stderr %q", code, errs.String())
	}
}
