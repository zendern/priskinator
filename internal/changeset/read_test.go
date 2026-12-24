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
