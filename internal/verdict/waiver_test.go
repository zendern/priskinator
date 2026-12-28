package verdict

import (
	"slices"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/triggers"
)

func TestEvaluateAppliesWaivers(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for expires, tc := range map[string]struct {
		fires  bool
		detail string
	}{
		"2027-01-16": {false, "W-1 waives repo.x until 2027-01-16 (owner ana): why"},
		"2027-01-15": {false, "W-1 waives repo.x until 2027-01-15, 14 days left (owner ana): why"},
		"2027-01-01": {false, "W-1 waives repo.x until 2027-01-01, 0 days left (owner ana): why"},
		"2026-12-31": {true, "W-1 for repo.x expired on 2026-12-31"},
		"2027-06-01": {true, "W-1 for repo.x does not apply: it expires on 2027-06-01, more than 90 days ahead"},
	} {
		p := policy.Defaults()
		p.Triggers["repo.x"] = &policy.Trigger{Paths: []string{"x/**"}, Reviewers: []string{"team"}, Risk: policy.RiskHigh}
		p.Waivers = []policy.Waiver{{ID: "W-1", Rule: "repo.x", Paths: []string{"x/**"}, Justification: "why", Owner: "ana", Expires: expires}}
		v := Evaluate(Input{
			Policy: &policy.Result{Policy: p}, Now: now,
			ChangeSet: changeset.ChangeSet{Files: []changeset.File{{Path: "x/a", Status: changeset.StatusModified}}},
			// A content rule's finding is waived the same way.
			Content: Content{Findings: []triggers.Finding{{Rule: "repo.x", Path: "x/b", Line: 1}}},
		})
		fires := slices.Contains(v.Triggers, "repo.x")
		if fires != tc.fires || (v.Risk == policy.RiskHigh) != tc.fires || slices.Contains(v.RequiredReviewers, "team") != tc.fires {
			t.Errorf("%s: triggers %v, risk %s, reviewers %v, want the rule to fire: %v", expires, v.Triggers, v.Risk, v.RequiredReviewers, tc.fires)
		}
		for _, file := range []string{"x/a", "x/b"} {
			if !slices.Contains(v.Reasons, Reason{Rule: RuleWaiver, File: file, Detail: tc.detail}) {
				t.Errorf("%s: reasons %+v, want %q for %s", expires, v.Reasons, tc.detail, file)
			}
		}
	}
}
