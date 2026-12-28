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
		} else if got := r.Header.Get("Authorization"); r.Method == http.MethodGet && got != "Bearer s3cret" && !strings.HasSuffix(r.URL.Path, "/comments") {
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
	if code != exitOK || stderr != "o/r#7 at "+head+"\n" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	checkJSON(t, stdout)
	for _, want := range []string{`"merge_base_sha": "` + base, `"head_sha": "` + head, `"version": "` + version} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output = %s, want %s", stdout, want)
		}
	}

	var failure strings.Builder
	if code := run(args, failingWriter{}, &failure); code != exitError || !strings.HasSuffix(failure.String(), "gate: disk full\n") {
		t.Errorf("failing stdout: exit %d, stderr %q", code, failure.String())
	}

	byNumber := slices.Replace(slices.Clone(args), 3, 5, "--pr", "7")
	if got, stderr, code := runCLI(byNumber...); code != exitError || got != "" || !strings.HasPrefix(stderr, "gate: pull request o/r#7") {
		t.Errorf("unknown --pr: exit %d, stdout %q, stderr %q", code, got, stderr)
	}
	replies["/repos/o/r/pulls/7"] = fmt.Sprintf(`{"number":7,"head":{"sha":%q}}`, head)
	if got, stderr, code := runCLI(byNumber...); code != exitOK || got != stdout {
		t.Errorf("--pr: exit %d, stderr %q, output %s, want the same as --head-sha", code, stderr, got)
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
		"/repos/o/r/check-runs":    `{"id":1,"app":{"slug":"gate"}}`,
	})
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "https://runner.example/token")
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "runner")
	args := []string{
		"gate", "--repository", "o/r", "--head-sha", head, "--repo", r.Dir, "--mode", "advisory", "--check-name", "risk",
		"--broker-url", "https://sts.example/x", "--broker-audience", "aud", "--broker-identity", "who",
	}
	stdout, stderr, code := runCLI(args...)
	if code != exitOK || !strings.HasPrefix(stdout, "risk: low") || stderr != "o/r#7 at "+head+"\nposted check \"risk\": neutral\nwarning: add label priskinator/low to o/r#7: POST https://api.github.com/repos/o/r/issues/7/labels: 404 Not Found []\nwarning: comments on o/r#7: GET https://api.github.com/repos/o/r/issues/7/comments?per_page=100: 404 Not Found []\n" {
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

// TestGateTakesTheEvidenceFlags points the store at a compatible server that
// answers nothing it asks, which fails the check.
func TestGateTakesTheEvidenceFlags(t *testing.T) {
	r := testgit.New(t)
	base := r.Commit("base")
	r.Write("README.md", "# readme\n")
	head := r.Commit("docs")
	g := github(t, map[string]string{
		"/repos/o/r":               `{"default_branch":"main"}`,
		"/repos/o/r/branches/main": fmt.Sprintf(`{"commit":{"sha":%q}}`, base),
		"/repos/o/r/pulls":         fmt.Sprintf(`[{"number":7,"state":"open","base":{"ref":"main"},"head":{"sha":%q}}]`, head),
		"/token":                   `{"value":"proof"}`,
		"/sts/exchange":            `{"token":"minted"}`,
		"/repos/o/r/check-runs":    `{"id":1,"app":{"slug":"gate"}}`,
	})
	for k, v := range map[string]string{
		"ACTIONS_ID_TOKEN_REQUEST_URL": "https://runner.example/token", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "runner",
		"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "o/r", "GITHUB_RUN_ID": "42",
	} {
		t.Setenv(k, v)
	}
	args := []string{
		"gate", "--repository", "o/r", "--head-sha", head, "--repo", r.Dir, "--mode", "shadow",
		"--evidence-bucket", "b", "--evidence-region", "eu-west-1", "--evidence-role", "arn:aws:iam::1:role/evidence",
		"--evidence-endpoint", "https://store.example", "--evidence-sts-endpoint", "https://tokens.example", "--evidence-audience", "aud",
	}
	_, stderr, code := runCLI(args...)
	if code != exitError || !strings.Contains(stderr, `posted check "priskinator": neutral`) ||
		!strings.Contains(stderr, "warning: evidence: pull request 7: ") || !strings.Contains(stderr, "assume arn:aws:iam::1:role/evidence") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if !slices.Contains(g.outside, "https://runner.example/token?audience=aud") || !slices.Contains(g.outside, "https://tokens.example/") {
		t.Errorf("requests = %q", g.outside)
	}

	_, stderr, code = runCLI(append(args, "--evidence-retention-days", "-1")...)
	if code != exitError || !strings.Contains(stderr, "retention of -1 days") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	_, stderr, code = runCLI(append(args, "--evidence-endpoint", "http://store.example")...)
	if code != exitError || !strings.Contains(stderr, "want https") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestGateFromAnEvent(t *testing.T) {
	r := testgit.New(t)
	base := r.Commit("base")
	r.Write("README.md", "# readme\n")
	head := r.Commit("docs")
	missing := strings.Repeat("a", 40)
	pull := `{"number":%d,"state":"open","base":{"ref":"main"},"head":{"sha":%q}}`
	github(t, map[string]string{
		"/repos/o/r":               `{"default_branch":"main"}`,
		"/repos/o/r/branches/main": fmt.Sprintf(`{"commit":{"sha":%q}}`, base),
		"/repos/o/r/pulls":         "[" + fmt.Sprintf(pull, 6, missing) + "," + fmt.Sprintf(pull, 7, head) + "]",
	})
	t.Setenv("GITHUB_REPOSITORY", "o/r")
	run := func(name, payload string) (stdout, stderr string, code int) {
		t.Setenv("GITHUB_EVENT_NAME", name)
		t.Setenv("GITHUB_EVENT_PATH", writeFile(t, payload))
		return runCLI("gate", "--github-event", "--repo", r.Dir, "--mode", "print")
	}

	stdout, stderr, code := run("workflow_run", fmt.Sprintf(`{"workflow_run":{"head_sha":%q}}`, head))
	if code != exitOK || stderr != "o/r#7 at "+head+"\n" || !strings.HasPrefix(stdout, "risk: low") {
		t.Errorf("workflow_run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// The first pull request's commit is missing; the second is still gated.
	stdout, _, code = run("push", `{"ref":"refs/heads/main"}`)
	if code != exitError || !strings.HasPrefix(stdout, "risk: high") || !strings.Contains(stdout, "\nrisk: low") {
		t.Errorf("push: exit %d, stdout %q, want a failure and then a verdict", code, stdout)
	}
	stdout, stderr, code = run("push", `{"ref":"refs/heads/other"}`)
	if code != exitOK || stdout != "" || stderr != "nothing to gate: refs/heads/other is not the default branch\n" {
		t.Errorf("other branch: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	_, stderr, code = run("schedule", `{}`)
	if code != exitError || !strings.Contains(stderr, `gate: the gate does not run on "schedule" events`) {
		t.Errorf("schedule: exit %d, stderr %q", code, stderr)
	}
	t.Setenv("GITHUB_EVENT_PATH", "/nonexistent")
	_, stderr, code = runCLI("gate", "--github-event")
	if code != exitError || !strings.HasPrefix(stderr, "gate: read the event: ") {
		t.Errorf("no event file: exit %d, stderr %q", code, stderr)
	}
}

func TestGateUsage(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--repository", "o/r"},
		{"--head-sha", "abc"},
		{"--github-event", "--repository", "o/r", "--head-sha", "abc"},
		{"--github-event", "--repository", "o/r"},
		{"--github-event", "--head-sha", "abc"},
		{"--github-event", "--pr", "7"},
		{"--pr", "7"},
		{"--repository", "o/r", "--pr", "0"},
		{"--repository", "o/r", "--pr", "-1"},
		{"--repository", "o/r", "--pr", "-1", "--head-sha", "abc"},
		{"--repository", "o/r", "--pr", "7", "--head-sha", "abc"},
		{"--repository", "o/r", "--head-sha", "abc", "--format", "yaml"},
		{"--repository", "o/r", "--head-sha", "abc", "extra"},
		{"--repository", "o/r", "--head-sha", "abc", "--mode", "loud"},
		{"--repository", "o/r", "--head-sha", "abc", "--mode", ""},
		{"--repository", "o/r", "--head-sha", "abc", "--mode", "shadow", "--check-name", ""},
		{"--repository", "o/r", "--head-sha", "abc", "--mode", "shadow", "--evidence-region", "eu-west-1"},
		{"--repository", "o/r", "--head-sha", "abc", "--evidence-bucket", "b", "--evidence-region", "eu-west-1", "--evidence-role", "arn"},
		{"--bogus"},
	} {
		stdout, stderr, code := runCLI(append([]string{"gate"}, args...)...)
		if code != exitUsage || stdout != "" || !strings.Contains(stderr, "usage: priskinator gate") {
			t.Errorf("gate %v = %d, stdout %q, stderr %q; want usage", args, code, stdout, stderr)
		}
	}
}

func TestGateTakesTheScannerFlags(t *testing.T) {
	_, stderr, _ := runCLI("gate", "--bogus")
	if !strings.Contains(stderr, "-ast-grep string") || !strings.Contains(stderr, "-gitleaks string") {
		t.Errorf("usage = %q, want the --ast-grep and --gitleaks flags listed", stderr)
	}
}
