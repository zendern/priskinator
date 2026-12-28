package policy

import (
	"reflect"
	"slices"
	"testing"
)

func resolved(t *testing.T, repo string) *Policy {
	t.Helper()
	res, err := Resolve(nil, []byte(repo))
	if err != nil || res.ConfigErr != nil {
		t.Fatalf("Resolve: %v, %v", err, res.ConfigErr)
	}
	return res.Policy
}

func TestLoosenings(t *testing.T) {
	from := resolved(t, `version: 1
limits:
  max_changed_lines: 4000
triggers:
  G3.lint-config:
    risk: high
  G7.security-paths:
    reviewers: [security, appsec]
  repo.payments:
    paths: ["payments/**"]
    reviewers: [payments]
    risk: high
  repo.off:
    enabled: false
    paths: ["off/**"]
scoring:
  floors:
    - description: billing code
      paths: ["billing/**"]
      risk: high
`)
	got := Loosenings(from, Defaults())
	want := []Weakening{
		{Path: "/limits/max_changed_lines", Message: "raises 4000 to 5000"},
		{Rule: "G3.lint-config", Path: "/triggers/G3.lint-config/risk", Message: "lowers the risk floor from high to medium"},
		{Rule: "G7.security-paths", Path: "/triggers/G7.security-paths/reviewers", Message: "removes baseline reviewers: [appsec]"},
		{Rule: "repo.payments", Path: "/triggers/repo.payments", Message: "removes the rule"},
		{Path: "/scoring/floors", Message: `removes the high floor "billing code"`},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Loosenings =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLooseningsNone(t *testing.T) {
	if got := Loosenings(Defaults(), Defaults()); len(got) != 0 {
		t.Errorf("same policy = %+v, want none", got)
	}
	// A repo policy that only loosened the defaults removes nothing when it
	// goes: the defaults are tighter.
	loose := resolved(t, "version: 1\nlimits:\n  max_changed_lines: 9000\n")
	if got := Loosenings(loose, Defaults()); len(got) != 0 {
		t.Errorf("removing a loosening = %+v, want none", got)
	}
	// A floor kept with another description is the same floor.
	from := resolved(t, "version: 1\nscoring:\n  floors:\n    - {description: a, paths: [\"x/**\"], risk: high}\n")
	to := resolved(t, "version: 1\nscoring:\n  floors:\n    - {description: b, paths: [\"x/**\"], risk: high}\n")
	if got := Loosenings(from, to); len(got) != 0 {
		t.Errorf("kept floor = %+v, want none", got)
	}
}

func TestLooseningsFloorIdentity(t *testing.T) {
	from := resolved(t, "version: 1\nscoring:\n  floors:\n    - {description: a, paths: [\"x/**\"], risk: high}\n")
	for name, repo := range map[string]string{
		"lower risk":  "version: 1\nscoring:\n  floors:\n    - {description: a, paths: [\"x/**\"], risk: medium}\n",
		"other paths": "version: 1\nscoring:\n  floors:\n    - {description: a, paths: [\"y/**\"], risk: high}\n",
	} {
		if got := Loosenings(from, resolved(t, repo)); len(got) != 1 || got[0].Path != "/scoring/floors" {
			t.Errorf("%s: Loosenings = %+v, want the floor removed", name, got)
		}
	}
}

// Edits compare two repo policies, so every way one can give up its own
// setting has to be seen, including just leaving it out, and a change that
// only tightens or rearranges must stay quiet.
func TestLooseningsBetweenRepoPolicies(t *testing.T) {
	const org = `version: 1
ai:
  provider: anthropic
  model: a
  allowed:
    - {provider: anthropic, models: [a, b, c]}
`
	rule := func(body string) string { return "triggers:\n  repo.pay:\n    paths: [\"pay/**\"]\n" + body }
	floor := func(body string) string { return "scoring:\n  floors:\n" + body }
	const (
		aHigh   = "    - {description: f, paths: [\"a/**\"], risk: high}\n"
		aMedium = "    - {description: f, paths: [\"a/**\"], risk: medium}\n"
		abHigh  = "    - {description: f, paths: [\"a/**\", \"b/**\"], risk: high}\n"
		abSkip  = "    - {description: g, paths: [\"a/**\", \"b/**\"], risk: high, skip_tests: true}\n"
		aSkip   = "    - {description: f, paths: [\"a/**\"], risk: high, skip_tests: true}\n"
	)
	for name, tc := range map[string]struct {
		from, to string
		want     []string
	}{
		"drops a rule's reviewers":        {rule("    reviewers: [pay]\n"), rule(""), []string{"/triggers/repo.pay/reviewers removes baseline reviewers: [pay]"}},
		"drops a rule's paths":            {"triggers:\n  G9.test-skips:\n    add_paths: [\"x/**\"]\n", "", []string{"/triggers/G9.test-skips/paths removes baseline paths: [x/**]"}},
		"drops comment_only full":         {rule("    comment_only: full\n"), rule(""), []string{"/triggers/repo.pay/comment_only lowers comment-only edits below the rule's risk"}},
		"names a lower risk":              {rule(""), rule("    risk: medium\n"), []string{"/triggers/repo.pay/risk lowers the risk floor from high to medium"}},
		"drops a low risk, so it is high": {rule("    risk: low\n"), rule(""), nil},
		"changes a rule that was off":     {rule("    enabled: false\n    reviewers: [pay]\n"), rule("    enabled: false\n"), nil},
		"turns a rule off":                {rule(""), rule("    enabled: false\n"), []string{"/triggers/repo.pay/enabled disables a baseline rule"}},

		"raises a floor":                {floor(aMedium), floor(aHigh), nil},
		"adds paths to a floor":         {floor(aHigh), floor(abHigh), nil},
		"takes paths from a floor":      {floor(abHigh), floor(aHigh), []string{`/scoring/floors removes paths from the high floor "f": [b/**]`}},
		"lowers a floor":                {floor(aHigh), floor(aMedium), []string{`/scoring/floors removes the high floor "f"`}},
		"makes a floor skip tests":      {floor(aHigh), floor(aSkip), []string{`/scoring/floors floor "f" skips test files`}},
		"makes a floor count tests":     {floor(aSkip), floor(aHigh), nil},
		"leaves a floor that skips":     {floor(aHigh + abSkip), floor(abSkip), []string{`/scoring/floors removes the high floor "f"`}},
		"leaves a skipping floor equal": {floor(aSkip + abSkip), floor(abSkip), nil},

		"raises its exclude limits": {
			"scoring:\n  exclude_limits: {max_excluded_percent: 5, max_repo_patterns: 0}\n",
			"scoring:\n  exclude_limits: {max_excluded_percent: 10, max_repo_patterns: 2}\n  exclude_paths: [\"docs/**\"]\n",
			[]string{
				"/scoring/exclude_limits/max_excluded_percent raises 5 to 10",
				"/scoring/exclude_limits/max_repo_patterns raises 0 to 2",
				"/scoring/exclude_paths excludes paths the baseline scores: docs/**",
			},
		},
		"drops its exclude limits": {
			"scoring:\n  exclude_limits: {max_repo_patterns: 3}\n", "",
			[]string{"/scoring/exclude_limits/max_repo_patterns removes the limit of 3"},
		},
		"lowers its exclude limits": {
			"scoring:\n  exclude_limits: {max_excluded_percent: 10}\n",
			"scoring:\n  exclude_limits: {max_excluded_percent: 5, max_repo_patterns: 3}\n", nil,
		},
		"allows skip_tests again": {
			"scoring:\n  repo_skip_tests: false\n", floor(aSkip),
			[]string{"/scoring/repo_skip_tests allows floors to skip test files again", `/scoring/floors floor "f" skips test files`},
		},
		"keeps skip_tests forbidden": {"scoring:\n  repo_skip_tests: false\n", "scoring:\n  repo_skip_tests: false\n", nil},
		"forbids skip_tests":         {"", "scoring:\n  repo_skip_tests: false\n", nil},

		"picks another approved model":  {"ai: {model: b}\n", "ai: {model: c}\n", nil},
		"goes back to the org's model":  {"ai: {model: b}\n", "", nil},
		"approves more models again":    {"ai:\n  allowed:\n    - {provider: anthropic, models: [a]}\n", "", []string{`/ai/allowed adds models [b c] for "anthropic"`}},
		"approves fewer models":         {"", "ai:\n  allowed:\n    - {provider: anthropic, models: [a]}\n", nil},
		"stops requiring the AI":        {"ai: {required: true, enabled: true}\n", "ai: {enabled: true}\n", []string{"/ai/required stops requiring the AI assessment"}},
		"turns off a required AI":       {"ai: {required: true, enabled: true}\n", "ai: {required: true}\n", []string{"/ai/enabled disables a required AI assessment"}},
		"turns the AI on":               {"", "ai: {enabled: true}\n", nil},
		"drops a limit back to default": {"limits: {max_changed_files: 10}\n", "", []string{"/limits/max_changed_files raises 10 to 300"}},
	} {
		t.Run(name, func(t *testing.T) {
			effective := func(repo string) *Policy {
				res, err := Resolve([]byte(org), []byte("version: 1\n"+repo))
				if err != nil || res.ConfigErr != nil {
					t.Fatalf("Resolve: %v, %v", err, res.ConfigErr)
				}
				return res.Policy
			}
			from, to := effective(tc.from), effective(tc.to)
			fromCopy, toCopy := clone(from), clone(to)
			var got []string
			for _, w := range Loosenings(from, to) {
				got = append(got, w.Path+" "+w.Message)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Loosenings\n%q\nwant\n%q", got, tc.want)
			}
			if !reflect.DeepEqual(from, fromCopy) || !reflect.DeepEqual(to, toCopy) {
				t.Error("Loosenings changed its input")
			}
		})
	}
}
