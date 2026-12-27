// Package calibration holds the result of scoring a repository's past pull
// requests (ADR 0013, ADR 0032): one verdict per merged pull request, and the
// counts that thresholds are chosen from. It is data and arithmetic only.
// internal/engine fills it in and internal/report renders it.
package calibration

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

// Simulation is a policy replayed over the pull requests merged in a period.
type Simulation struct {
	// Since is included and Until is not.
	Since, Until time.Time
	// PRs are in merge order, oldest first.
	PRs []PR
	// Skipped counts the commits in the period that were left out because no
	// pull request is known for them, such as direct pushes. Without the
	// forge's list of pull requests, that includes rebase merges.
	Skipped int
	// Missing counts the listed pull requests that were left out because their
	// commits are not on the branch, or could not be told apart.
	Missing int
	// UntracedFixes counts the fixes whose earlier lines git could not trace,
	// so a pull request they fixed may be missing its mark.
	UntracedFixes int
}

// PR is one merged pull request and the verdict it would have had.
type PR struct {
	Number int
	// Title is untrusted text.
	Title string
	// Commit is the squashed or merge commit on the branch, or the last of the
	// rebased ones.
	Commit   string
	MergedAt time.Time
	Verdict  verdict.Verdict
	// RevertedBy is the first later commit that reverted this pull request, or
	// nil when none has so far.
	RevertedBy *Followup
	// FixedBy is the first fix merged within 30 days that changed a line this
	// pull request wrote, or nil when there is none.
	FixedBy *Followup
}

// Followup is a later commit that shows a pull request was risky (ADR 0023).
type Followup struct {
	Commit string
	// Number is the pull request that merged the commit, or 0 when it names none.
	Number int
	At     time.Time
}

// Level is the pull requests at one risk level.
type Level struct {
	Name string
	PRs  int
	// Reverted is how many of them were later reverted.
	Reverted int
	// Fixed is how many needed a fix within 30 days.
	Fixed int
}

// Count is how many pull requests have something in common.
type Count struct {
	Name string
	PRs  int
}

// Week is the pull requests merged in one week.
type Week struct {
	// Start is Monday, 00:00 UTC.
	Start time.Time
	PRs   int
	// Triggered is how many fired at least one trigger, and High how many were
	// high risk.
	Triggered, High int
}

// Summary is the counts over a Simulation.
type Summary struct {
	PRs int
	// Risks counts pull requests by risk, from low to high.
	Risks []Level
	// Review is how many needed human review, and Triggered how many fired at
	// least one trigger.
	Review, Triggered int
	// Incomplete is how many verdicts were not fully computed. Those fail
	// closed, so many of them make the other counts too strict.
	Incomplete int
	// Rules counts pull requests by trigger, most frequent first.
	Rules []Count
	// Weeks has every week of the period, including those with no merges, so
	// that averages over it are fair. The first and last can be partial.
	Weeks []Week
}

// Summarize counts the pull requests in s.
func Summarize(s Simulation) Summary {
	out := Summary{PRs: len(s.PRs), Weeks: weeks(s.Since, s.Until)}
	risks := map[policy.Risk]Level{}
	rules := map[string]int{}
	for _, pr := range s.PRs {
		v := pr.Verdict
		level := risks[v.Risk]
		level.PRs++
		if pr.RevertedBy != nil {
			level.Reverted++
		}
		if pr.FixedBy != nil {
			level.Fixed++
		}
		risks[v.Risk] = level
		week := &out.Weeks[weekIndex(s.Since, pr.MergedAt)]
		week.PRs++
		if v.HumanReview == verdict.HumanReviewRequired {
			out.Review++
		}
		if v.Risk == policy.RiskHigh {
			week.High++
		}
		if len(v.Triggers) > 0 {
			out.Triggered++
			week.Triggered++
		}
		if v.Evaluation != verdict.EvaluationOK {
			out.Incomplete++
		}
		for _, rule := range v.Triggers {
			rules[rule]++
		}
	}
	for _, r := range []policy.Risk{policy.RiskLow, policy.RiskMedium, policy.RiskHigh} {
		level := risks[r]
		level.Name = string(r)
		out.Risks = append(out.Risks, level)
	}
	for _, id := range slices.Sorted(maps.Keys(rules)) {
		out.Rules = append(out.Rules, Count{Name: id, PRs: rules[id]})
	}
	slices.SortStableFunc(out.Rules, func(a, b Count) int { return cmp.Compare(b.PRs, a.PRs) })
	return out
}

const hoursPerWeek = 168

// weekStart returns the Monday, 00:00 UTC, on or before t.
func weekStart(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	sinceMonday := (int(t.UTC().Weekday()) + 6) % 7
	return time.Date(y, m, d-sinceMonday, 0, 0, 0, 0, time.UTC)
}

func weekIndex(since, t time.Time) int {
	return int(t.Sub(weekStart(since)).Hours()) / hoursPerWeek
}

func weeks(since, until time.Time) []Week {
	var out []Week
	for start := weekStart(since); start.Before(until); start = start.AddDate(0, 0, 7) {
		out = append(out, Week{Start: start})
	}
	return out
}
