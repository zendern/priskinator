package changeset

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
)

func TestResolveCommit(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.txt", "a\n")
	head := r.Commit("add a")
	r.Git("tag", "v1")
	ctx := context.Background()

	for _, rev := range []string{"main", "v1", "HEAD", head[:7], head} {
		got, err := ResolveCommit(ctx, r.Dir, rev, Options{})
		if err != nil || got != head {
			t.Errorf("ResolveCommit(%q) = %q, %v; want %s", rev, got, err, head)
		}
	}
	for _, rev := range []string{"", "-p", "--output=x", "nope"} {
		if _, err := ResolveCommit(ctx, r.Dir, rev, Options{}); err == nil {
			t.Errorf("ResolveCommit(%q) succeeded", rev)
		}
	}
	tree := r.Git("rev-parse", "HEAD^{tree}")
	if _, err := ResolveCommit(ctx, r.Dir, tree, Options{}); err == nil {
		t.Error("a tree resolved as a commit")
	}
	if _, err := ResolveCommit(ctx, r.Dir, "main", Options{Git: filepath.Join(t.TempDir(), "missing-git")}); err == nil {
		t.Error("ResolveCommit with a missing git succeeded")
	}
}

func TestReadFile(t *testing.T) {
	r := testgit.New(t)
	r.Write(".priskinator/policy.yaml", "version: 1\n")
	r.Write("big.txt", strings.Repeat("x", 100))
	r.Write("run.sh", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(r.Dir, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("big.txt", filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	commit := r.Commit("files")
	ctx := context.Background()

	data, ok, err := ReadFile(ctx, r.Dir, commit, ".priskinator/policy.yaml", 1<<20, Options{})
	if err != nil || !ok || string(data) != "version: 1\n" {
		t.Errorf("policy = %q, %v, %v", data, ok, err)
	}
	if data, ok, err := ReadFile(ctx, r.Dir, commit, "run.sh", 100, Options{}); err != nil || !ok || string(data) != "#!/bin/sh\n" {
		t.Errorf("executable = %q, %v, %v", data, ok, err)
	}
	if _, ok, err := ReadFile(ctx, r.Dir, commit, "big.txt", 100, Options{}); err != nil || !ok {
		t.Errorf("exactly at the limit: %v, %v", ok, err)
	}

	for _, missing := range []string{"nope.yaml", ".priskinator/other.yaml", "policy.yaml"} {
		data, ok, err := ReadFile(ctx, r.Dir, commit, missing, 1<<20, Options{})
		if err != nil || ok || data != nil {
			t.Errorf("%s: %q, %v, %v; want a miss", missing, data, ok, err)
		}
	}

	if _, _, err := ReadFile(ctx, r.Dir, commit, "big.txt", 99, Options{}); err == nil || !strings.Contains(err.Error(), "100 bytes, over the 99-byte limit") {
		t.Errorf("oversize: %v", err)
	}
	for _, p := range []string{"link", ".priskinator"} {
		if _, _, err := ReadFile(ctx, r.Dir, commit, p, 1<<20, Options{}); !errors.Is(err, ErrNotRegular) {
			t.Errorf("%s: err = %v, want ErrNotRegular", p, err)
		}
	}
	if _, _, err := ReadFile(ctx, r.Dir, "main", "big.txt", 1<<20, Options{}); err == nil {
		t.Error("a branch name was accepted as a commit ID")
	}
	if _, _, err := ReadFile(ctx, r.Dir, commit, "big.txt", 1<<20, Options{Git: filepath.Join(t.TempDir(), "missing-git")}); err == nil {
		t.Error("ReadFile with a missing git succeeded")
	}
}

func TestReadFileStepFailures(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.txt", "a\n")
	commit := r.Commit("a")
	ctx := context.Background()

	tests := []struct{ match, action, want string }{
		{"cat-file -t", injectFailure, "revision"},
		{"ls-tree", injectFailure, "look up a.txt"},
		{"cat-file -s", injectFailure, "size of a.txt"},
		{"cat-file -s", "echo notanumber; exit 0", "size of a.txt"},
		{"cat-file blob", injectFailure, "read a.txt"},
	}
	for _, tt := range tests {
		t.Run(tt.match+" "+tt.want, func(t *testing.T) {
			_, _, err := ReadFile(ctx, r.Dir, commit, "a.txt", 100, Options{Git: fakeGit(t, tt.match, tt.action)})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestMergeBase(t *testing.T) {
	r := testgit.New(t)
	fork := r.Commit("fork")
	r.Git("checkout", "-q", "-b", "change")
	head := r.Commit("change")
	r.Git("checkout", "-q", "main")
	base := r.Commit("main moved")
	ctx := context.Background()

	for _, tt := range []struct{ name, base, head, want string }{
		{"diverged", base, head, fork},
		{"head is up to date", fork, head, fork},
		{"head is already merged", base, fork, fork},
		{"same commit", head, head, head},
	} {
		if got, err := MergeBase(ctx, r.Dir, tt.base, tt.head, Options{}); err != nil || got != tt.want {
			t.Errorf("%s: MergeBase = %q, %v; want %s", tt.name, got, err, tt.want)
		}
	}
	for _, revs := range [][2]string{{"main", head}, {base, "change"}} {
		if _, err := MergeBase(ctx, r.Dir, revs[0], revs[1], Options{}); err == nil || !strings.Contains(err.Error(), "not a full commit ID") {
			t.Errorf("MergeBase(%q, %q) error = %v, want a branch name refused", revs[0], revs[1], err)
		}
	}
	if _, err := MergeBase(ctx, r.Dir, base, head, Options{Git: filepath.Join(t.TempDir(), "missing-git")}); err == nil {
		t.Error("MergeBase with a missing git succeeded")
	}
	for _, tt := range []struct{ match, want string }{
		{"rev-parse --is-shallow-repository", "check for a shallow clone"},
		{"merge-base --all", "merge base of"},
	} {
		if _, err := MergeBase(ctx, r.Dir, base, head, Options{Git: fakeGit(t, tt.match, injectFailure)}); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("failing %s: error = %v, want %q", tt.match, err, tt.want)
		}
	}
}

// TestMergeBaseRefusesUncertainHistory covers histories where the change could
// be measured from the wrong commit, which could hide part of it.
func TestMergeBaseRefusesUncertainHistory(t *testing.T) {
	ctx := context.Background()

	t.Run("criss-cross", func(t *testing.T) {
		r := testgit.New(t)
		r.Git("checkout", "-q", "-b", "change")
		change := r.Commit("change")
		r.Git("checkout", "-q", "main")
		base := r.Commit("main")
		r.Git("merge", "-q", "--no-edit", change)
		merged := r.Git("rev-parse", "HEAD")
		r.Git("checkout", "-q", "change")
		r.Git("merge", "-q", "--no-edit", base)
		head := r.Git("rev-parse", "HEAD")
		if _, err := MergeBase(ctx, r.Dir, merged, head, Options{}); err == nil || !strings.Contains(err.Error(), "2 merge bases") {
			t.Errorf("error = %v, want 2 merge bases refused", err)
		}
	})
	t.Run("unrelated", func(t *testing.T) {
		r := testgit.New(t)
		base := r.Commit("main")
		r.Git("checkout", "-q", "--orphan", "other")
		head := r.Commit("other")
		if _, err := MergeBase(ctx, r.Dir, base, head, Options{}); err == nil || !strings.Contains(err.Error(), "merge base of") {
			t.Errorf("error = %v, want no merge base", err)
		}
	})
	t.Run("shallow clone", func(t *testing.T) {
		r := testgit.New(t)
		r.Commit("one")
		head := r.Commit("two")
		clone := filepath.Join(t.TempDir(), "clone")
		r.Git("clone", "-q", "--depth", "1", "file://"+r.Dir, clone)
		if _, err := MergeBase(ctx, clone, head, head, Options{}); err == nil || !strings.Contains(err.Error(), "shallow clone") {
			t.Errorf("error = %v, want the shallow clone refused", err)
		}
	})
}

func TestListFiles(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.txt", "a\n")
	r.Write("dir/b c.txt", "b\n")
	r.Write("dir/deeper/c.go", "c\n")
	commit := r.Commit("files")
	ctx := context.Background()

	got, err := ListFiles(ctx, r.Dir, commit, Options{})
	want := []string{"a.txt", "dir/b c.txt", "dir/deeper/c.go"}
	if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("ListFiles = %q, %v; want %q", got, err, want)
	}
	if _, err := ListFiles(ctx, r.Dir, "main", Options{}); err == nil {
		t.Error("a branch name was accepted as a commit ID")
	}
	if _, err := ListFiles(ctx, r.Dir, commit, Options{Git: filepath.Join(t.TempDir(), "missing-git")}); err == nil {
		t.Error("ListFiles with a missing git succeeded")
	}
	if _, err := ListFiles(ctx, r.Dir, commit, Options{Git: fakeGit(t, "ls-tree", injectFailure)}); err == nil || !strings.Contains(err.Error(), "list files at") {
		t.Errorf("ls-tree failure: %v", err)
	}
}
