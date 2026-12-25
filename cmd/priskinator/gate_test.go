package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
)

type transport func(*http.Request) (int, string)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{
		StatusCode: status, Request: r, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)),
	}, nil
}

// github replaces the default transport, so the command under test reads these
// replies instead of the network.
func github(t *testing.T, replies map[string]string) {
	t.Helper()
	real := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = real })
	http.DefaultTransport = transport(func(r *http.Request) (int, string) {
		if got := r.Header.Get("Authorization"); got != "Bearer s3cret" {
			t.Errorf("%s: Authorization = %q, want the token from GH_TOKEN", r.URL.Path, got)
		}
		if body, ok := replies[r.URL.Path]; ok {
			return http.StatusOK, body
		}
		return http.StatusNotFound, `{"message":"Not Found"}`
	})
	t.Setenv("GH_TOKEN", "s3cret")
}

func TestGate(t *testing.T) {
	r := testgit.New(t)
	r.Write("README.md", "# readme\n")
	base := r.Commit("base")
	r.Write("README.md", "# readme\n\nMore words.\n")
	head := r.Commit("docs")
	replies := map[string]string{
		"/repos/o/r":               `{"default_branch":"main"}`,
		"/repos/o/r/branches/main": fmt.Sprintf(`{"commit":{"sha":%q}}`, base),
		"/repos/o/r/pulls":         fmt.Sprintf(`[{"number":7,"state":"open","base":{"ref":"main"},"head":{"sha":%q}}]`, head),
	}
	github(t, replies)
	args := []string{"gate", "--repository", "o/r", "--head-sha", head, "--repo", r.Dir, "--format", "json"}

	stdout, stderr, code := runCLI(args...)
	if code != exitOK || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	checkJSON(t, stdout)
	for _, want := range []string{`"merge_base_sha": "` + base, `"head_sha": "` + head, `"version": "` + version} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output = %s, want %s", stdout, want)
		}
	}

	stdout, _, code = runCLI(append(args, "--org-policy", writeFile(t, "version: 99\n"))...)
	if code != exitError || !strings.Contains(stdout, "unsupported policy version 99") {
		t.Errorf("invalid org policy: exit %d, output %s, want 1 and the failed verdict", code, stdout)
	}

	replies["/repos/o/r/pulls"] = `[]`
	stdout, stderr, code = runCLI(args...)
	if code != exitOK || stdout != "" || !strings.Contains(stderr, head+" is not the head of an open pull request") {
		t.Errorf("no pull request: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	delete(replies, "/repos/o/r/pulls")
	stdout, stderr, code = runCLI(args...)
	if code != exitError || stdout != "" || !strings.HasPrefix(stderr, "gate: open pull requests in o/r") {
		t.Errorf("GitHub error: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestGateUsage(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--repository", "o/r"},
		{"--head-sha", "abc"},
		{"--repository", "o/r", "--head-sha", "abc", "--format", "yaml"},
		{"--repository", "o/r", "--head-sha", "abc", "extra"},
		{"--bogus"},
	} {
		stdout, stderr, code := runCLI(append([]string{"gate"}, args...)...)
		if code != exitUsage || stdout != "" || !strings.Contains(stderr, "usage: priskinator gate") {
			t.Errorf("gate %v = %d, stdout %q, stderr %q; want usage", args, code, stdout, stderr)
		}
	}
}

func TestGateTakesTheAstGrepFlag(t *testing.T) {
	_, stderr, _ := runCLI("gate", "--bogus")
	if !strings.Contains(stderr, "-ast-grep string") {
		t.Errorf("usage = %q, want the --ast-grep flag listed", stderr)
	}
}
