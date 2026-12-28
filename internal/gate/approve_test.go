package gate

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/approval"
	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

// anaApproved is a review by ana that approves commit.
func anaApproved(commit string) string {
	return fmt.Sprintf(`{"user":{"login":"ana","type":"User"},"state":"APPROVED","commit_id":%q}`, commit)
}

const canWrite = `{"permission":"write"}`

// approving is publishing with a policy that lists no rules needing the
// programs CI installs, so the change rates low, and one approval on it.
func approving(t *testing.T, mode Mode) (Request, *fakeForge) {
	t.Helper()
	req, f, r := repoChange(t)
	publish(&req, mode)
	var off strings.Builder
	for _, id := range []string{"G7.secrets", "G7.security-content", "G8.new-dependency", "G8.install-hooks", "G8.base-image", "G9.suppressions", "G9.test-skips", "G9.ci-escape-hatches"} {
		fmt.Fprintf(&off, "  %s: {enabled: false}\n", id)
	}
	r.Write(".priskinator/policy.yaml", "version: 1\ntriggers:\n"+off.String())
	f.tip = r.Commit("policy")
	f.more = map[string]string{
		"/repos/o/r/pulls/7/reviews":              "[" + anaApproved(req.HeadSHA) + "]",
		"/repos/o/r/collaborators/ana/permission": canWrite,
	}
	return req, f
}

func TestRunPassesOnceApproved(t *testing.T) {
	for mode, want := range map[Mode]string{Shadow: "neutral", Advisory: "success", Enforcing: "success"} {
		req, f := approving(t, mode)
		res, err := Run(t.Context(), io.Discard, req)
		if err != nil || res.Posted != want || f.check.Output.Title != "low risk, approved ("+string(mode)+")" {
			t.Errorf("%s: Run = %+v, %v, title %q, want %s", mode, res, err, f.check.Output.Title, want)
		}
		const line = "**Approvals:** all done, by ` ana `"
		if !strings.Contains(f.check.Output.Summary, line) || strings.Contains(f.comment, line) != (mode != Shadow) {
			t.Errorf("%s: check %s\ncomment %s\nwant the approval in both, and no comment in shadow", mode, f.check.Output.Summary, f.comment)
		}
	}
}

func TestRunWaitsForAnApprovalThatCounts(t *testing.T) {
	for name, change := range map[string]func(req Request, f *fakeForge){
		"stale": func(_ Request, f *fakeForge) {
			f.more["/repos/o/r/pulls/7/reviews"] = "[" + anaApproved(strings.Repeat("e", 40)) + "]"
		},
		"by a bot": func(_ Request, f *fakeForge) {
			f.more["/repos/o/r/pulls/7/reviews"] = strings.Replace(f.more["/repos/o/r/pulls/7/reviews"], "User", "Bot", 1)
		},
		"by the author": func(_ Request, f *fakeForge) {
			f.pulls = strings.Replace(f.pulls, "{", `{"user":{"login":"ana"},`, 1)
		},
		"on one of two pull requests": func(req Request, f *fakeForge) {
			f.pulls = "[" + pull(7, "trunk", req.HeadSHA) + "," + pull(9, "trunk", req.HeadSHA) + "]"
			f.more["/repos/o/r/pulls/9/reviews"] = `[]`
		},
		"but the reviews can't be read": func(_ Request, f *fakeForge) { f.broken = "/repos/o/r/pulls/7/reviews" },
	} {
		t.Run(name, func(t *testing.T) {
			req, f := approving(t, Enforcing)
			change(req, f)
			res, err := Run(t.Context(), io.Discard, req)
			if err != nil || res.Posted != "pending" || !strings.Contains(f.check.Output.Summary, "Still needed:\n\n- 1 more approval") {
				t.Errorf("Run = %+v, %v, summary %s, want it to wait", res, err, f.check.Output.Summary)
			}
			if failed := strings.Contains(f.check.Output.Summary, "a check that failed: reviews of o/r"); failed != (f.broken != "") {
				t.Errorf("summary %s, want the failed lookup named: %v", f.check.Output.Summary, f.broken != "")
			}
		})
	}
}

// asked answers reads by path and records them with their client's token.
type asked struct {
	replies map[string]string
	seen    []string
}

func (a *asked) RoundTrip(r *http.Request) (*http.Response, error) {
	a.seen = append(a.seen, r.Header.Get("Authorization")+" "+r.URL.Path)
	if body, ok := a.replies[r.URL.Path]; ok {
		return answer(r, http.StatusOK, body), nil
	}
	return answer(r, http.StatusNotFound, `{}`), nil
}

func client(t *testing.T, token string, a *asked) *github.Client {
	t.Helper()
	c, err := github.New(github.Options{Token: token, Transport: a})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Only the broker's token can see teams, and no question is asked twice.
func TestApprovalsLookUpEachAccountOnce(t *testing.T) {
	a := &asked{replies: map[string]string{
		"/repos/o/r/pulls/7/reviews":              "[" + anaApproved("head") + "]",
		"/repos/o/r/pulls/9/reviews":              "[" + anaApproved("head") + "]",
		"/repos/o/r/collaborators/ana/permission": canWrite,
		"/orgs/o/teams/core/memberships/ana":      `{"state":"active"}`,
	}}
	pulls := []github.PullRequest{{Number: 7, HeadSHA: "head"}, {Number: 9, HeadSHA: "head", Author: github.Account{Login: "ana"}}, {Number: 11, HeadSHA: "head"}}
	v := verdict.Verdict{Risk: policy.RiskLow, HumanReview: verdict.HumanReviewRequired, RequiredReviewers: []string{"core", "o/core"}}
	got := approvals(t.Context(), client(t, "read", a), client(t, "post", a), github.Repo{Owner: "o", Name: "r"}, pulls, v)
	if len(got) != 3 || !got[7].Met || got[9].Met || got[11].Met {
		t.Errorf("approvals = %+v, want only 7 approved", got)
	}
	want := []string{
		"Bearer read /repos/o/r/pulls/7/reviews", "Bearer read /repos/o/r/collaborators/ana/permission",
		"Bearer post /orgs/o/teams/core/memberships/ana",
		"Bearer read /repos/o/r/pulls/9/reviews", "Bearer read /repos/o/r/pulls/11/reviews",
	}
	if !slices.Equal(a.seen, want) {
		t.Errorf("asked %q, want %q", a.seen, want)
	}
}

// No approval changes a failed evaluation, or a verdict that needs none.
func TestApprovalsAreNotCountedInVain(t *testing.T) {
	for _, v := range []verdict.Verdict{verdict.Failed(nil), {HumanReview: verdict.HumanReviewOptional}} {
		if got := approvals(t.Context(), nil, nil, github.Repo{}, []github.PullRequest{{Number: 7}}, v); got != nil {
			t.Errorf("approvals = %+v, want none counted", got)
		}
	}
}

func TestWaiting(t *testing.T) {
	pulls := []github.PullRequest{{Number: 1}, {Number: 2}}
	met, unmet := approval.Result{Met: true, Total: 1}, approval.Result{Total: 2}
	for name, tc := range map[string]struct {
		counted map[int]approval.Result
		met, ok bool
	}{
		"nothing counted": {nil, false, false},
		"one waits":       {map[int]approval.Result{1: met, 2: unmet}, false, true},
		"one is missing":  {map[int]approval.Result{1: met}, false, true},
		"all met":         {map[int]approval.Result{1: met, 2: met}, true, true},
	} {
		if got, ok := waiting(pulls, tc.counted); got.Met != tc.met || ok != tc.ok {
			t.Errorf("%s: waiting = %+v, %v", name, got, ok)
		}
	}
}
