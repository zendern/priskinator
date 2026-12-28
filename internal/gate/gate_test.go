package gate

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/report"
	"github.com/zendern/priskinator/internal/testgit"
)

// fakeForge answers the gate's GitHub reads in memory.
type fakeForge struct {
	tip    string
	pulls  string
	broken string // a path that answers 500
	// single is the reply for pull request 7 on its own.
	single string
	auth   []string
	// more are replies by path that only some tests need.
	more map[string]string
	// later replaces pulls after the list has been read once.
	later string
	// tips replace tip, one after each read of the default branch.
	tips []string
	// calls are the writes and token requests, in order, and check the body of
	// the check run posted.
	calls []string
	// comment is the body of the comment request.
	comment string
	check   struct {
		Name, Status, Conclusion string
		HeadSHA                  string `json:"head_sha"`
		Output                   struct{ Title, Summary string }
	}
}

func (f *fakeForge) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "api.github.com" || r.Method != http.MethodGet {
		return f.publish(r), nil
	}
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	replies := map[string]string{
		"/repos/o/r":                `{"default_branch":"trunk"}`,
		"/repos/o/r/branches/trunk": fmt.Sprintf(`{"name":"trunk","commit":{"sha":%q}}`, f.tip),
		"/repos/o/r/pulls":          f.pulls,
		"/repos/o/r/pulls/7":        f.single,

		"/repos/o/r/issues/7/comments": `[]`,
		"/repos/o/r/pulls/7/reviews":   `[]`,
	}
	maps.Copy(replies, f.more)
	status, body := http.StatusOK, replies[r.URL.Path]
	if body == "" || r.URL.Path == f.broken {
		status, body = http.StatusInternalServerError, `{"message":"broken"}`
	}
	if r.URL.Path == "/repos/o/r/pulls" && f.later != "" {
		f.pulls = f.later
	}
	if r.URL.Path == "/repos/o/r/branches/trunk" && len(f.tips) > 0 {
		f.tip, f.tips = f.tips[0], f.tips[1:]
	}
	return answer(r, status, body), nil
}

func answer(r *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Request: r, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)),
	}
}

func pull(number int, base, head string) string {
	return fmt.Sprintf(`{"number":%d,"state":"open","base":{"ref":%q,"sha":"%040d"},"head":{"sha":%q}}`, number, base, 0, head)
}

// change builds a repository where trunk moved after a one-line change
// branched off, and returns a request to gate the change.
func change(t *testing.T) (Request, *fakeForge) {
	t.Helper()
	req, f, _ := repoChange(t)
	return req, f
}

// repoChange is change for a test that adds commits: it returns the repository
// too.
func repoChange(t *testing.T) (Request, *fakeForge, *testgit.Repo) {
	t.Helper()
	r := testgit.New(t)
	r.Git("checkout", "-q", "-b", "change")
	r.Write("notes.txt", "one\n")
	head := r.Commit("change")
	r.Git("checkout", "-q", "main")
	r.Write("other.txt", "one\ntwo\n")
	tip := r.Commit("trunk moved")
	f := &fakeForge{tip: tip, pulls: "[" + pull(7, "trunk", head) + "]"}
	return Request{
		Repository: "o/r", HeadSHA: head, Dir: r.Dir, ToolVersion: "v1", Format: report.JSON,
		Getenv: func(string) string { return "" }, Transport: f,
	}, f, r
}

func TestRunEvaluatesTheChange(t *testing.T) {
	req, f := change(t)
	f.pulls = "[" + pull(7, "trunk", req.HeadSHA) + "," + pull(9, "trunk", req.HeadSHA) + "]"
	req.Getenv = func(k string) string { return map[string]string{"GH_TOKEN": "s3cret"}[k] }
	var out bytes.Buffer
	res, err := Run(t.Context(), &out, req)
	if err != nil || res.Verdict.EvaluationFailed() || !slices.Equal(res.Pulls, []int{7, 9}) {
		t.Fatalf("Run = %+v, %v, want a verdict for 7 and 9", res, err)
	}
	in := res.Verdict.Inputs
	if in.Base != f.tip || in.Head != req.HeadSHA || in.MergeBase == "" || in.MergeBase == f.tip || in.ToolVersion != "v1" {
		t.Errorf("inputs = %+v, want the branch tip %s, measured from the merge base", in, f.tip)
	}
	if !strings.Contains(out.String(), `"head_sha": "`+req.HeadSHA+`"`) {
		t.Errorf("output = %s, want the JSON verdict", out.String())
	}
	if len(f.auth) != 3 || slices.ContainsFunc(f.auth, func(h string) bool { return h != "Bearer s3cret" }) {
		t.Errorf("Authorization headers = %q, want the token on all 3 requests", f.auth)
	}
	if strings.Contains(out.String(), "s3cret") {
		t.Error("the token is in the output")
	}
}

func TestEvaluationTakesEveryInput(t *testing.T) {
	got := evaluation(Request{
		Repository: "o/r", HeadSHA: "head", Dir: "dir", OrgPolicyPath: "org.yaml", AstGrep: "sg", Gitleaks: "gl", ToolVersion: "v1",
	}, "tip", "parent")
	want := engine.Request{
		Repo: "dir", Base: "tip", Parent: "parent", Head: "head", FromMergeBase: true,
		OrgPolicyPath: "org.yaml", AstGrep: "sg", Gitleaks: "gl", ToolVersion: "v1",
	}
	if got != want {
		t.Errorf("evaluation = %+v, want %+v", got, want)
	}
}

// GitHub holds every pull request in a stack to the checks of the stack's base,
// so each one is gated, and rated on its own changes.
func TestRunGatesAStackedPull(t *testing.T) {
	req, f, r := repoChange(t)
	below := req.HeadSHA
	r.Git("checkout", "-q", "change")
	r.Write("above.txt", "one\n")
	req.HeadSHA = r.Commit("above")
	stacked := func(base string) string {
		return fmt.Sprintf(`{"number":8,"state":"open","base":{"ref":"change"},"head":{"sha":%q},"stack":{"number":3,"position":2,"base":{"ref":%q}}}`, req.HeadSHA, base)
	}
	bottom := strings.Replace(pull(7, "trunk", below), "{", `{"stack":{"number":3,"position":1,"base":{"ref":"trunk"}},`, 1)
	f.pulls = "[" + bottom + "," + stacked("trunk") + "]"
	res, err := Run(t.Context(), io.Discard, req)
	if err != nil || res.Verdict.EvaluationFailed() || !slices.Equal(res.Pulls, []int{8}) {
		t.Fatalf("Run = %+v, %v, want a verdict for 8", res, err)
	}
	if in := res.Verdict.Inputs; in.Base != f.tip || in.MergeBase != below {
		t.Errorf("inputs = %+v, want the change measured from the one below, by trunk's policy", in)
	}
	// The same commit opened against trunk as well shares the check.
	f.pulls = "[" + bottom + "," + stacked("trunk") + "," + pull(9, "trunk", req.HeadSHA) + "]"
	res, err = Run(t.Context(), io.Discard, req)
	if err != nil || !slices.Equal(res.Pulls, []int{8, 9}) || res.Verdict.Inputs.MergeBase != r.Git("rev-parse", below+"^") {
		t.Errorf("Run = %+v, %v, want 8 and 9 measured from trunk", res, err)
	}
	f.pulls = "[" + stacked("release") + "]"
	if res, err := Run(t.Context(), io.Discard, req); err != nil || len(res.Pulls) != 0 {
		t.Errorf("Run = %+v, %v, want nothing to gate for a stack on another branch", res, err)
	}
}

// Without a pull request into the default branch there is nothing to gate.
func TestRunFindsNothingToGate(t *testing.T) {
	req, f := change(t)
	for name, pulls := range map[string]string{
		"no pull requests": `[]`,
		"another branch":   "[" + pull(7, "release", req.HeadSHA) + "]",
		"another head":     "[" + pull(7, "trunk", f.tip) + "]",
	} {
		f.pulls = pulls
		var out bytes.Buffer
		res, err := Run(t.Context(), &out, req)
		if err != nil || len(res.Pulls) != 0 || res.Verdict.EvaluationFailed() || out.Len() != 0 {
			t.Errorf("%s: Run = %+v, %v, output %q, want nothing evaluated", name, res, err, out.String())
		}
	}
}

// A commit GitHub names but the clone lacks must not pass as evaluated.
func TestRunFailsClosedOnAMissingCommit(t *testing.T) {
	req, f := change(t)
	f.tip = strings.Repeat("a", 40)
	var out bytes.Buffer
	res, err := Run(t.Context(), &out, req)
	if err != nil || !res.Verdict.EvaluationFailed() || !slices.Equal(res.Pulls, []int{7}) || !strings.Contains(out.String(), `"evaluation": "error"`) {
		t.Errorf("Run = %+v, %v, output %s, want a failed verdict", res, err, out.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestRunErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*Request, *fakeForge)
		want string
	}{
		"bad repository": {func(r *Request, _ *fakeForge) { r.Repository = "nope" }, "want owner/name"},
		"no head":        {func(r *Request, _ *fakeForge) { r.HeadSHA = "" }, "not a full commit ID"},
		"branch as head": {func(r *Request, _ *fakeForge) { r.HeadSHA = "change" }, "not a full commit ID"},
		"short head":     {func(r *Request, _ *fakeForge) { r.HeadSHA = r.HeadSHA[:39] }, "not a full commit ID"},
		"long head":      {func(r *Request, _ *fakeForge) { r.HeadSHA += "0" }, "not a full commit ID"},
		"no repository":  {func(_ *Request, f *fakeForge) { f.broken = "/repos/o/r" }, "default branch of o/r"},
		"no list":        {func(_ *Request, f *fakeForge) { f.broken = "/repos/o/r/pulls" }, "open pull requests in o/r"},
	} {
		t.Run(name, func(t *testing.T) {
			req, f := change(t)
			tc.edit(&req, f)
			var out bytes.Buffer
			res, err := Run(t.Context(), &out, req)
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(res.Pulls) != 0 || out.Len() != 0 {
				t.Errorf("Run = %+v, %v, output %q, want an error with %q", res, err, out.String(), tc.want)
			}
		})
	}
	req, _ := change(t)
	if _, err := Run(t.Context(), failingWriter{}, req); err == nil || !strings.Contains(err.Error(), "write verdict: disk full") {
		t.Errorf("error = %v, want the write failure", err)
	}
}
