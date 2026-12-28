package gate

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/report"
)

const evidenceRole = "arn:aws:iam::123456789012:role/evidence"

// fakeStore answers the evidence store's requests in memory and passes the
// others on.
type fakeStore struct {
	*fakeForge
	status   int // of a write; 0 means stored
	audience string
	session  url.Values
	keys     []string
	records  [][]byte
	before   []int // how many of the gate's own writes came before each record
}

func (s *fakeStore) RoundTrip(r *http.Request) (*http.Response, error) {
	if a := r.URL.Query().Get("audience"); r.URL.Host == "runner.example" && a != "sts.example" {
		s.audience = a
		return answer(r, http.StatusOK, `{"value":"aws-proof"}`), nil
	}
	if !strings.HasSuffix(r.URL.Host, ".amazonaws.com") {
		return s.fakeForge.RoundTrip(r)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	if r.URL.Host == "sts.eu-west-1.amazonaws.com" {
		s.session, err = url.ParseQuery(string(body))
		return answer(r, http.StatusOK, `<AssumeRoleWithWebIdentityResponse><AssumeRoleWithWebIdentityResult><Credentials>
<AccessKeyId>a</AccessKeyId><SecretAccessKey>s</SecretAccessKey><SessionToken>t</SessionToken><Expiration>2099-01-01T00:00:00Z</Expiration>
</Credentials></AssumeRoleWithWebIdentityResult></AssumeRoleWithWebIdentityResponse>`), err
	}
	s.keys, s.records = append(s.keys, r.URL.Host+r.URL.Path), append(s.records, body)
	s.before = append(s.before, len(s.calls))
	if s.status != 0 {
		return answer(r, s.status, "<Error><Code>AccessDenied</Code><Message>"+evidenceRole+" may not</Message></Error>"), nil
	}
	resp := answer(r, http.StatusOK, "")
	resp.Header.Set("X-Amz-Version-Id", "1")
	return resp, nil
}

// storing is publishing, set up to store evidence too, in a GitHub Actions job.
func storing(t *testing.T, mode Mode) (Request, *fakeStore) {
	t.Helper()
	req, f := publishing(t, mode)
	s := &fakeStore{fakeForge: f}
	env := req.Getenv
	req.Getenv = func(k string) string {
		if v, ok := map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "o/r", "GITHUB_RUN_ID": "42"}[k]; ok {
			return v
		}
		return env(k)
	}
	req.Transport = s
	req.Evidence = &Evidence{Bucket: "records", Region: "eu-west-1", Role: evidenceRole}
	return req, s
}

func TestRunStoresEvidenceBeforeTheCheck(t *testing.T) {
	req, s := storing(t, Enforcing)
	s.pulls = "[" + pull(7, "trunk", req.HeadSHA) + "," + pull(9, "trunk", req.HeadSHA) + "]"
	res, err := Run(t.Context(), io.Discard, req)
	if err != nil || res.Posted != "pending" || res.Verdict.EvaluationFailed() {
		t.Fatalf("Run = %+v, %v, want a pending check", res, err)
	}
	if len(s.records) != 2 || slices.Index(s.calls, posted) < s.before[1] {
		t.Fatalf("%d records after %v of the calls %q, want 2 before the check", len(s.records), s.before, s.calls)
	}
	if s.audience != "sts.amazonaws.com" || s.session.Get("WebIdentityToken") != "aws-proof" ||
		s.session.Get("RoleArn") != evidenceRole || s.session.Get("RoleSessionName") != "run-42" {
		t.Errorf("audience %q, session %v", s.audience, s.session)
	}
	for i, id := range []string{"7", "9"} {
		if !regexp.MustCompile(`^records\.s3\.eu-west-1\.amazonaws\.com/github\.com/o/r/evaluations/[0-9TZ]+-[0-9a-f]{64}\.json$`).MatchString(s.keys[i]) {
			t.Errorf("stored at %s", s.keys[i])
		}
		var got struct {
			ChangeID string `json:"change_id"`
			Run      struct{ Platform string }
			Verdict  json.RawMessage
		}
		var want, have bytes.Buffer
		if err := json.Unmarshal(s.records[i], &got); err != nil {
			t.Fatal(err)
		}
		if err := report.Write(&want, report.JSON, res.Verdict); err != nil {
			t.Fatal(err)
		}
		if err := json.Indent(&have, got.Verdict, "", "  "); err != nil {
			t.Fatal(err)
		}
		if got.ChangeID != id || got.Run.Platform != "github-actions" || have.String() != strings.TrimSpace(want.String()) {
			t.Errorf("record = %s, want pull request %s with the verdict %s", s.records[i], id, want.String())
		}
	}
}

// TestRunFailsTheCheckWithoutEvidence is ADR 0009's rule: when a record can't
// be stored, the check does not pass.
func TestRunFailsTheCheckWithoutEvidence(t *testing.T) {
	for mode, want := range map[Mode]string{Shadow: "neutral", Advisory: "failure", Enforcing: "failure"} {
		t.Run(string(mode), func(t *testing.T) {
			req, s := storing(t, mode)
			s.status = http.StatusForbidden
			var out bytes.Buffer
			res, err := Run(t.Context(), &out, req)
			if err != nil || res.Posted != want || !res.Verdict.EvaluationFailed() || res.Verdict.Inputs.Head != req.HeadSHA {
				t.Fatalf("Run = %+v, %v, want a failed verdict posted as %s", res, err, want)
			}
			if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "evidence: pull request 7: ") || !strings.Contains(res.Warnings[0], "AccessDenied") {
				t.Errorf("warnings = %q, want why", res.Warnings)
			}
			for where, text := range map[string]string{"check": s.check.Output.Summary, "output": out.String()} {
				if !strings.Contains(text, "evidence record could not be stored") || strings.Contains(text, "123456789012") {
					t.Errorf("%s = %s, want the failure without the store's answer", where, text)
				}
			}
		})
	}
}

// TestRunKeepsEveryWarning checks that a failed comment doesn't hide why the
// evidence was not stored.
func TestRunKeepsEveryWarning(t *testing.T) {
	req, s := storing(t, Advisory)
	s.status, s.broken = http.StatusForbidden, "/repos/o/r/issues/7/comments"
	res, err := Run(t.Context(), io.Discard, req)
	if err != nil || len(res.Warnings) != 2 || !strings.HasPrefix(res.Warnings[0], "evidence: ") || !strings.Contains(res.Warnings[1], "comments") {
		t.Errorf("Run = %q, %v, want both warnings", res.Warnings, err)
	}
}

func TestRunRefusesEvidenceItCannotVouchFor(t *testing.T) {
	req, s := storing(t, Enforcing)
	env := req.Getenv
	req.Getenv = func(k string) string {
		if k == "GITHUB_ACTIONS" {
			return ""
		}
		return env(k)
	}
	res, err := Run(t.Context(), io.Discard, req)
	if err != nil || res.Posted != "failure" || len(s.records) != 0 || !strings.Contains(res.Warnings[0], `platform "local"`) {
		t.Errorf("outside CI: Run = %+v, %v after %d writes, want a failure and none", res, err, len(s.records))
	}

	req, s = storing(t, Enforcing)
	s.later = `[]`
	if res, err := Run(t.Context(), io.Discard, req); err != nil || !res.Superseded || len(s.records) != 0 {
		t.Errorf("superseded: Run = %+v, %v after %d writes, want none", res, err, len(s.records))
	}
}

func TestEvidenceConfiguration(t *testing.T) {
	req, s := storing(t, Enforcing)
	req.Evidence.Audience = "my-store"
	if _, err := Run(t.Context(), io.Discard, req); err != nil || s.audience != "my-store" {
		t.Errorf("asked for audience %q, %v", s.audience, err)
	}
	req.Evidence.Region = ""
	if _, err := Run(t.Context(), io.Discard, req); err == nil || !strings.Contains(err.Error(), "region") {
		t.Errorf("no region: %v", err)
	}
	req.Publish = nil
	s.auth = nil
	if _, err := Run(t.Context(), io.Discard, req); err == nil || !strings.Contains(err.Error(), "verdict that is posted") || len(s.auth) != 0 {
		t.Errorf("nothing posted: %v after %d reads", err, len(s.auth))
	}
}
