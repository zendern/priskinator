package changeset

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
)

func TestOriginAndDefaultBranch(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("base")
	ctx := t.Context()
	if got, err := Origin(ctx, r.Dir, Options{}); err == nil || !strings.Contains(err.Error(), "find the origin remote") {
		t.Errorf("Origin without a remote = %q, %v, want an error", got, err)
	}
	if got, err := DefaultBranch(ctx, r.Dir, Options{}); err == nil || !strings.Contains(err.Error(), "find the remote's default branch") {
		t.Errorf("DefaultBranch without a remote = %q, %v, want an error", got, err)
	}

	r.Git("remote", "add", "origin", "https://example.com/o/r.git")
	r.Git("update-ref", "refs/remotes/origin/trunk", head)
	r.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got, err := Origin(ctx, r.Dir, Options{}); err != nil || got != "https://example.com/o/r.git" {
		t.Errorf("Origin = %q, %v", got, err)
	}
	if got, err := DefaultBranch(ctx, r.Dir, Options{}); err != nil || got != "refs/remotes/origin/trunk" {
		t.Errorf("DefaultBranch = %q, %v", got, err)
	}

	r.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/heads/main")
	if got, err := DefaultBranch(ctx, r.Dir, Options{}); err == nil || got != "" {
		t.Errorf("DefaultBranch = %q, %v, want an error for a branch that isn't the remote's", got, err)
	}

	missing := Options{Git: filepath.Join(t.TempDir(), "missing-git")}
	if _, err := Origin(ctx, r.Dir, missing); err == nil {
		t.Error("Origin with a missing git succeeded")
	}
	if _, err := DefaultBranch(ctx, r.Dir, missing); err == nil {
		t.Error("DefaultBranch with a missing git succeeded")
	}
}
