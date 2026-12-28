package report

import (
	"errors"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

func explanation(t *testing.T, v verdict.Verdict, p *policy.Policy) string {
	t.Helper()
	var b strings.Builder
	if err := WriteExplanation(&b, v, p); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestWriteExplanation(t *testing.T) {
	v := fullVerdict()
	v.Triggers = []string{"G7.security-paths", "oversize", "repo.no-risk"}
	v.Reasons = append(v.Reasons,
		verdict.Reason{Rule: "oversize", Detail: "9 changed files, over the limit of 5"},
		verdict.Reason{Rule: "floor", File: "auth/login.go", Detail: "medium floor: auth code"})
	p := &policy.Policy{Version: 1, Triggers: map[string]*policy.Trigger{
		"G7.security-paths": {Risk: policy.RiskMedium, Reviewers: []string{"security", "platform"}, Paths: []string{"auth/**"}},
		"repo.no-risk":      {Paths: []string{"x/**"}},
	}}
	golden(t, "explain.txt", explanation(t, v, p))
}

func TestWriteExplanationWithoutAPolicy(t *testing.T) {
	golden(t, "explain-error.txt", explanation(t, verdict.Failed(errors.New("git failed")), nil))
}

func TestExplanationNamesMissingLayers(t *testing.T) {
	v := fullVerdict()
	v.Inputs.OrgPolicySHA256 = ""
	got := explanation(t, v, &policy.Policy{Version: 1})
	if !strings.Contains(got, "org baseline: none\n  repo policy: sha256 eee") {
		t.Errorf("explanation = %s", got)
	}
}

func TestExplanationListsWaivers(t *testing.T) {
	v := verdict.Verdict{Reasons: []verdict.Reason{{Rule: verdict.RuleWaiver, File: "a.go", Detail: "W-1 waives G3.x"}}}
	if got := explanation(t, v, nil); !strings.Contains(got, "\nwaivers:\n  - a.go: W-1 waives G3.x\n") || strings.Contains(got, "floors and score") {
		t.Errorf("explanation = %s, want the waiver in its own section", got)
	}
}
