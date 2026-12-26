package engine

import (
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
)

func TestOriginAndDefaultBranch(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("base")
	r.Git("remote", "add", "origin", "https://example.com/o/r.git")
	r.Git("update-ref", "refs/remotes/origin/trunk", head)
	r.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got, err := Origin(t.Context(), r.Dir); err != nil || got != "https://example.com/o/r.git" {
		t.Errorf("Origin = %q, %v", got, err)
	}
	if got, err := DefaultBranch(t.Context(), r.Dir); err != nil || got != "refs/remotes/origin/trunk" {
		t.Errorf("DefaultBranch = %q, %v", got, err)
	}
}
