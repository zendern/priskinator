package main

import (
	"fmt"
	"io"
	"net/http"
	"slices"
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

// fakeGitHub is what github records and can change between requests.
type fakeGitHub struct {
	// outside are the requests to other hosts, in order.
	outside []string
	// then replaces a path's reply after its first use.
	then map[string]string
}

// github replaces the default transport, so the command under test reads these
// replies, by path, instead of the network.
func github(t *testing.T, replies map[string]string) *fakeGitHub {
	t.Helper()
	g := &fakeGitHub{}
	real := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = real })
	http.DefaultTransport = transport(func(r *http.Request) (int, string) {
		if r.URL.Host != "api.github.com" {
			g.outside = append(g.outside, r.URL.String())
		} else if got := r.Header.Get("Authorization"); r.Method == http.MethodGet && got != "Bearer s3cret" {
			t.Errorf("%s: Authorization = %q, want the token from GH_TOKEN", r.URL.Path, got)
		}
		body, ok := replies[r.URL.Path]
		if next, change := g.then[r.URL.Path]; change {
			replies[r.URL.Path] = next
		}
		if !ok {
			return http.StatusNotFound, `{"message":"Not Found"}`
		}
		return http.StatusOK, body
	})
	t.Setenv("GH_TOKEN", "s3cret")
	return g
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

	// A proxy that isn't there stops the download, so --repo was not read.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	stdout, _, code = runCLI(append(args, "--fetch")...)
	if code != exitError || !strings.Contains(stdout, "fetch the commits: git fetch") {
		t.Errorf("--fetch: exit %d, output %s, want 1 and the failed verdict", code, stdout)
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

func TestGatePublishes(t *testing.T) {
	r := testgit.New(t)
	base := r.Commit("base")
	r.Write("README.md", "# readme\n")
	head := r.Commit("docs")
	g := github(t, map[string]string{
		"/repos/o/r":               `{"default_branch":"main"}`,
		"/repos/o/r/branches/main": fmt.Sprintf(`{"commit":{"sha":%q}}`, base),
		"/repos/o/r/pulls":         fmt.Sprintf(`[{"number":7,"state":"open","base":{"ref":"main"},"head":{"sha":%q}}]`, head),
		"/token":                   `{"value":"proof"}`,
		"/x/sts/exchange":          `{"token":"minted"}`,
		"/repos/o/r/check-runs":    `{"id":1}`,
	})
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "https://runner.example/token")
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "runner")
	args := []string{
		"gate", "--repository", "o/r", "--head-sha", head, "--repo", r.Dir, "--mode", "advisory", "--check-name", "risk",
		"--broker-url", "https://sts.example/x", "--broker-audience", "aud", "--broker-identity", "who",
	}
	stdout, stderr, code := runCLI(args...)
	if code != exitOK || !strings.HasPrefix(stdout, "risk: low") || stderr != "posted check \"risk\": neutral\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	want := []string{"https://runner.example/token?audience=aud", "https://sts.example/x/sts/exchange?identity=who&scope=o%2Fr"}
	if !slices.Equal(g.outside, want) {
		t.Errorf("token requests = %q, want %q", g.outside, want)
	}

	_, stderr, code = runCLI(append(args, "--token-provider", "vault")...)
	if code != exitError || !strings.Contains(stderr, `unknown token provider "vault"`) {
		t.Errorf("unknown provider: exit %d, stderr %q", code, stderr)
	}

	// The pull request closes while the gate runs.
	g.then = map[string]string{"/repos/o/r/pulls": `[]`}
	_, stderr, code = runCLI(args...)
	if code != exitOK || !strings.Contains(stderr, "no longer the head of an open pull request; posted nothing") {
		t.Errorf("superseded: exit %d, stderr %q", code, stderr)
	}
}

func TestGateUsage(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--repository", "o/r"},
		{"--head-sha", "abc"},
		{"--repository", "o/r", "--head-sha", "abc", "--format", "yaml"},
		{"--repository", "o/r", "--head-sha", "abc", "extra"},
		{"--repository", "o/r", "--head-sha", "abc", "--mode", "loud"},
		{"--repository", "o/r", "--head-sha", "abc", "--mode", "shadow", "--check-name", ""},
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
