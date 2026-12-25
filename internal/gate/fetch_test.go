package gate

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/verdict"
)

// With Fetch, Run reads the commits it downloaded and not Dir, and leaves
// nothing behind.
func TestRunFetchesTheCommits(t *testing.T) {
	req, f := change(t)
	source := req.Dir
	req.Dir, req.Fetch = "nowhere", true
	req.Getenv = func(k string) string { return map[string]string{"GH_TOKEN": "s3cret"}[k] }
	var dir string
	req.download = func(_ context.Context, d, url, token string, commits ...string) error {
		dir = d
		if url != "https://github.com/o/r.git" || token != "s3cret" || !slices.Equal(commits, []string{f.tip, req.HeadSHA}) {
			t.Errorf("download(%q, %q, %q), want o/r, the token, the tip and the head", url, token, commits)
		}
		return os.CopyFS(d, os.DirFS(source))
	}
	res, err := Run(t.Context(), io.Discard, req)
	if err != nil || res.Verdict.EvaluationFailed() || res.Verdict.Inputs.MergeBase == "" {
		t.Fatalf("Run = %+v, %v, want a verdict", res, err)
	}
	if _, err := os.Stat(dir); dir == "" || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%q still exists after the run", dir)
	}
}

// A stacked change also needs the head below it.
func TestEvaluateFetchesTheParent(t *testing.T) {
	req, _ := change(t)
	req.Fetch = true
	var got []string
	req.download = func(_ context.Context, _, _, _ string, commits ...string) error {
		got = commits
		return errors.New("stop")
	}
	evaluate(t.Context(), req, "tip", "below")
	if want := []string{"tip", req.HeadSHA, "below"}; !slices.Equal(got, want) {
		t.Errorf("downloaded %q, want %q", got, want)
	}
}

func TestRunFailsClosedWhenTheFetchFails(t *testing.T) {
	check := func(t *testing.T, req Request, tip, want string) {
		t.Helper()
		var out bytes.Buffer
		res, err := Run(t.Context(), &out, req)
		if err != nil || !res.Verdict.EvaluationFailed() || !strings.Contains(res.Verdict.Error, "fetch the commits: "+want) {
			t.Errorf("Run = %+v, %v, want a failed verdict with %q", res, err, want)
		}
		if in := (verdict.Inputs{ToolVersion: "v1", Base: tip, Head: req.HeadSHA}); res.Verdict.Inputs != in {
			t.Errorf("inputs = %+v, want %+v", res.Verdict.Inputs, in)
		}
	}
	req, f := change(t)
	req.Fetch = true
	req.download = func(context.Context, string, string, string, ...string) error { return errors.New("no route") }
	check(t, req, f.tip, "no route")

	// The real download, stopped by a proxy that isn't there.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	req.download = nil
	check(t, req, f.tip, "git fetch")

	t.Setenv("TMPDIR", "/nonexistent")
	check(t, req, f.tip, "stat /nonexistent")
}
