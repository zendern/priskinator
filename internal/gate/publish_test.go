package gate

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/broker"
	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

// publish answers the token exchange and the writes, each with the credential
// it must carry.
func (f *fakeForge) publish(r *http.Request) *http.Response {
	call := r.Method + " " + r.URL.Host + r.URL.Path
	f.calls = append(f.calls, call)
	known := map[string]struct {
		auth, body string
		status     int
	}{
		"GET runner.example/token":                 {"Bearer runner", `{"value":"proof"}`, http.StatusOK},
		"GET sts.example/sts/exchange":             {"Bearer proof", `{"token":"minted"}`, http.StatusOK},
		"POST api.github.com/repos/o/r/check-runs": {"Bearer minted", `{"id":1,"app":{"slug":"gate"}}`, http.StatusCreated},
		"POST " + comments7:                        {"Bearer minted", `{}`, http.StatusCreated},
		"POST " + labels7:                          {"Bearer minted", `[]`, http.StatusCreated},
		"DELETE api.github.com/installation/token": {"Bearer minted", ``, http.StatusNoContent},
	}
	want, ok := known[call]
	if !ok || r.URL.Path == f.broken || r.Header.Get("Authorization") != want.auth {
		return answer(r, http.StatusForbidden, `{"message":"refused"}`)
	}
	if call == "POST "+comments7 {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return answer(r, http.StatusBadRequest, `{}`)
		}
		f.comment = string(data)
	} else if r.Method == http.MethodPost && call != "POST "+labels7 {
		if err := json.NewDecoder(r.Body).Decode(&f.check); err != nil {
			return answer(r, http.StatusBadRequest, `{}`)
		}
	}
	return answer(r, want.status, want.body)
}

const (
	comments7 = "api.github.com/repos/o/r/issues/7/comments"
	labels7   = "api.github.com/repos/o/r/issues/7/labels"
	posted    = "POST api.github.com/repos/o/r/check-runs"
	revoked   = "DELETE api.github.com/installation/token"
)

// publishing is change, set up to post a check run.
func publishing(t *testing.T, mode Mode) (Request, *fakeForge) {
	t.Helper()
	req, f := change(t)
	env := map[string]string{
		"GH_TOKEN": "reader", "ACTIONS_ID_TOKEN_REQUEST_URL": "https://runner.example/token", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "runner",
	}
	req.Getenv = func(k string) string { return env[k] }
	req.Publish = &Publish{Mode: mode, CheckName: "risk", Broker: broker.Config{URL: "https://sts.example"}}
	return req, f
}

func TestRunPostsTheCheck(t *testing.T) {
	req, f := publishing(t, Enforcing)
	var out bytes.Buffer
	res, err := Run(t.Context(), &out, req)
	if err != nil || res.Posted != "pending" || res.Superseded {
		t.Fatalf("Run = %+v, %v, want a pending check posted", res, err)
	}
	if n := len(f.calls); n != 6 || f.calls[2] != posted || f.calls[3] != "POST "+labels7 || f.calls[4] != "POST "+comments7 || f.calls[5] != revoked {
		t.Errorf("calls = %q, want the exchange, the check, the label, the comment and then the token revoked", f.calls)
	}
	if f.check.Name != "risk" || f.check.HeadSHA != req.HeadSHA || f.check.Status != "in_progress" ||
		f.check.Output.Title != "low risk, human review required (enforcing)" || !strings.Contains(f.check.Output.Summary, "**Reviewers:**") {
		t.Errorf("check = %+v", f.check)
	}
	for _, want := range []string{`"body":"<!-- priskinator:gate -->\n## priskinator\n`, "**Reviewers:**", "Rated `" + req.HeadSHA[:12] + "`"} {
		if !strings.Contains(f.comment, want) {
			t.Errorf("comment = %s, want %s", f.comment, want)
		}
	}
	// The last read is the comment list, with the token that writes it.
	if want := []string{"Bearer reader", "Bearer reader", "Bearer reader", "Bearer reader", "Bearer minted"}; !slices.Equal(f.auth, want) {
		t.Errorf("reads used %q, want %q", f.auth, want)
	}
	for _, secret := range []string{"minted", "proof", "runner", "reader"} {
		if strings.Contains(out.String(), secret) || strings.Contains(f.check.Output.Summary, secret) {
			t.Errorf("the output or the check holds %q", secret)
		}
	}
}

func TestRunPostsNothingUnlessAsked(t *testing.T) {
	req, f := publishing(t, Shadow)
	req.Publish = nil
	if res, err := Run(t.Context(), io.Discard, req); err != nil || res.Posted != "" || len(f.calls) != 0 {
		t.Errorf("Run = %+v, %v with calls %q, want none", res, err, f.calls)
	}
	req, f = publishing(t, Shadow)
	f.pulls = `[]`
	if res, err := Run(t.Context(), io.Discard, req); err != nil || res.Posted != "" || len(f.calls) != 0 {
		t.Errorf("no pull request: Run = %+v, %v with calls %q, want no token requested", res, err, f.calls)
	}
}

// A verdict for a commit the pull request has left is out of date.
func TestRunDiscardsASupersededVerdict(t *testing.T) {
	req, f := publishing(t, Enforcing)
	f.later = "[" + pull(7, "trunk", strings.Repeat("c", 40)) + "]"
	res, err := Run(t.Context(), io.Discard, req)
	if err != nil || !res.Superseded || res.Posted != "" || slices.Contains(f.calls, posted) || !slices.Contains(f.calls, revoked) {
		t.Errorf("Run = %+v, %v with calls %q, want nothing posted and the token revoked", res, err, f.calls)
	}
}

// When the pull request can't be confirmed, a failure replaces any earlier
// passing check.
func TestRunPostsAFailureWhenItCannotLookAgain(t *testing.T) {
	req, f := publishing(t, Enforcing)
	f.later = "not a list"
	res, err := Run(t.Context(), io.Discard, req)
	if err != nil || res.Posted != "failure" || res.Superseded || !res.Verdict.EvaluationFailed() || res.Verdict.Inputs.Head != req.HeadSHA {
		t.Errorf("Run = %+v, %v, want a failed check that keeps its inputs", res, err)
	}
	if f.check.Conclusion != "failure" || f.check.Output.Title != "evaluation failed, human review required (enforcing)" {
		t.Errorf("check = %+v", f.check)
	}
}

func TestRunPublishErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		broken   string
		provider string
		want     string
	}{
		"unknown provider": {"", "vault", "unknown token provider"},
		"refused exchange": {"/sts/exchange", "", "exchange at sts.example"},
		"refused check":    {"/repos/o/r/check-runs", "", `post check "risk"`},
	} {
		t.Run(name, func(t *testing.T) {
			req, f := publishing(t, Shadow)
			f.broken, req.Publish.Broker.Provider = tc.broken, tc.provider
			var out bytes.Buffer
			res, err := Run(t.Context(), &out, req)
			if err == nil || !strings.Contains(err.Error(), tc.want) || res.Posted != "" || out.Len() != 0 {
				t.Errorf("Run = %+v, %v, output %q, want an error with %q", res, err, out.String(), tc.want)
			}
		})
	}
	req, f := publishing(t, Shadow)
	f.broken = "/installation/token"
	if res, err := Run(t.Context(), io.Discard, req); err != nil || res.Posted != "neutral" {
		t.Errorf("token not revoked: Run = %+v, %v, want the check to stand", res, err)
	}
}

// Shadow leaves no trace on the pull request besides the neutral check.
func TestRunCommentsOutsideShadow(t *testing.T) {
	for mode, want := range map[Mode]bool{Shadow: false, Advisory: true, Enforcing: true} {
		req, f := publishing(t, mode)
		res, err := Run(t.Context(), io.Discard, req)
		if err != nil || len(res.Warnings) != 0 || (f.comment != "") != want {
			t.Errorf("%s: Run = %+v, %v, comment %q, want a comment: %v", mode, res, err, f.comment, want)
		}
	}
}

func TestRunWarnsWhenItCannotComment(t *testing.T) {
	req, f := publishing(t, Advisory)
	f.broken = "/repos/o/r/issues/7/comments"
	res, err := Run(t.Context(), io.Discard, req)
	if err != nil || res.Posted != "neutral" || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "comments on o/r#7") {
		t.Errorf("Run = %+v, %v, want the check to stand and one warning", res, err)
	}
}

func TestConclusion(t *testing.T) {
	required := verdict.Verdict{Risk: policy.RiskLow, HumanReview: verdict.HumanReviewRequired, Evaluation: verdict.EvaluationOK}
	optional := required
	optional.HumanReview = verdict.HumanReviewOptional
	broken := optional
	broken.Evaluation = verdict.EvaluationError
	for name, tc := range map[string]struct {
		v                           verdict.Verdict
		shadow, advisory, enforcing github.Conclusion
	}{
		"review required": {required, github.Neutral, github.Neutral, github.Pending},
		"review optional": {optional, github.Neutral, github.Success, github.Success},
		"failed":          {broken, github.Neutral, github.Failure, github.Failure},
		"unknown":         {verdict.Verdict{}, github.Neutral, github.Neutral, github.Pending},
	} {
		got := [3]github.Conclusion{Shadow.conclusion(tc.v), Advisory.conclusion(tc.v), Enforcing.conclusion(tc.v)}
		if want := [3]github.Conclusion{tc.shadow, tc.advisory, tc.enforcing}; got != want {
			t.Errorf("%s: shadow, advisory, enforcing = %v, want %v", name, got, want)
		}
	}
}

func TestParseMode(t *testing.T) {
	for _, m := range []Mode{Shadow, Advisory, Enforcing} {
		if got, ok := ParseMode(string(m)); !ok || got != m {
			t.Errorf("ParseMode(%q) = %q, %v", m, got, ok)
		}
	}
	for _, s := range []string{"", "Shadow", "off"} {
		if got, ok := ParseMode(s); ok || got != "" {
			t.Errorf("ParseMode(%q) = %q, %v, want none", s, got, ok)
		}
	}
}
