package policy

import (
	"fmt"
	"slices"
	"strings"
)

// Loosenings returns every way the effective policy to is looser than the
// effective policy from, by Merge's per-field rules, plus what Merge cannot
// see: rules, floors and settings that from has and to leaves out. The engine
// uses it on a change to the repo policy: from is the base's effective policy
// and to is what later changes would get, so each entry names one of the
// repo's own rules the change loosens (ADR 0010, ADR 0020). Applied is always
// false: nothing is applied.
//
// Both policies were layered on the same org baseline, so what only the org
// baseline may decide, such as which AI supplier a repo may pick, was settled
// when each was resolved. Picking another approved supplier is not a
// loosening; approving more of them than the repo did is.
func Loosenings(from, to *Policy) []Weakening {
	f, t := clone(from), clone(to)
	var ws []Weakening
	report := func(path, format string, args ...any) {
		ws = append(ws, Weakening{Path: path, Message: fmt.Sprintf(format, args...)})
	}

	// Merge refuses these with a message about the org baseline, so they are
	// compared here and then set equal, which leaves Merge nothing to refuse.
	fl, tl := &f.Scoring.ExcludeLimits, &t.Scoring.ExcludeLimits
	raised(fl.MaxExcludedPercent, tl.MaxExcludedPercent, "/scoring/exclude_limits/max_excluded_percent", report)
	raised(fl.MaxRepoPatterns, tl.MaxRepoPatterns, "/scoring/exclude_limits/max_repo_patterns", report)
	*fl = *tl
	if isFalse(f.Scoring.RepoSkipTests) && !isFalse(t.Scoring.RepoSkipTests) {
		report("/scoring/repo_skip_tests", "allows floors to skip test files again")
	}
	f.Scoring.RepoSkipTests = t.Scoring.RepoSkipTests
	if wider := widens(t.AI.Allowed, f.AI.Allowed); len(wider) > 0 {
		report("/ai/allowed", "%s", strings.Join(wider, "; "))
	}
	f.AI.Allowed, f.AI.Provider, f.AI.Model, f.AI.Endpoint = t.AI.Allowed, t.AI.Provider, t.AI.Model, t.AI.Endpoint

	ws = append(ws, widerWaivers(f.Waivers, t.Waivers)...)
	f.Waivers = t.Waivers

	// A rule that was off protected nothing, so no change to it loosens.
	for id, r := range f.Triggers {
		if !r.IsEnabled() {
			delete(f.Triggers, id)
		}
	}
	explicit(f)
	explicit(t)
	_, merged := Merge(f, t)
	ws = append(ws, merged...)

	ids := make([]string, 0, len(f.Triggers))
	for id := range f.Triggers {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if _, kept := t.Triggers[id]; !kept {
			ws = append(ws, Weakening{Rule: id, Path: "/triggers/" + id, Message: "removes the rule"})
		}
	}
	for _, floor := range f.Scoring.Floors {
		lost := uncovered(floor, t.Scoring.Floors)
		if len(lost) == len(floor.Paths) {
			report("/scoring/floors", "removes the %s floor %q", floor.Risk, floor.Description)
		} else if len(lost) > 0 {
			report("/scoring/floors", "removes paths from the %s floor %q: %v", floor.Risk, floor.Description, lost)
		}
	}
	return ws
}

// raised reports a limit that went up or away. An unset limit is no limit.
func raised(from, to *int, path string, report func(path, format string, args ...any)) {
	if from == nil {
		return
	}
	if to == nil {
		report(path, "removes the limit of %d", *from)
	} else if *to > *from {
		report(path, "raises %d to %d", *from, *to)
	}
}

// explicit writes out what an unset field means, because Merge reads unset as
// "inherit" and would miss a value that was dropped. A rule with no risk
// fires at high risk, and the AI is off and optional unless set.
func explicit(p *Policy) {
	p.AI.Enabled = ptr(p.AI.IsEnabled())
	p.AI.Required = ptr(p.AI.IsRequired())
	for _, t := range p.Triggers {
		if t.Paths == nil {
			t.Paths = []string{}
		}
		if t.Reviewers == nil {
			t.Reviewers = []string{}
		}
		if t.Risk == "" {
			t.Risk = RiskHigh
		}
		if t.CommentOnly == "" {
			t.CommentOnly = CommentOnlyReduced
		}
	}
}

// uncovered returns the paths of floor that no floor in floors holds to at
// least its risk. Paths are compared as written, as for rules. A floor that
// skips tests covers one that doesn't only when it is the same floor: Merge
// reports that switch itself.
func uncovered(floor Floor, floors []Floor) []string {
	if floorIndex(floors, floor) >= 0 {
		return nil
	}
	var out []string
	for _, p := range floor.Paths {
		if !slices.ContainsFunc(floors, func(e Floor) bool {
			return e.Risk.Rank() >= floor.Risk.Rank() && (floor.SkipTests || !e.SkipTests) && slices.Contains(e.Paths, p)
		}) {
			out = append(out, p)
		}
	}
	return out
}

func isFalse(b *bool) bool { return b != nil && !*b }
