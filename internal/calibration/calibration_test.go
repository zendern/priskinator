package calibration

import (
	"reflect"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

func day(d, hour int) time.Time {
	return time.Date(2026, time.March, d, hour, 0, 0, 0, time.UTC)
}

func pr(merged time.Time, risk policy.Risk, review string, eval verdict.Evaluation, triggers ...string) PR {
	return PR{MergedAt: merged, Verdict: verdict.Verdict{Risk: risk, HumanReview: review, Evaluation: eval, Triggers: triggers}}
}

func TestSummarize(t *testing.T) {
	const yes, no = verdict.HumanReviewRequired, verdict.HumanReviewOptional
	const ok = verdict.EvaluationOK
	s := Simulation{
		// Wednesday to the Tuesday two weeks later: three calendar weeks.
		Since: day(4, 0), Until: day(17, 0),
		PRs: []PR{
			pr(day(4, 0), policy.RiskLow, no, ok),
			// The last hour of Sunday, then the first moment of Monday.
			pr(day(8, 23), policy.RiskHigh, yes, ok, "G2.a", "G1.b"),
			pr(day(9, 0), policy.RiskMedium, yes, ok),
			pr(day(9, 1), policy.RiskMedium, yes, verdict.EvaluationDegraded, "G9.z"),
			// Monday in Auckland is still Sunday in UTC.
			pr(time.Date(2026, 3, 16, 8, 0, 0, 0, time.FixedZone("NZDT", 13*3600)), policy.RiskHigh, yes, verdict.EvaluationError, "G9.z"),
		},
	}
	s.PRs[4].FixedBy = &Followup{Commit: "def"}
	s.PRs[2].RevertedBy = &Followup{Commit: "abc"}
	want := Summary{
		PRs:    5,
		Risks:  []Level{{"low", 1, 0, 0}, {"medium", 2, 1, 0}, {"high", 2, 0, 1}},
		Review: 4, Triggered: 3, Incomplete: 2,
		Rules: []Count{{"G9.z", 2}, {"G1.b", 1}, {"G2.a", 1}},
		Weeks: []Week{
			{Start: day(2, 0), PRs: 2, Triggered: 1, High: 1},
			{Start: day(9, 0), PRs: 3, Triggered: 2, High: 1},
			{Start: day(16, 0)},
		},
	}
	if got := Summarize(s); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestWeeksStartOnMonday(t *testing.T) {
	for name, tc := range map[string]struct {
		since, until time.Time
		want         []time.Time
	}{
		"Monday to Monday":  {day(2, 0), day(9, 0), []time.Time{day(2, 0)}},
		"Sunday to Tuesday": {day(8, 5), day(10, 0), []time.Time{day(2, 0), day(9, 0)}},
		"one hour":          {day(5, 1), day(5, 2), []time.Time{day(2, 0)}},
	} {
		var got []time.Time
		for _, w := range weeks(tc.since, tc.until) {
			got = append(got, w.Start)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestSummarizeNothing(t *testing.T) {
	got := Summarize(Simulation{Since: day(2, 0), Until: day(3, 0)})
	want := Summary{Risks: []Level{{Name: "low"}, {Name: "medium"}, {Name: "high"}}, Weeks: []Week{{Start: day(2, 0)}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
