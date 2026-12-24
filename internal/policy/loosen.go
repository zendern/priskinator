package policy

import (
	"fmt"
	"slices"
)

// Loosenings returns every way the effective policy to is looser than the
// effective policy from, using Merge's per-field rules, plus each rule and
// scoring floor from drops (Merge only adds them, so it cannot see one go).
// The engine uses it when a change deletes the repo policy or makes it
// invalid: from is the base's effective policy and to is what later changes
// would get without the repo policy, so each entry names a repo rule the
// change removes (ADR 0010). Applied is always false: nothing is applied.
func Loosenings(from, to *Policy) []Weakening {
	_, ws := Merge(from, to)
	ids := make([]string, 0, len(from.Triggers))
	for id := range from.Triggers {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if _, kept := to.Triggers[id]; !kept && from.Triggers[id].IsEnabled() {
			ws = append(ws, Weakening{Rule: id, Path: "/triggers/" + id, Message: "removes the rule"})
		}
	}
	for _, f := range from.Scoring.Floors {
		if !slices.ContainsFunc(to.Scoring.Floors, func(e Floor) bool {
			return e.Risk == f.Risk && slices.Equal(e.Paths, f.Paths)
		}) {
			ws = append(ws, Weakening{Path: "/scoring/floors", Message: fmt.Sprintf("removes the %s floor %q", f.Risk, f.Description)})
		}
	}
	return ws
}
