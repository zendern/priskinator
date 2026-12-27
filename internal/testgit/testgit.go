// Package testgit builds scratch git repositories for tests. It is imported
// only from _test.go files: depguard's test-helpers rule and the internal/arch layer
// table keep it out of production code.
//
// Every command runs real git with an isolated, signing-free configuration and
// no hooks, so tests behave the same on any machine (ADR 0005). Each helper
// stops the test on failure, so callers never check errors.
package testgit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// config is passed to every git command: a fixed identity, no signing, no
// hooks and a fixed default branch, whatever the user's own configuration.
var config = []string{
	"-c", "user.name=test", "-c", "user.email=test@example.com",
	"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false",
	"-c", "core.hooksPath=/dev/null", "-c", "init.defaultBranch=main",
}

// env keeps git from reading the user's global or system configuration, and
// fixes the author and committer names, emails and dates, which would
// otherwise override user.name and user.email when set in the environment.
// The same commands then give the same commit IDs on every machine, and golden
// files can hold them.
var env = []string{
	"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
	"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z",
	"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
}

// Repo is a scratch git repository in a temporary directory that the test
// removes when it ends.
type Repo struct {
	t testing.TB
	// Dir is the repository's working tree.
	Dir string
	// date, when set, is the author and committer date of new commits.
	date string
}

// New creates a repository on branch main with one empty root commit, so the
// first commit a test makes has a parent.
func New(t testing.TB) *Repo {
	t.Helper()
	r := &Repo{t: t, Dir: t.TempDir()}
	r.Git("init", "-q", "-b", "main")
	r.Git("commit", "-q", "--allow-empty", "-m", "root")
	return r
}

// Git runs git in the repository and returns its trimmed combined output.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	// The arguments come from the calling test, never from outside input.
	cmd := exec.Command("git", append(append([]string(nil), config...), args...)...) //nolint:gosec // G204: test-only helper; the test chooses the arguments
	cmd.Dir = r.Dir
	cmd.Env = append(os.Environ(), env...)
	if r.date != "" {
		cmd.Env = append(cmd.Env, "GIT_AUTHOR_DATE="+r.date, "GIT_COMMITTER_DATE="+r.date)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// At sets the author and committer date of the commits made after it, as an
// RFC 3339 time. Without it, every commit has the same fixed date.
func (r *Repo) At(date string) { r.date = date }

// Write writes content to path, relative to the working tree, creating its
// directories.
func (r *Repo) Write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.Dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// Symlink creates a symbolic link at path, relative to the working tree,
// pointing at target.
func (r *Repo) Symlink(target, path string) {
	r.t.Helper()
	if err := os.Symlink(target, filepath.Join(r.Dir, path)); err != nil {
		r.t.Fatal(err)
	}
}

// Commit stages every change and commits it, even when nothing changed, and
// returns the new commit's full ID. The same commits made in the same order
// get the same IDs on every run.
func (r *Repo) Commit(msg string) string {
	r.t.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "--allow-empty", "-m", msg)
	return r.Git("rev-parse", "HEAD")
}
