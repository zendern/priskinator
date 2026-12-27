package main

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
)

// pullRequest is a repository where main moved after pull request 7 branched
// off, and the GitHub replies for it.
func pullRequest(t *testing.T) (dir, base, from, head string, replies map[string]string) {
	t.Helper()
	r := testgit.New(t)
	r.Write("a.go", "package a\n")
	from = r.Commit("base")
	r.Git("checkout", "-q", "-b", "change")
	r.Write("a.go", "package a\n\nvar a = 1\n")
	head = r.Commit("change")
	r.Git("checkout", "-q", "main")
	r.Write("other.txt", "one\n")
	base = r.Commit("main moved")
	pull := fmt.Sprintf(`{"number":7,"state":"open","base":{"ref":"main"},"head":{"sha":%q}}`, head)
	replies = map[string]string{
		"/repos/o/r":               `{"default_branch":"main"}`,
		"/repos/o/r/branches/main": fmt.Sprintf(`{"commit":{"sha":%q}}`, base),
		"/repos/o/r/pulls":         "[" + pull + "]",
		"/repos/o/r/pulls/7":       pull,
	}
	github(t, replies)
	return r.Dir, base, from, head, replies
}

// git runs one git command in dir.
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// In a clone, the flags can be left out.
func TestChangeFromTheClone(t *testing.T) {
	dir, base, from, head, _ := pullRequest(t)
	git(t, dir, "checkout", "-q", "change")
	for _, command := range []string{"evaluate", "explain"} {
		stdout, stderr, code := runCLI(command, "--repo", dir)
		if want := command + ": name the base with --base, or run \"git remote set-head origin --auto\" first: "; code != exitError || stdout != "" || !strings.HasPrefix(stderr, want) {
			t.Errorf("no default branch: exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
		}
	}
	git(t, dir, "update-ref", "refs/remotes/origin/main", base)
	git(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	for _, tt := range []struct {
		args       []string
		label      string
		base, from string
	}{
		{nil, "HEAD since it left origin/main", base, from},
		{[]string{"--head", "change"}, "change since it left origin/main", base, from},
		{[]string{"--base", from}, "from " + from + " to HEAD", from, from},
		{[]string{"--base", from, "--head", head}, "", from, from},
	} {
		want := ""
		if tt.label != "" {
			want = tt.label + ": " + tt.from + ".." + head + "\n"
		}
		for _, command := range []string{"evaluate", "explain"} {
			stdout, stderr, code := runCLI(append([]string{command, "--repo", dir}, tt.args...)...)
			if code != exitOK || stdout == "" || stderr != want {
				t.Errorf("%s %v: exit %d, stderr %q, want %q", command, tt.args, code, stderr, want)
			}
		}
		stdout, _, _ := runCLI(append([]string{"evaluate", "--repo", dir, "--format", "json"}, tt.args...)...)
		if !strings.Contains(stdout, `"base_sha": "`+tt.base) || !strings.Contains(stdout, `"head_sha": "`+head) {
			t.Errorf("evaluate %v = %s, want base %s and head %s", tt.args, stdout, tt.base, head)
		}
	}
	if stdout, stderr, code := runCLI("evaluate", "--repo", dir, "--head", "nope"); code != exitError || stderr != "" || !strings.Contains(stdout, "nope") {
		t.Errorf("unknown head: exit %d, stdout %q, stderr %q, want only the failed verdict", code, stdout, stderr)
	}
}

func TestEvaluateAPullRequest(t *testing.T) {
	dir, base, from, head, _ := pullRequest(t)
	evidence := t.TempDir()
	flags := []string{"--repository", "o/r", "--repo", dir, "--format", "json"}
	got, stderr, code := runCLI(append([]string{"evaluate", "--pr", "7", "--evidence-dir", evidence}, flags...)...)
	if code != exitOK || stderr != "o/r#7: "+from+".."+head+"\n" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{`"base_sha": "` + base, `"head_sha": "` + head, `"merge_base_sha": "` + from} {
		if !strings.Contains(got, want) {
			t.Errorf("output = %s, want %s", got, want)
		}
	}
	if gated, _, _ := runCLI(append([]string{"gate", "--pr", "7"}, flags...)...); got != gated {
		t.Errorf("evaluate printed %s\ngate printed %s", got, gated)
	}
	_, record := stored(t, evidence, "github.com/o/r")
	if !strings.Contains(string(record), `"change_id": "7"`) {
		t.Errorf("record = %s, want change 7", record)
	}

	// A flag can't make the record name another change.
	args := append([]string{"evaluate", "--pr", "7", "--change-id", "8"}, flags...)
	if stdout, stderr, code := runCLI(args...); code != exitUsage || stdout != "" || !strings.Contains(stderr, "usage: priskinator evaluate") {
		t.Errorf("--change-id: exit %d, stdout %q; want usage", code, stdout)
	}
}

func TestExplainAPullRequest(t *testing.T) {
	dir, _, from, head, replies := pullRequest(t)
	args := []string{"explain", "--repository", "o/r", "--pr", "7", "--repo", dir}
	stdout, stderr, code := runCLI(args...)
	if code != exitOK || stderr != "o/r#7: "+from+".."+head+"\n" || !strings.Contains(stdout, "effective policy (sha256 ") {
		t.Errorf("exit %d, stderr %q, output %s", code, stderr, stdout)
	}

	// The repository comes from the clone when --repository doesn't name it.
	short := []string{"explain", "--pr", "7", "--repo", dir}
	if _, stderr, code := runCLI(short...); code != exitError || !strings.HasPrefix(stderr, "explain: name the repository with --repository: find the origin remote") {
		t.Errorf("no remote: exit %d, stderr %q", code, stderr)
	}
	git(t, dir, "remote", "add", "origin", "https://gitlab.com/o/r.git")
	if _, stderr, code := runCLI(short...); code != exitError || !strings.Contains(stderr, "not a repository on github.com") {
		t.Errorf("another host: exit %d, stderr %q", code, stderr)
	}
	git(t, dir, "remote", "set-url", "origin", "git@github.com:o/r.git")
	if got, stderr, code := runCLI(short...); code != exitOK || got != stdout {
		t.Errorf("exit %d, stderr %q, want the same output as with --repository", code, stderr)
	}

	replies["/repos/o/r/pulls"] = `[]`
	for _, command := range []string{"evaluate", "explain"} {
		args[0] = command
		stdout, stderr, code = runCLI(args...)
		if want := command + ": pull request o/r#7 is not open into main"; code != exitError || stdout != "" || !strings.HasPrefix(stderr, want) {
			t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
		}
	}
}

// The scanner, policy and download flags reach a pull request's evaluation too.
func TestPullRequestTakesEveryFlag(t *testing.T) {
	dir, _, _, _, _ := pullRequest(t)
	args := []string{"explain", "--repository", "o/r", "--pr", "7", "--repo", dir}
	for flag, want := range map[string]string{
		"--ast-grep": "find ast-grep", "--gitleaks": "find gitleaks", "--org-policy": "/nonexistent/tool",
	} {
		if stdout, _, _ := runCLI(append(args, flag, "/nonexistent/tool")...); !strings.Contains(stdout, want) {
			t.Errorf("%s: output %s, want %q", flag, stdout, want)
		}
	}
	// A proxy that isn't there stops the download, so --repo was not read.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	if _, stderr, code := runCLI(append(args, "--fetch")...); code != exitError || !strings.Contains(stderr, "explain: fetch the commits: git fetch") {
		t.Errorf("--fetch: exit %d, stderr %q", code, stderr)
	}
}

func TestChangeUsage(t *testing.T) {
	for _, args := range [][]string{
		{"--pr", "-1"},
		{"--repository", "o/r"},
		{"--repository", "o/r", "--pr", "7", "--base", "a"},
		{"--repository", "o/r", "--pr", "7", "--head", "b"},
		{"--fetch"},
	} {
		for _, command := range []string{"evaluate", "explain"} {
			stdout, stderr, code := runCLI(append([]string{command}, args...)...)
			if code != exitUsage || stdout != "" || !strings.Contains(stderr, "usage: priskinator "+command) {
				t.Errorf("%s %v = %d, stdout %q; want usage", command, args, code, stdout)
			}
		}
	}
}
