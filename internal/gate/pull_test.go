package gate

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/engine"
)

func TestPull(t *testing.T) {
	req, f := change(t)
	head := req.HeadSHA
	f.single = pull(7, "trunk", head)
	req.HeadSHA, req.OrgPolicyPath, req.AstGrep, req.Gitleaks = "", "org.yaml", "sg", "gl"
	got, cleanup, err := Pull(t.Context(), req, 7)
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	want := engine.Request{
		Repo: req.Dir, Base: f.tip, Head: head, FromMergeBase: true,
		OrgPolicyPath: "org.yaml", AstGrep: "sg", Gitleaks: "gl", ToolVersion: "v1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Pull = %+v, want %+v", got, want)
	}
	if _, err := os.Stat(req.Dir); err != nil {
		t.Errorf("cleanup removed the caller's repository: %v", err)
	}
}

// A stacked pull request is measured from the one below it, as Run does.
func TestPullInAStack(t *testing.T) {
	req, f := change(t)
	stacked := func(number, position, base, head string) string {
		return `{"number":` + number + `,"state":"open","base":{"ref":"` + base + `"},"head":{"sha":"` + head + `"},"stack":{"number":3,"position":` + position + `,"base":{"ref":"trunk"}}}`
	}
	f.single = stacked("7", "2", "below", req.HeadSHA)
	f.pulls = "[" + stacked("6", "1", "trunk", "belowsha") + "," + f.single + "]"
	got, _, err := Pull(t.Context(), req, 7)
	if err != nil || got.Parent != "belowsha" {
		t.Errorf("Pull = %+v, %v, want the head below it as the parent", got, err)
	}
}

func TestPullFetchesTheCommits(t *testing.T) {
	req, f := change(t)
	f.single = pull(7, "trunk", req.HeadSHA)
	req.Fetch = true
	var dir string
	req.download = func(_ context.Context, d, _, _ string, _ ...string) error {
		dir = d
		return nil
	}
	got, cleanup, err := Pull(t.Context(), req, 7)
	if err != nil || dir == "" || got.Repo != dir {
		t.Fatalf("Pull = %+v, %v, want the downloaded repository %q", got, err, dir)
	}
	cleanup()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%q still exists after cleanup", dir)
	}

	req.download = func(_ context.Context, d, _, _ string, _ ...string) error {
		dir = d
		return errors.New("no route")
	}
	if _, _, err := Pull(t.Context(), req, 7); err == nil || !strings.Contains(err.Error(), "fetch the commits: no route") {
		t.Errorf("error = %v, want the failed download", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%q still exists after a failed download", dir)
	}
}

func TestPullErrors(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		change     func(*Request, *fakeForge)
	}{
		{"bad repository", "nowhere", func(r *Request, _ *fakeForge) { r.Repository = "nowhere" }},
		{"no such pull request", "pull request o/r#7: ", func(_ *Request, f *fakeForge) { f.broken = "/repos/o/r/pulls/7" }},
		{"no default branch", "o/r", func(_ *Request, f *fakeForge) { f.broken = "/repos/o/r" }},
		{"no list", "open pull requests in o/r", func(_ *Request, f *fakeForge) { f.broken = "/repos/o/r/pulls" }},
		{"not open into the default branch", "pull request o/r#7 is not open into trunk", func(_ *Request, f *fakeForge) { f.pulls = "[]" }},
		{"another one has the same head", "pull request o/r#7 is not open into trunk", func(r *Request, f *fakeForge) { f.pulls = "[" + pull(9, "trunk", r.HeadSHA) + "]" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, f := change(t)
			f.single = pull(7, "trunk", req.HeadSHA)
			tt.change(&req, f)
			if _, _, err := Pull(t.Context(), req, 7); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestRepositoryAt(t *testing.T) {
	for _, url := range []string{
		"https://github.com/o/r.git", "https://github.com/o/r", "https://github.com/o/r/",
		"https://user:s3cret@github.com/o/r.git", "git@github.com:o/r.git", "ssh://git@github.com/o/r.git",
	} {
		if got, err := RepositoryAt(url); err != nil || got != "o/r" {
			t.Errorf("RepositoryAt(%q) = %q, %v, want o/r", url, got, err)
		}
	}
	for _, url := range []string{
		"", "https://gitlab.com/o/r.git", "https://user:s3cret@example.com/o/r.git", "https://github.com.example.com/o/r",
		"https://example.com/github.com/o/r", "https://github.com/o", "https://github.com/a/b/c", "/srv/github.com/o/r", "https://github.com/o/..",
	} {
		if got, err := RepositoryAt(url); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("RepositoryAt(%q) = %q, %v, want an error without the password", url, got, err)
		}
	}
}
