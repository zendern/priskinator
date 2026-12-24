package policy

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The repository's own policy must stay valid, or dogfooding evaluates every
// PR against config-invalid. Its one loosening leaves the generated verdict
// cards out of scoring, and because a repo's exclude_paths replaces the
// default list, it must keep every default exclusion too.
func TestRepoPolicy(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".priskinator", "policy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Resolve(nil, data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Weakening{{Path: "/scoring/exclude_paths", Message: "excludes paths the baseline scores: [assets/verdict/**]", Applied: true}}
	if res.ConfigErr != nil || !slices.Equal(res.Weakenings, want) || len(res.Triggers) > 0 {
		t.Errorf("repo policy: config error %v, weakenings %+v, triggers %v", res.ConfigErr, res.Weakenings, res.Triggers)
	}
	for _, g := range Defaults().Scoring.ExcludePaths {
		if !slices.Contains(res.Policy.Scoring.ExcludePaths, g) {
			t.Errorf("repo exclude_paths drops the default %q", g)
		}
	}
	if len(res.Policy.Scoring.Floors) != 2 {
		t.Errorf("floors = %+v, want the two repo floors", res.Policy.Scoring.Floors)
	}
}
