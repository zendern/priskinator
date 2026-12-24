package testgit

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRepo(t *testing.T) {
	r := New(t)
	if got := r.Git("branch", "--show-current"); got != "main" {
		t.Errorf("branch = %q, want main", got)
	}
	if got := r.Git("rev-list", "--count", "HEAD"); got != "1" {
		t.Errorf("commits after New = %s, want the root commit only", got)
	}
	root := r.Git("rev-parse", "HEAD")

	r.Write("dir/sub/a.txt", "hello\n")
	r.Symlink("sub/a.txt", "dir/link")
	head := r.Commit("add files")
	if len(head) != 40 || head == root {
		t.Fatalf("Commit = %q, want a new full commit ID", head)
	}
	if got := r.Git("show", head+":dir/sub/a.txt"); got != "hello" {
		t.Errorf("committed content = %q", got)
	}
	if got := r.Git("ls-tree", head, "dir/link"); !strings.HasPrefix(got, "120000 ") {
		t.Errorf("dir/link tree entry = %q, want a symlink", got)
	}
	if got := r.Git("log", "-1", "--format=%an <%ae> %s", head); got != "test <test@example.com> add files" {
		t.Errorf("commit = %q, want the fixed identity and message", got)
	}
	if got := r.Git("rev-parse", head+"^"); got != root {
		t.Errorf("parent = %s, want the root commit %s", got, root)
	}

	empty := r.Commit("nothing changed")
	if empty == head {
		t.Error("Commit with no changes made no commit")
	}
}

// TestCommitIDsRepeat checks that two repositories built the same way get the
// same commit IDs, so golden files can hold them.
func TestCommitIDsRepeat(t *testing.T) {
	build := func() string {
		r := New(t)
		r.Write("a.txt", "a\n")
		return r.Commit("a")
	}
	want := build()
	if again := build(); again != want {
		t.Errorf("commit IDs differ between runs: %s, %s", want, again)
	}
	// An identity or date in the environment would override the fixed ones.
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_AUTHOR_DATE", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_COMMITTER_DATE"} {
		t.Run(k, func(t *testing.T) {
			v := "Other"
			if strings.HasSuffix(k, "_DATE") {
				v = "2030-06-01T12:00:00Z"
			}
			if strings.HasSuffix(k, "_EMAIL") {
				v = "other@example.com"
			}
			t.Setenv(k, v)
			if got := build(); got != want {
				t.Errorf("with %s=%s the commit ID is %s, want %s", k, v, got, want)
			}
		})
	}
}

// TestIgnoresUserConfig checks that a global config, a system config and hooks
// cannot reach the repository.
func TestIgnoresUserConfig(t *testing.T) {
	home := t.TempDir()
	hooks := filepath.Join(home, "hooks")
	if err := os.MkdirAll(hooks, 0o750); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(home, "hook-ran")
	hook := fmt.Sprintf("#!/bin/sh\ntouch %q\nexit 1\n", marker)
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte(hook), 0o700); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(home, "gitconfig")
	cfg := "[user]\n\tname = someone\n[commit]\n\tgpgsign = true\n[core]\n\thooksPath = " + hooks + "\n"
	if err := os.WriteFile(global, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_SYSTEM", global)

	r := New(t)
	head := r.Commit("signed?")
	if got := r.Git("log", "-1", "--format=%an %G?", head); got != "test N" {
		t.Errorf("commit = %q, want author test and no signature", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook from the user's configuration ran")
	}
}

// fakeTB records a fatal failure and stops the goroutine, as testing.T does.
type fakeTB struct {
	testing.TB
	msg string
}

func (*fakeTB) Helper() {}

func (f *fakeTB) Fatal(args ...any) {
	f.msg = fmt.Sprint(args...)
	runtime.Goexit()
}

func (f *fakeTB) Fatalf(format string, args ...any) {
	f.msg = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// fatal runs fn against a repository whose failures go to a fakeTB and returns
// the failure message, or "" if fn finished.
func fatal(t *testing.T, fn func(r *Repo)) string {
	t.Helper()
	f := &fakeTB{TB: t}
	r := &Repo{t: f, Dir: New(t).Dir}
	done := make(chan bool)
	go func() {
		finished := false
		defer func() { done <- finished }()
		fn(r)
		finished = true
	}()
	if <-done {
		return ""
	}
	if f.msg == "" {
		t.Fatal("goroutine stopped without a failure message")
	}
	return f.msg
}

func TestFailuresStopTheTest(t *testing.T) {
	blocker := func(r *Repo) {
		// A file where a directory is needed makes MkdirAll and Symlink fail.
		if err := os.WriteFile(filepath.Join(r.Dir, "file"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name string
		fn   func(r *Repo)
		want string
	}{
		{"git", func(r *Repo) { r.Git("no-such-command", "x") }, "git no-such-command x: exit status 1\n"},
		{"commit", func(r *Repo) { r.Dir = filepath.Join(r.Dir, "missing"); r.Commit("m") }, "git add -A:"},
		{"mkdir", func(r *Repo) { blocker(r); r.Write("file/a.txt", "x") }, "not a directory"},
		{"write", func(r *Repo) { r.Write(".", "x") }, "is a directory"},
		{"symlink", func(r *Repo) { blocker(r); r.Symlink("target", "file") }, "file exists"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fatal(t, tt.fn)
			if !strings.Contains(got, tt.want) {
				t.Errorf("failure = %q, want it to contain %q", got, tt.want)
			}
		})
	}
	if got := fatal(t, func(r *Repo) { r.Write("ok.txt", "x") }); got != "" {
		t.Errorf("a passing helper failed: %q", got)
	}
}

func TestAtDatesLaterCommits(t *testing.T) {
	r := New(t)
	r.At("2026-03-04T05:06:07Z")
	r.Commit("dated")
	// Unix times, because git versions differ in how they print UTC.
	if got, want := r.Git("log", "--format=%at %ct"), "1772600767 1772600767\n1767225600 1767225600"; got != want {
		t.Errorf("dates\n%s\nwant\n%s", got, want)
	}
}
