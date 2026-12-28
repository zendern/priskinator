package triggers

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/policy"
)

var today = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

const (
	soon = "2027-01-31"
	past = "2027-01-09"
)

func waive(id, rule, expires string, paths ...string) policy.Waiver {
	return policy.Waiver{ID: id, Rule: rule, Expires: expires, Paths: paths}
}

func TestWaive(t *testing.T) {
	a, b := Evidence{Path: "x/a"}, Evidence{Path: "y/b"}
	inert := Evidence{Path: "y/c", CommentOnly: true}
	hit := func(r policy.Risk, files ...Evidence) []Hit {
		return []Hit{{Rule: "repo.x", Risk: r, Reviewers: []string{"t"}, Files: files}}
	}
	active, expired := waive("W-1", "repo.x", soon, "x/**"), waive("W-0", "repo.x", past, "x/**")
	for name, tc := range map[string]struct {
		waivers []policy.Waiver
		hits    []Hit
		kept    []Hit
		waived  []Waived
	}{
		"no waiver":        {nil, hit("high", a), hit("high", a), nil},
		"the only file":    {[]policy.Waiver{active}, hit("high", a), nil, []Waived{{active, "x/a", true}}},
		"one of two files": {[]policy.Waiver{active}, hit("high", a, b), hit("high", b), []Waived{{active, "x/a", true}}},
		"another rule":     {[]policy.Waiver{waive("W-1", "repo.y", soon, "**")}, hit("high", a), hit("high", a), nil},
		"another path":     {[]policy.Waiver{active}, hit("high", b), hit("high", b), nil},
		"expired":          {[]policy.Waiver{expired}, hit("high", a), hit("high", a), []Waived{{expired, "x/a", false}}},
		"expired, renewed": {[]policy.Waiver{expired, active}, hit("high", a), nil, []Waived{{active, "x/a", true}}},
		"two expired":      {[]policy.Waiver{expired, waive("W-2", "repo.x", past, "x/a")}, hit("high", a), hit("high", a), []Waived{{expired, "x/a", false}}},
		// Only the comment edit is left, so the rule fires at the lower risk.
		"comment-only rest": {[]policy.Waiver{active}, hit("high", a, inert), hit("low", inert), []Waived{{active, "x/a", true}}},
		"bad glob":          {[]policy.Waiver{waive("W-1", "repo.x", soon, "[")}, hit("high", a), hit("high", a), nil},
		"moved in": {
			[]policy.Waiver{active}, hit("high", Evidence{Path: "x/a", OldPath: "y/a"}), hit("high", Evidence{Path: "x/a", OldPath: "y/a"}), nil,
		},
		"moved inside": {
			[]policy.Waiver{active}, hit("high", Evidence{Path: "x/a", OldPath: "x/b"}), nil, []Waived{{active, "x/a", true}},
		},
		"among others": {
			[]policy.Waiver{waive("W-2", "repo.y", soon, "**"), active},
			[]Hit{{Rule: "repo.gone", Files: []Evidence{a}}, {Rule: "repo.x", Files: []Evidence{a}}, {Rule: "repo.z", Files: []Evidence{b}}},
			[]Hit{{Rule: "repo.gone", Files: []Evidence{a}}, {Rule: "repo.z", Files: []Evidence{b}}},
			[]Waived{{active, "x/a", true}},
		},
		"unknown rule": {
			[]policy.Waiver{waive("W-1", "repo.gone", soon, "**")}, []Hit{{Rule: "repo.gone", Files: []Evidence{a}}}, []Hit{{Rule: "repo.gone", Files: []Evidence{a}}}, nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := &policy.Policy{
				CommentOnly: policy.CommentOnly{Risk: policy.RiskLow}, Waivers: tc.waivers,
				Triggers: map[string]*policy.Trigger{"repo.x": {Risk: policy.RiskHigh}, "repo.y": {Risk: policy.RiskHigh}, "repo.z": {}},
			}
			kept, waived := Waive(p, tc.hits, today)
			if !reflect.DeepEqual(kept, tc.kept) || !reflect.DeepEqual(waived, tc.waived) {
				t.Errorf("Waive = %+v, %+v\nwant %+v, %+v", kept, waived, tc.kept, tc.waived)
			}
		})
	}
}

func TestWaiveFollowsTheCaseSetting(t *testing.T) {
	for _, sensitive := range []bool{false, true} {
		p := &policy.Policy{
			Match: policy.Match{CaseSensitive: ptr(sensitive)}, Triggers: map[string]*policy.Trigger{"repo.x": {}},
			Waivers: []policy.Waiver{waive("W-1", "repo.x", soon, "Docs/*")},
		}
		kept, _ := Waive(p, []Hit{{Rule: "repo.x", Files: []Evidence{{Path: "dOCS/a"}}}}, today)
		if want := map[bool][]string{false: nil, true: {"repo.x"}}[sensitive]; !slices.Equal(rules(kept), want) {
			t.Errorf("case sensitive %v: kept %v, want %v", sensitive, rules(kept), want)
		}
	}
}
