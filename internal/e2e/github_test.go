package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/broker"
)

// repo is the GitHub repository the tests open pull requests in.
type repo struct {
	name, token string
	base        string // the default branch
	tip         string // its commit when the test started
}

// connect returns the repository named in E2E_REPOSITORY, and skips the test
// when there is none. The token comes from GH_TOKEN, or else from the broker,
// for the trust policy named e2e in that repository.
func connect(t *testing.T) *repo {
	t.Helper()
	r := &repo{name: os.Getenv("E2E_REPOSITORY"), token: os.Getenv("GH_TOKEN")}
	if r.name == "" {
		t.Skip("E2E_REPOSITORY is not set")
	}
	if r.token == "" {
		p, err := broker.New(broker.Config{Identity: "e2e", Getenv: os.Getenv})
		if err != nil {
			t.Fatal(err)
		}
		token, err := p.Token(t.Context(), r.name)
		if err != nil {
			t.Fatal(err)
		}
		r.token = token.Reveal()
	}
	var info struct {
		DefaultBranch string `json:"default_branch"`
	}
	r.call(t, http.MethodGet, "", nil, &info)
	var branch struct{ Commit struct{ SHA string } }
	r.call(t, http.MethodGet, "/branches/"+info.DefaultBranch, nil, &branch)
	r.base, r.tip = info.DefaultBranch, branch.Commit.SHA
	return r
}

// request sends one GitHub request and returns the status and body.
func (r *repo) request(method, path, accept string, in any) (int, []byte, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return 0, nil, err
	}
	// Not the test's context: cleanup runs after that one is cancelled.
	req, err := http.NewRequest(method, "https://api.github.com/repos/"+r.name+path, bytes.NewReader(body)) //nolint:noctx // see above
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Accept", accept)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 30 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	out, err := io.ReadAll(res.Body)
	return res.StatusCode, out, err
}

// call sends a request that must succeed and decodes the answer into out.
func (r *repo) call(t *testing.T, method, path string, in, out any) {
	t.Helper()
	status, body, err := r.request(method, path, "application/vnd.github+json", in)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	if status >= 300 {
		t.Fatalf("%s %s: %d %s", method, path, status, body)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

// file returns a file's content on the default branch.
func (r *repo) file(t *testing.T, path string) string {
	t.Helper()
	status, body, err := r.request(http.MethodGet, "/contents/"+path, "application/vnd.github.raw+json", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("read %s: %d %v", path, status, err)
	}
	return string(body)
}

// branch creates a branch with files changed on top of the default branch, and
// deletes it when the test ends. It returns the head commit.
func (r *repo) branch(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	type entry struct {
		Path    string `json:"path"`
		Mode    string `json:"mode"`
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	var entries []entry
	for path, content := range files {
		entries = append(entries, entry{path, "100755", "blob", content})
	}
	var tree, commit struct{ SHA string }
	r.call(t, http.MethodPost, "/git/trees", map[string]any{"base_tree": r.tip, "tree": entries}, &tree)
	r.call(t, http.MethodPost, "/git/commits", map[string]any{"message": "test: " + t.Name(), "tree": tree.SHA, "parents": []string{r.tip}}, &commit)
	r.call(t, http.MethodPost, "/git/refs", map[string]any{"ref": "refs/heads/" + name, "sha": commit.SHA}, nil)
	t.Cleanup(func() {
		if status, body, err := r.request(http.MethodDelete, "/git/refs/heads/"+name, "", nil); err != nil || status >= 300 {
			t.Errorf("delete branch %s: %d %s %v", name, status, body, err)
		}
	})
	return commit.SHA
}

// pull is an open pull request.
type pull struct {
	repo   *repo
	number int
	head   string
	since  time.Time
}

// open opens a pull request that changes files, and closes it when the test
// ends.
func (r *repo) open(t *testing.T, files map[string]string) *pull {
	t.Helper()
	name := branchName(t)
	p := &pull{repo: r, since: time.Now().Add(-time.Minute)}
	p.head = r.branch(t, name, files)
	var opened struct{ Number int }
	r.call(t, http.MethodPost, "/pulls", map[string]any{
		"title": "test: " + t.Name(), "head": name, "base": r.base,
		"body": "Opened by priskinator's end-to-end tests, which close it again. Don't merge it.",
	}, &opened)
	p.number = opened.Number
	t.Logf("https://github.com/%s/pull/%d", r.name, p.number)
	t.Cleanup(func() {
		if status, body, err := r.request(http.MethodPatch, p.path(""), "", map[string]any{"state": "closed"}); err != nil || status >= 300 {
			t.Errorf("close #%d: %d %s %v", p.number, status, body, err)
		}
	})
	return p
}

// branchName is a branch no other run uses.
func branchName(t *testing.T) string {
	return fmt.Sprintf("e2e/%s-%d", strings.ToLower(t.Name()), time.Now().UnixNano())
}

func (p *pull) path(rest string) string { return fmt.Sprintf("/pulls/%d%s", p.number, rest) }

// check is a check run on a commit.
type check struct {
	Name, Status, Conclusion string
	App                      struct{ Slug string }
	Output                   struct{ Title, Summary string }
}

// checks returns the check runs on the pull request's head that keep wants,
// including the ones a newer run replaced.
func (p *pull) checks(t *testing.T, keep func(check) bool) []check {
	t.Helper()
	var list struct {
		CheckRuns []check `json:"check_runs"`
	}
	p.repo.call(t, http.MethodGet, "/commits/"+p.head+"/check-runs?filter=all&per_page=100", nil, &list)
	var out []check
	for _, c := range list.CheckRuns {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

// verdicts are the checks the gate posted.
func (p *pull) verdicts(t *testing.T) []check {
	t.Helper()
	return p.checks(t, func(c check) bool { return c.Name == "priskinator" && c.App.Slug == "octo-sts" })
}

// waitFor polls until done, and fails the test after limit.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	const limit, pause = 6 * time.Minute, 10 * time.Second
	for start := time.Now(); time.Since(start) < limit; time.Sleep(pause) {
		if done() {
			return
		}
	}
	t.Fatalf("gave up after %s waiting for %s", limit, what)
}

// waitForVerdicts waits until the gate has posted n checks in all, and returns
// them.
func (p *pull) waitForVerdicts(t *testing.T, n int) []check {
	t.Helper()
	var got []check
	waitFor(t, fmt.Sprintf("%d priskinator checks on #%d", n, p.number), func() bool {
		got = p.verdicts(t)
		return len(got) >= n
	})
	return got
}

// waitForLabel waits until want is the only risk label on the pull request. The
// gate sets it a moment after it posts the check.
func (p *pull) waitForLabel(t *testing.T, want string) {
	t.Helper()
	waitFor(t, fmt.Sprintf("the label %s alone on #%d", want, p.number), func() bool {
		var labels []struct{ Name string }
		p.repo.call(t, http.MethodGet, fmt.Sprintf("/issues/%d/labels", p.number), nil, &labels)
		var risks []string
		for _, l := range labels {
			if strings.HasPrefix(l.Name, "priskinator/") {
				risks = append(risks, l.Name)
			}
		}
		return slices.Equal(risks, []string{want})
	})
}

// waitForTeam waits until the team's review is requested. The team needs access
// to the test repository, or GitHub refuses the gate's request.
func (p *pull) waitForTeam(t *testing.T, slug string) {
	t.Helper()
	waitFor(t, fmt.Sprintf("a review request to %s on #%d", slug, p.number), func() bool {
		var asked struct{ Teams []struct{ Slug string } }
		p.repo.call(t, http.MethodGet, p.path("/requested_reviewers"), nil, &asked)
		return slices.ContainsFunc(asked.Teams, func(team struct{ Slug string }) bool { return team.Slug == slug })
	})
}

// waitForGate waits until no gate run is queued or running, so a check that
// would have been posted is there. It pauses first, because a gate run starts
// a moment after its signal ends.
func (r *repo) waitForGate(t *testing.T) {
	t.Helper()
	time.Sleep(20 * time.Second)
	waitFor(t, "the gate runs to end", func() bool {
		return !slices.ContainsFunc(r.gateRuns(t), func(run gateRun) bool { return run.Status != "completed" })
	})
}

// gateRun is a run of the gate's caller workflow.
type gateRun struct {
	ID        int64
	Status    string
	CreatedAt time.Time `json:"created_at"`
}

// gateRuns returns the latest gate runs, for any pull request: GitHub doesn't
// say which one a run is for.
func (r *repo) gateRuns(t *testing.T) []gateRun {
	t.Helper()
	var list struct {
		Runs []gateRun `json:"workflow_runs"`
	}
	r.call(t, http.MethodGet, "/actions/workflows/priskinator-gate.yml/runs?per_page=30", nil, &list)
	return list.Runs
}

// scanGateLogs fails the test when the log of a gate run started after since
// has text in it. It returns how many logs it read.
func (r *repo) scanGateLogs(t *testing.T, since time.Time, text string) (logs int) {
	t.Helper()
	for _, run := range r.gateRuns(t) {
		if run.CreatedAt.Before(since) {
			continue
		}
		var list struct{ Jobs []struct{ ID int64 } }
		r.call(t, http.MethodGet, fmt.Sprintf("/actions/runs/%d/jobs", run.ID), nil, &list)
		for _, job := range list.Jobs {
			status, body, err := r.request(http.MethodGet, fmt.Sprintf("/actions/jobs/%d/logs", job.ID), "", nil)
			if status == http.StatusNotFound {
				continue // cancelled or skipped before it started
			}
			if err != nil || status != http.StatusOK {
				t.Fatalf("read the log of job %d: %d %v", job.ID, status, err)
			}
			logs++
			if strings.Contains(string(body), text) {
				t.Errorf("the log of gate run %d has %q in it", run.ID, text)
			}
		}
	}
	return logs
}
