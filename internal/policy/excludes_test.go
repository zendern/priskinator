package policy

import (
	"slices"
	"testing"
)

func TestCatchAll(t *testing.T) {
	for _, g := range []string{"**", "*", "**/*", "*/**", "**/*.*", "*.*", "**/.*", "{,}/**", "**/*.{svg,*}", "[ab]/**", `\a/**`, "src*/**"} {
		if !CatchAll(g) {
			t.Errorf("CatchAll(%q) = false, want a catch-all", g)
		}
	}
	for _, g := range []string{"assets/verdict/**", "**/vendor/**", "**/*.svg", "*.pb.go", "**/*.{png,svg}", "docs/*", "**/.env", "a", "foo*.tar.gz", "{a,b}/**"} {
		if CatchAll(g) {
			t.Errorf("CatchAll(%q) = true, want it accepted", g)
		}
	}
}

// excludeWeakenings returns the weakenings reported at exclude_paths, as
// message and whether each applied.
func excludeWeakenings(ws []Weakening) map[string]bool {
	out := map[string]bool{}
	for _, w := range ws {
		if w.Path == "/scoring/exclude_paths" {
			out[w.Message] = w.Applied
		}
	}
	return out
}

func TestRepoExcludesAreJudgedOneByOne(t *testing.T) {
	tests := []struct {
		name, org, repo string
		want            map[string]bool // message: applied
		kept            []string        // repo patterns in the effective policy
	}{
		{
			name: "each pattern is its own loosening",
			repo: "version: 1\nscoring: {exclude_paths: [\"assets/**\", \"**/vendor/**\", \"docs/*.png\"]}\n",
			want: map[string]bool{"excludes paths the baseline scores: assets/**": true, "excludes paths the baseline scores: docs/*.png": true},
			kept: []string{"assets/**", "docs/*.png"},
		},
		{
			name: "a catch-all is refused and the rest apply",
			repo: "version: 1\nscoring: {exclude_paths: [\"**\", \"assets/**\", \"**/*.*\"]}\n",
			want: map[string]bool{
				"refuses **: it names no directory, file name or extension, so it matches every path":     false,
				"excludes paths the baseline scores: assets/**":                                           true,
				"refuses **/*.*: it names no directory, file name or extension, so it matches every path": false,
			},
			kept: []string{"assets/**"},
		},
		{
			name: "patterns past the org cap are refused",
			org:  "version: 1\nscoring: {exclude_limits: {max_repo_patterns: 1}}\n",
			repo: "version: 1\nscoring: {exclude_paths: [\"**\", \"a/**\", \"b/**\", \"*\"]}\n",
			want: map[string]bool{
				"refuses **: it names no directory, file name or extension, so it matches every path": false,
				"excludes paths the baseline scores: a/**":                                            true,
				"refuses b/**: the baseline caps repo exclude_paths patterns at 1":                    false,
				"refuses *: it names no directory, file name or extension, so it matches every path":  false,
			},
			kept: []string{"a/**"},
		},
		{
			name: "the org can forbid repo exclusions",
			org:  "version: 1\nscoring: {exclude_limits: {max_repo_patterns: 0}}\n",
			repo: "version: 1\nscoring: {exclude_paths: [\"a/**\"]}\n",
			want: map[string]bool{"refuses a/**: the baseline forbids repo exclusions": false},
		},
		{
			name: "a repo's own cap holds its own patterns",
			repo: "version: 1\nscoring: {exclude_limits: {max_repo_patterns: 0}, exclude_paths: [\"a/**\"]}\n",
			want: map[string]bool{"refuses a/**: the baseline forbids repo exclusions": false},
		},
		{
			name: "a refused raise leaves the other limit in force",
			org:  "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 20}}\n",
			repo: "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 90, max_repo_patterns: 0}, exclude_paths: [\"a/**\"]}\n",
			want: map[string]bool{"refuses a/**: the baseline forbids repo exclusions": false},
		},
		{
			name: "an org that sets exclude_paths locks them",
			org:  "version: 1\nscoring: {exclude_paths: [\"gen/**\"]}\n",
			repo: "version: 1\nscoring: {exclude_paths: [\"gen/**\", \"a/**\"]}\n",
			want: map[string]bool{"excludes paths the baseline scores: a/**": false},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var org []byte
			if tt.org != "" {
				org = []byte(tt.org)
			}
			res, err := Resolve(org, []byte(tt.repo))
			if err != nil {
				t.Fatal(err)
			}
			got := excludeWeakenings(res.Weakenings)
			if len(got) != len(tt.want) {
				t.Errorf("exclude weakenings = %v, want %v", got, tt.want)
			}
			for msg, applied := range tt.want {
				if a, ok := got[msg]; !ok || a != applied {
					t.Errorf("weakening %q: applied %v, reported %v; want applied %v", msg, a, ok, applied)
				}
			}
			if !slices.Equal(res.RepoExcludes, tt.kept) {
				t.Errorf("RepoExcludes = %v, want %v", res.RepoExcludes, tt.kept)
			}
			for _, p := range tt.kept {
				if !slices.Contains(res.Policy.Scoring.ExcludePaths, p) {
					t.Errorf("effective exclude_paths lack %s", p)
				}
			}
			refused := slices.ContainsFunc(res.Weakenings, func(w Weakening) bool { return !w.Applied })
			if refused != slices.Contains(res.Triggers, TriggerPolicyWeakeningAttempt) {
				t.Errorf("triggers = %v with refusals %v", res.Triggers, refused)
			}
		})
	}
}

func TestDropExclude(t *testing.T) {
	res, err := Resolve(nil, []byte("version: 1\nscoring: {exclude_paths: [\"a/**\", \"b/**\"]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	res.DropExclude("a/**", "too broad")
	if !slices.Equal(res.RepoExcludes, []string{"b/**"}) || slices.Contains(res.Policy.Scoring.ExcludePaths, "a/**") || !slices.Contains(res.Policy.Scoring.ExcludePaths, "b/**") {
		t.Errorf("after the drop: RepoExcludes %v, exclude_paths %v", res.RepoExcludes, res.Policy.Scoring.ExcludePaths)
	}
	want := map[string]bool{"excludes paths the baseline scores: b/**": true, "refuses a/**: too broad": false}
	if got := excludeWeakenings(res.Weakenings); len(got) != 2 || got["refuses a/**: too broad"] || !got["excludes paths the baseline scores: b/**"] {
		t.Errorf("weakenings = %v, want %v", got, want)
	}
	if !slices.Equal(res.Triggers, []string{TriggerPolicyWeakeningAttempt}) {
		t.Errorf("triggers = %v", res.Triggers)
	}

	res.Refuse(".gitattributes", "ignores a mark")
	if !slices.Equal(res.Triggers, []string{TriggerPolicyWeakeningAttempt}) {
		t.Errorf("a second refusal fired the trigger twice: %v", res.Triggers)
	}
	last := res.Weakenings[len(res.Weakenings)-1]
	if last != (Weakening{Path: ".gitattributes", Message: "ignores a mark"}) {
		t.Errorf("last weakening = %+v", last)
	}
}

func TestExcludeLimitsLayer(t *testing.T) {
	org := mustParse(t, "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 20, max_repo_patterns: 3}}\n")
	got := Overlay(Defaults(), org)
	intsEq(t, "max_excluded_percent", got.Scoring.ExcludeLimits.MaxExcludedPercent, 20)
	intsEq(t, "max_repo_patterns", got.Scoring.ExcludeLimits.MaxRepoPatterns, 3)
	c := clone(got)
	*c.Scoring.ExcludeLimits.MaxExcludedPercent = 99
	*c.Scoring.ExcludeLimits.MaxRepoPatterns = 99
	intsEq(t, "max_excluded_percent after a clone changes", got.Scoring.ExcludeLimits.MaxExcludedPercent, 20)
	intsEq(t, "max_repo_patterns after a clone changes", got.Scoring.ExcludeLimits.MaxRepoPatterns, 3)
	if d := Defaults(); d.Scoring.ExcludeLimits.MaxRepoPatterns != nil {
		t.Errorf("default cap = %v, want none", *d.Scoring.ExcludeLimits.MaxRepoPatterns)
	}
	intsEq(t, "default max_excluded_percent", Defaults().Scoring.ExcludeLimits.MaxExcludedPercent, 50)

	merged, ws := Merge(got, mustParse(t, "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 20, max_repo_patterns: 3}}\n"))
	if len(ws) != 0 {
		t.Errorf("repeating the org's limits reports %+v", ws)
	}
	intsEq(t, "max_excluded_percent kept", merged.Scoring.ExcludeLimits.MaxExcludedPercent, 20)
}
