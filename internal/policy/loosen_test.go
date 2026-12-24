package policy

import (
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
