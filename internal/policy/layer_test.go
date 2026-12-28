package policy

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

func mustParse(t *testing.T, y string) *Policy {
	t.Helper()
	p, err := Parse([]byte(y))
	if err != nil {
		t.Fatalf("Parse: %v\n%s", err, y)
	}
	return p
}

// layered merges a repo policy over the defaults, optionally under an org baseline.
func layered(t *testing.T, org, repo string) (*Policy, []Weakening) {
	t.Helper()
	base := Defaults()
	if org != "" {
		base = Overlay(base, mustParse(t, org))
	}
	return Merge(base, mustParse(t, repo))
}

type direction int

const (
	weaken  direction = iota // repo tries to loosen the field: rejected, reported, base kept
	tighten                  // repo tightens the field: applied, nothing reported
)

// fieldCase exercises one policy field. For weaken cases, paths lists the
// JSON pointers that must be reported; for tighten cases nothing may be.
type fieldCase struct {
	field string // dotted name, matched against the schema by TestEveryFieldHasBothCases
	dir   direction
	name  string
	org   string
	repo  string
	paths []string
	check func(t *testing.T, got *Policy)
	// held marks a weakening that is refused even with no org baseline:
	// only the org can approve where source code goes (ADR 0025).
	held bool
}

func trigger(t *testing.T, p *Policy, id string) *Trigger {
	t.Helper()
	tr := p.Triggers[id]
	if tr == nil {
		t.Fatalf("no rule %s", id)
	}
	return tr
}

func intsEq[T comparable](t *testing.T, what string, got *T, want T) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func fieldCases() []fieldCase {
	const g7 = "G7.security-paths"
	return []fieldCase{
		// match
		{
			field: "match.case_sensitive", dir: weaken, name: "case-sensitive matching skips paths",
			repo: "version: 1\nmatch: {case_sensitive: true}\n", paths: []string{"/match/case_sensitive"},
			check: func(t *testing.T, got *Policy) { intsEq(t, "case_sensitive", got.Match.CaseSensitive, false) },
		},
		{
			field: "match.case_sensitive", dir: tighten, name: "case-insensitive over a case-sensitive baseline",
			org:   "version: 1\nmatch: {case_sensitive: true}\n",
			repo:  "version: 1\nmatch: {case_sensitive: false}\n",
			check: func(t *testing.T, got *Policy) { intsEq(t, "case_sensitive", got.Match.CaseSensitive, false) },
		},

		// limits: lower is stricter, because an oversize diff gets human review
		{
			field: "limits.max_file_bytes", dir: weaken, name: "higher file cap",
			repo: "version: 1\nlimits: {max_file_bytes: 2097152}\n", paths: []string{"/limits/max_file_bytes"},
			check: func(t *testing.T, got *Policy) { intsEq(t, "max_file_bytes", got.Limits.MaxFileBytes, 1048576) },
		},
		{
			field: "limits.max_file_bytes", dir: tighten, name: "lower file cap",
			repo:  "version: 1\nlimits: {max_file_bytes: 1024}\n",
			check: func(t *testing.T, got *Policy) { intsEq(t, "max_file_bytes", got.Limits.MaxFileBytes, 1024) },
		},
		{
			field: "limits.max_changed_files", dir: weaken, name: "higher file count cap",
			repo: "version: 1\nlimits: {max_changed_files: 301}\n", paths: []string{"/limits/max_changed_files"},
			check: func(t *testing.T, got *Policy) { intsEq(t, "max_changed_files", got.Limits.MaxChangedFiles, 300) },
		},
		{
			field: "limits.max_changed_files", dir: tighten, name: "lower file count cap",
			repo:  "version: 1\nlimits: {max_changed_files: 50}\n",
			check: func(t *testing.T, got *Policy) { intsEq(t, "max_changed_files", got.Limits.MaxChangedFiles, 50) },
		},
		{
			field: "limits.max_changed_lines", dir: weaken, name: "higher line cap",
			repo: "version: 1\nlimits: {max_changed_lines: 9000}\n", paths: []string{"/limits/max_changed_lines"},
			check: func(t *testing.T, got *Policy) { intsEq(t, "max_changed_lines", got.Limits.MaxChangedLines, 5000) },
		},
		{
			field: "limits.max_changed_lines", dir: tighten, name: "lower line cap",
			repo:  "version: 1\nlimits: {max_changed_lines: 100}\n",
			check: func(t *testing.T, got *Policy) { intsEq(t, "max_changed_lines", got.Limits.MaxChangedLines, 100) },
		},

		// triggers
		{
			field: "triggers.enabled", dir: weaken, name: "disable a baseline rule",
			repo: "version: 1\ntriggers:\n  G1.ci-workflows: {enabled: false}\n", paths: []string{"/triggers/G1.ci-workflows/enabled"},
			check: func(t *testing.T, got *Policy) {
				if !trigger(t, got, "G1.ci-workflows").IsEnabled() {
					t.Error("rule is disabled")
				}
			},
		},
		{
			field: "triggers.enabled", dir: tighten, name: "enable a rule the org turned off",
			org:  "version: 1\ntriggers:\n  G9.suppressions: {enabled: false}\n",
			repo: "version: 1\ntriggers:\n  G9.suppressions: {enabled: true}\n",
			check: func(t *testing.T, got *Policy) {
				if !trigger(t, got, "G9.suppressions").IsEnabled() {
					t.Error("rule is still disabled")
				}
			},
		},
		{
			field: "triggers.paths", dir: weaken, name: "drop baseline paths",
			repo: "version: 1\ntriggers:\n  " + g7 + ": {paths: [\"**/auth/**\"]}\n", paths: []string{"/triggers/" + g7 + "/paths"},
			check: func(t *testing.T, got *Policy) {
				if !slices.Equal(trigger(t, got, g7).Paths, Defaults().Triggers[g7].Paths) {
					t.Errorf("paths = %v", trigger(t, got, g7).Paths)
				}
			},
		},
		{
			field: "triggers.paths", dir: tighten, name: "baseline paths plus more",
			repo: "version: 1\ntriggers:\n  " + g7 + ": {paths: [\"**/auth/**\", \"**/authn/**\", \"**/authz/**\", \"**/security/**\", \"**/crypto/**\", \"**/session*/**\", \"**/middleware/*auth*\", \"services/billing/**\"]}\n",
			check: func(t *testing.T, got *Policy) {
				if !slices.Contains(trigger(t, got, g7).Paths, "services/billing/**") {
					t.Errorf("paths = %v", trigger(t, got, g7).Paths)
				}
			},
		},
		{
			field: "triggers.add_paths", dir: tighten, name: "extend a baseline rule",
			repo: "version: 1\ntriggers:\n  " + g7 + ": {add_paths: [\"services/billing/**\"]}\n",
			check: func(t *testing.T, got *Policy) {
				tr := trigger(t, got, g7)
				base := Defaults().Triggers[g7].Paths
				if !slices.Contains(tr.Paths, "services/billing/**") || len(tr.Paths) != len(base)+1 || len(tr.AddPaths) != 0 {
					t.Errorf("paths = %v, add_paths = %v", tr.Paths, tr.AddPaths)
				}
			},
		},
		{
			field: "triggers.reviewers", dir: weaken, name: "drop a required reviewer",
			repo: "version: 1\ntriggers:\n  " + g7 + ": {reviewers: [payments]}\n", paths: []string{"/triggers/" + g7 + "/reviewers"},
			check: func(t *testing.T, got *Policy) {
				if !slices.Contains(trigger(t, got, g7).Reviewers, "security") {
					t.Errorf("reviewers = %v", trigger(t, got, g7).Reviewers)
				}
			},
		},
		{
			field: "triggers.reviewers", dir: tighten, name: "add a reviewer",
			repo: "version: 1\ntriggers:\n  " + g7 + ": {reviewers: [security, payments]}\n",
			check: func(t *testing.T, got *Policy) {
				if r := trigger(t, got, g7).Reviewers; !slices.Equal(r, []string{"security", "payments"}) {
					t.Errorf("reviewers = %v", r)
				}
			},
		},
		{
			field: "triggers.risk", dir: weaken, name: "lower a risk floor",
			repo: "version: 1\ntriggers:\n  G3.lint-config: {risk: low}\n", paths: []string{"/triggers/G3.lint-config/risk"},
			check: func(t *testing.T, got *Policy) {
				if r := trigger(t, got, "G3.lint-config").Risk; r != RiskMedium {
					t.Errorf("risk = %s", r)
				}
			},
		},
		{
			field: "triggers.risk", dir: tighten, name: "raise a risk floor",
			repo: "version: 1\ntriggers:\n  G3.lint-config: {risk: high}\n",
			check: func(t *testing.T, got *Policy) {
				if r := trigger(t, got, "G3.lint-config").Risk; r != RiskHigh {
					t.Errorf("risk = %s", r)
				}
			},
		},
		{
			field: "triggers.comment_only", dir: weaken, name: "let comment-only edits fire below a rule the org keeps at full",
			org:  "version: 1\ntriggers:\n  G3.lint-config: {comment_only: full}\n",
			repo: "version: 1\ntriggers:\n  G3.lint-config: {comment_only: reduced}\n", paths: []string{"/triggers/G3.lint-config/comment_only"},
			check: func(t *testing.T, got *Policy) {
				if !trigger(t, got, "G3.lint-config").KeepsFullRisk() {
					t.Error("comment_only went back to reduced")
				}
			},
		},
		{
			field: "triggers.comment_only", dir: tighten, name: "keep a rule's full risk for comment-only edits",
			repo: "version: 1\ntriggers:\n  G3.lint-config: {comment_only: full}\n  G4.hook-managers: {comment_only: reduced}\n",
			check: func(t *testing.T, got *Policy) {
				if !trigger(t, got, "G3.lint-config").KeepsFullRisk() || trigger(t, got, "G4.hook-managers").KeepsFullRisk() {
					t.Error("comment_only not applied as written")
				}
			},
		},
		{
			field: "comment_only.risk", dir: weaken, name: "lower the comment-only risk",
			org:  "version: 1\ncomment_only: {risk: medium}\n",
			repo: "version: 1\ncomment_only: {risk: low}\n", paths: []string{"/comment_only/risk"},
			check: func(t *testing.T, got *Policy) {
				if r := got.CommentOnly.Risk; r != RiskMedium {
					t.Errorf("comment_only.risk = %s", r)
				}
			},
		},
		{
			field: "comment_only.risk", dir: tighten, name: "raise the comment-only risk",
			repo: "version: 1\ncomment_only: {risk: medium}\n",
			check: func(t *testing.T, got *Policy) {
				if r := got.CommentOnly.Risk; r != RiskMedium {
					t.Errorf("comment_only.risk = %s", r)
				}
			},
		},
		{
			field: "scoring.repo_skip_tests", dir: weaken, name: "let repos skip tests where the org forbids it",
			org:  "version: 1\nscoring: {repo_skip_tests: false}\n",
			repo: "version: 1\nscoring: {repo_skip_tests: true}\n", paths: []string{"/scoring/repo_skip_tests"},
			check: func(t *testing.T, got *Policy) {
				if r := got.Scoring.RepoSkipTests; r == nil || *r {
					t.Errorf("repo_skip_tests = %v, want false", r)
				}
			},
		},
		{
			field: "scoring.repo_skip_tests", dir: tighten, name: "forbid skipping tests in floors",
			repo: "version: 1\nscoring: {repo_skip_tests: false}\n",
			check: func(t *testing.T, got *Policy) {
				if r := got.Scoring.RepoSkipTests; r == nil || *r {
					t.Errorf("repo_skip_tests = %v, want false", r)
				}
			},
		},
		{
			field: "triggers.description", dir: tighten, name: "description cannot change a baseline rule",
			repo: "version: 1\ntriggers:\n  G1.ci-workflows: {description: \"nothing to see\"}\n",
			check: func(t *testing.T, got *Policy) {
				if d := trigger(t, got, "G1.ci-workflows").Description; d != Defaults().Triggers["G1.ci-workflows"].Description {
					t.Errorf("description = %q", d)
				}
			},
		},
		{
			field: "triggers.new", dir: tighten, name: "add a repo rule",
			repo: "version: 1\ntriggers:\n  repo.flags: {paths: [\"config/flags/**\"], reviewers: [platform], risk: high}\n",
			check: func(t *testing.T, got *Policy) {
				tr := trigger(t, got, "repo.flags")
				if !slices.Equal(tr.Paths, []string{"config/flags/**"}) || tr.Risk != RiskHigh {
					t.Errorf("rule = %+v", tr)
				}
			},
		},

		// scoring.thresholds: lower is stricter
		{
			field: "scoring.thresholds.medium", dir: weaken, name: "higher medium threshold",
			repo: "version: 1\nscoring:\n  thresholds: {medium: 30, high: 40}\n", paths: []string{"/scoring/thresholds/medium"},
			check: func(t *testing.T, got *Policy) {
				intsEq(t, "medium", &got.Scoring.Thresholds.Medium, 20)
				intsEq(t, "high", &got.Scoring.Thresholds.High, 40)
			},
		},
		{
			field: "scoring.thresholds.medium", dir: tighten, name: "lower medium threshold",
			repo:  "version: 1\nscoring:\n  thresholds: {medium: 10, high: 50}\n",
			check: func(t *testing.T, got *Policy) { intsEq(t, "medium", &got.Scoring.Thresholds.Medium, 10) },
		},
		{
			field: "scoring.thresholds.high", dir: weaken, name: "higher high threshold",
			repo: "version: 1\nscoring:\n  thresholds: {medium: 10, high: 80}\n", paths: []string{"/scoring/thresholds/high"},
			check: func(t *testing.T, got *Policy) {
				intsEq(t, "medium", &got.Scoring.Thresholds.Medium, 10)
				intsEq(t, "high", &got.Scoring.Thresholds.High, 50)
			},
		},
		{
			field: "scoring.thresholds.high", dir: tighten, name: "lower high threshold",
			repo:  "version: 1\nscoring:\n  thresholds: {medium: 20, high: 30}\n",
			check: func(t *testing.T, got *Policy) { intsEq(t, "high", &got.Scoring.Thresholds.High, 30) },
		},

		// scoring.factors: more points for the same value is stricter
		{
			field: "scoring.factors.size", dir: weaken, name: "fewer points for big diffs",
			repo: "version: 1\nscoring:\n  factors:\n    size:\n      - {points: 0}\n", paths: []string{"/scoring/factors/size"},
			check: func(t *testing.T, got *Policy) {
				if !reflect.DeepEqual(got.Scoring.Factors.Size, Defaults().Scoring.Factors.Size) {
					t.Errorf("size = %+v", got.Scoring.Factors.Size)
				}
			},
		},
		{
			field: "scoring.factors.size", dir: tighten, name: "different breakpoints that never score lower",
			repo: "version: 1\nscoring:\n  factors:\n    size:\n      - {up_to: 10, points: 0}\n      - {points: 40}\n",
			check: func(t *testing.T, got *Policy) {
				if b := got.Scoring.Factors.Size; len(b) != 2 || b.Points(11) != 40 {
					t.Errorf("size = %+v", b)
				}
			},
		},
		{
			field: "scoring.factors.files", dir: weaken, name: "fewer points for many files",
			repo: "version: 1\nscoring:\n  factors:\n    files:\n      - {up_to: 10, points: 0}\n      - {up_to: 30, points: 5}\n      - {up_to: 100, points: 15}\n      - {points: 20}\n", paths: []string{"/scoring/factors/files"},
			check: func(t *testing.T, got *Policy) {
				if got.Scoring.Factors.Files.Points(1000) != 25 {
					t.Errorf("files = %+v", got.Scoring.Factors.Files)
				}
			},
		},
		{
			field: "scoring.factors.files", dir: tighten, name: "more points for many files",
			repo: "version: 1\nscoring:\n  factors:\n    files:\n      - {up_to: 10, points: 5}\n      - {points: 30}\n",
			check: func(t *testing.T, got *Policy) {
				if got.Scoring.Factors.Files.Points(1000) != 30 {
					t.Errorf("files = %+v", got.Scoring.Factors.Files)
				}
			},
		},
		{
			field: "scoring.factors.diffusion", dir: weaken, name: "fewer points for wide diffs",
			repo: "version: 1\nscoring:\n  factors:\n    diffusion:\n      - {points: 0}\n", paths: []string{"/scoring/factors/diffusion"},
			check: func(t *testing.T, got *Policy) {
				if got.Scoring.Factors.Diffusion.Points(50) != 25 {
					t.Errorf("diffusion = %+v", got.Scoring.Factors.Diffusion)
				}
			},
		},
		{
			field: "scoring.factors.diffusion", dir: tighten, name: "more points for wide diffs",
			repo: "version: 1\nscoring:\n  factors:\n    diffusion:\n      - {up_to: 2, points: 1}\n      - {points: 40}\n",
			check: func(t *testing.T, got *Policy) {
				if got.Scoring.Factors.Diffusion.Points(50) != 40 {
					t.Errorf("diffusion = %+v", got.Scoring.Factors.Diffusion)
				}
			},
		},
		{
			field: "scoring.factors.complexity_delta", dir: weaken, name: "fewer points for complexity",
			repo: "version: 1\nscoring:\n  factors:\n    complexity_delta:\n      - {points: 0}\n", paths: []string{"/scoring/factors/complexity_delta"},
			check: func(t *testing.T, got *Policy) {
				if got.Scoring.Factors.ComplexityDelta.Points(50) != 25 {
					t.Errorf("complexity_delta = %+v", got.Scoring.Factors.ComplexityDelta)
				}
			},
		},
		{
			field: "scoring.factors.complexity_delta", dir: tighten, name: "more points for complexity",
			repo: "version: 1\nscoring:\n  factors:\n    complexity_delta:\n      - {up_to: 5, points: 0}\n      - {points: 30}\n",
			check: func(t *testing.T, got *Policy) {
				if got.Scoring.Factors.ComplexityDelta.Points(6) != 30 {
					t.Errorf("complexity_delta = %+v", got.Scoring.Factors.ComplexityDelta)
				}
			},
		},
		{
			field: "scoring.factors.test_signal", dir: weaken, name: "fewer points for untested changes",
			repo: "version: 1\nscoring:\n  factors:\n    test_signal:\n      - {points: 0}\n", paths: []string{"/scoring/factors/test_signal"},
			check: func(t *testing.T, got *Policy) {
				if got.Scoring.Factors.TestSignal.Points(500) != 15 {
					t.Errorf("test_signal = %+v", got.Scoring.Factors.TestSignal)
				}
			},
		},
		{
			field: "scoring.factors.test_signal", dir: tighten, name: "more points for untested changes",
			repo: "version: 1\nscoring:\n  factors:\n    test_signal:\n      - {up_to: 20, points: 0}\n      - {points: 20}\n",
			check: func(t *testing.T, got *Policy) {
				if got.Scoring.Factors.TestSignal.Points(21) != 20 {
					t.Errorf("test_signal = %+v", got.Scoring.Factors.TestSignal)
				}
			},
		},

		// scoring.floors: additive only, so a repo cannot weaken them
		{
			field: "scoring.floors", dir: tighten, name: "floors add to the baseline's",
			org:  "version: 1\nscoring:\n  floors:\n    - {paths: [\"infra/**\"], risk: high}\n",
			repo: "version: 1\nscoring:\n  floors:\n    - {paths: [\"db/migrations/**\"], risk: medium}\n",
			check: func(t *testing.T, got *Policy) {
				if len(got.Scoring.Floors) != 2 || got.Scoring.Floors[0].Paths[0] != "infra/**" || got.Scoring.Floors[1].Paths[0] != "db/migrations/**" {
					t.Errorf("floors = %+v", got.Scoring.Floors)
				}
			},
		},

		// scoring.exclude_paths: excluding more paths from scoring is looser
		{
			field: "scoring.exclude_paths", dir: weaken, name: "exclude more paths",
			repo: "version: 1\nscoring:\n  exclude_paths: [\"**/vendor/**\", \"src/**\"]\n", paths: []string{"/scoring/exclude_paths"},
			check: func(t *testing.T, got *Policy) {
				if slices.Contains(got.Scoring.ExcludePaths, "src/**") || !slices.Equal(got.Scoring.ExcludePaths, Defaults().Scoring.ExcludePaths) {
					t.Errorf("exclude_paths = %v", got.Scoring.ExcludePaths)
				}
			},
		},
		{
			field: "scoring.exclude_paths", dir: tighten, name: "list only baseline paths, keeping the rest",
			repo: "version: 1\nscoring:\n  exclude_paths: [\"**/vendor/**\"]\n",
			check: func(t *testing.T, got *Policy) {
				if !slices.Equal(got.Scoring.ExcludePaths, Defaults().Scoring.ExcludePaths) {
					t.Errorf("exclude_paths = %v", got.Scoring.ExcludePaths)
				}
			},
		},
		{
			field: "scoring.exclude_limits.max_excluded_percent", dir: weaken, name: "raise the default share", held: true,
			repo: "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 90}}\n", paths: []string{"/scoring/exclude_limits/max_excluded_percent"},
			check: func(t *testing.T, got *Policy) {
				intsEq(t, "max_excluded_percent", got.Scoring.ExcludeLimits.MaxExcludedPercent, 50)
			},
		},
		{
			field: "scoring.exclude_limits.max_excluded_percent", dir: tighten, name: "lower the share",
			repo: "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 10}}\n",
			check: func(t *testing.T, got *Policy) {
				intsEq(t, "max_excluded_percent", got.Scoring.ExcludeLimits.MaxExcludedPercent, 10)
			},
		},
		{
			field: "scoring.exclude_limits.max_repo_patterns", dir: weaken, name: "raise the org cap",
			org:  "version: 1\nscoring: {exclude_limits: {max_repo_patterns: 1}}\n",
			repo: "version: 1\nscoring: {exclude_limits: {max_repo_patterns: 5}}\n", paths: []string{"/scoring/exclude_limits/max_repo_patterns"},
			check: func(t *testing.T, got *Policy) {
				intsEq(t, "max_repo_patterns", got.Scoring.ExcludeLimits.MaxRepoPatterns, 1)
			},
		},
		{
			field: "scoring.exclude_limits.max_repo_patterns", dir: tighten, name: "set a cap the defaults lack",
			repo: "version: 1\nscoring: {exclude_limits: {max_repo_patterns: 0}}\n",
			check: func(t *testing.T, got *Policy) {
				intsEq(t, "max_repo_patterns", got.Scoring.ExcludeLimits.MaxRepoPatterns, 0)
			},
		},

		// ai
		{
			field: "ai.enabled", dir: weaken, name: "disable a required AI",
			org:  "version: 1\nai: {enabled: true, required: true, provider: anthropic}\n",
			repo: "version: 1\nai: {enabled: false}\n", paths: []string{"/ai/enabled"},
			check: func(t *testing.T, got *Policy) {
				if !got.AI.IsEnabled() {
					t.Error("AI was disabled")
				}
			},
		},
		{
			field: "ai.enabled", dir: tighten, name: "enable the AI the org configured",
			org:  "version: 1\nai: {provider: anthropic, model: m}\n",
			repo: "version: 1\nai: {enabled: true}\n",
			check: func(t *testing.T, got *Policy) {
				if !got.AI.IsEnabled() {
					t.Error("AI was not enabled")
				}
			},
		},
		{
			field: "ai.enabled", dir: weaken, name: "enable the AI with no provider approved", held: true,
			repo: "version: 1\nai: {enabled: true}\n", paths: []string{"/ai/enabled"},
			check: func(t *testing.T, got *Policy) {
				if got.AI.IsEnabled() {
					t.Error("AI was enabled with no org provider")
				}
			},
		},
		{
			field: "ai.required", dir: weaken, name: "unset required",
			org:  "version: 1\nai: {enabled: true, required: true}\n",
			repo: "version: 1\nai: {required: false}\n", paths: []string{"/ai/required"},
			check: func(t *testing.T, got *Policy) {
				if !got.AI.IsRequired() {
					t.Error("AI is no longer required")
				}
			},
		},
		{
			field: "ai.required", dir: tighten, name: "require the AI",
			org:  "version: 1\nai: {provider: bedrock, model: m}\n",
			repo: "version: 1\nai: {enabled: true, required: true}\n",
			check: func(t *testing.T, got *Policy) {
				if !got.AI.IsRequired() || !got.AI.IsEnabled() {
					t.Error("AI is not required and on")
				}
			},
		},
		{
			field: "ai.provider", dir: weaken, name: "switch to a provider the org does not allow",
			org:  "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap, mid]}, {provider: anthropic, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://llm.corp.example\"]}]}\n",
			repo: "version: 1\nai: {provider: vertex, model: big}\n", paths: []string{"/ai/model", "/ai/provider"},
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "bedrock", "cheap", "") },
		},
		{
			field: "ai.provider", dir: weaken, name: "switch provider without a model it allows",
			org:  "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap, mid]}, {provider: anthropic, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://llm.corp.example\"]}]}\n",
			repo: "version: 1\nai: {provider: anthropic}\n", paths: []string{"/ai/provider"},
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "bedrock", "cheap", "") },
		},
		{
			field: "ai.provider", dir: weaken, name: "choose a provider with no org approval", held: true,
			repo: "version: 1\nai: {provider: anthropic, model: m}\n", paths: []string{"/ai/model", "/ai/provider"},
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "", "", "") },
		},
		{
			field: "ai.provider", dir: tighten, name: "switch to an allowed provider and model",
			org:   "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap, mid]}, {provider: anthropic, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://llm.corp.example\"]}]}\n",
			repo:  "version: 1\nai: {provider: anthropic, model: big}\n",
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "anthropic", "big", "") },
		},
		{
			field: "ai.provider", dir: tighten, name: "pick from the allow list when the org sets no default",
			org:  "version: 1\nai: {allowed: [{provider: vertex, models: [m]}]}\n",
			repo: "version: 1\nai: {enabled: true, provider: vertex, model: m}\n",
			check: func(t *testing.T, got *Policy) {
				wantChoice(t, got, "vertex", "m", "")
				if !got.AI.IsEnabled() {
					t.Error("AI is off")
				}
			},
		},
		{
			field: "ai.model", dir: weaken, name: "a model the org does not allow",
			org:  "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap, mid]}, {provider: anthropic, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://llm.corp.example\"]}]}\n",
			repo: "version: 1\nai: {model: big}\n", paths: []string{"/ai/model"},
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "bedrock", "cheap", "") },
		},
		{
			field: "ai.model", dir: weaken, name: "choose a model with no org approval", held: true,
			repo: "version: 1\nai: {model: some-model}\n", paths: []string{"/ai/model"},
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "", "", "") },
		},
		{
			field: "ai.model", dir: tighten, name: "another model the org allows",
			org:   "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap, mid]}, {provider: anthropic, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://llm.corp.example\"]}]}\n",
			repo:  "version: 1\nai: {model: mid}\n",
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "bedrock", "mid", "") },
		},
		{
			field: "ai.endpoint", dir: weaken, name: "send code to another endpoint",
			org:  "version: 1\nai: {provider: openai-compatible, model: local, endpoint: \"https://llm.corp.example\"}\n",
			repo: "version: 1\nai: {endpoint: \"https://elsewhere.example\"}\n", paths: []string{"/ai/endpoint"},
			check: func(t *testing.T, got *Policy) {
				wantChoice(t, got, "openai-compatible", "local", "https://llm.corp.example")
			},
		},
		{
			field: "ai.endpoint", dir: weaken, name: "an endpoint that only starts like an allowed one",
			org:   "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap, mid]}, {provider: anthropic, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://llm.corp.example\"]}]}\n",
			repo:  "version: 1\nai: {provider: openai-compatible, model: local, endpoint: \"https://llm.corp.example.attacker.com\"}\n",
			paths: []string{"/ai/endpoint", "/ai/model", "/ai/provider"},
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "bedrock", "cheap", "") },
		},
		{
			field: "ai.endpoint", dir: weaken, name: "choose an endpoint with no org approval", held: true,
			repo: "version: 1\nai: {endpoint: \"https://llm.example\"}\n", paths: []string{"/ai/endpoint"},
			check: func(t *testing.T, got *Policy) { wantChoice(t, got, "", "", "") },
		},
		{
			field: "ai.endpoint", dir: tighten, name: "same endpoint as the org",
			org:  "version: 1\nai: {provider: openai-compatible, model: local, endpoint: \"https://llm.corp.example\"}\n",
			repo: "version: 1\nai: {endpoint: \"https://llm.corp.example\"}\n",
			check: func(t *testing.T, got *Policy) {
				wantChoice(t, got, "openai-compatible", "local", "https://llm.corp.example")
			},
		},
		{
			field: "ai.endpoint", dir: tighten, name: "switch to an allowed endpoint",
			org:  "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap, mid]}, {provider: anthropic, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://llm.corp.example\"]}]}\n",
			repo: "version: 1\nai: {provider: openai-compatible, model: local, endpoint: \"https://llm.corp.example\"}\n",
			check: func(t *testing.T, got *Policy) {
				wantChoice(t, got, "openai-compatible", "local", "https://llm.corp.example")
			},
		},
		{
			field: "ai.allowed", dir: weaken, name: "widen the org's allow list",
			org:  "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap]}]}\n",
			repo: "version: 1\nai: {allowed: [{provider: bedrock, models: [cheap, big]}, {provider: vertex, models: [m]}]}\n", paths: []string{"/ai/allowed"},
			check: func(t *testing.T, got *Policy) {
				if len(got.AI.Allowed) != 1 || !slices.Equal(got.AI.Allowed[0].Models, []string{"cheap"}) {
					t.Errorf("allowed = %+v", got.AI.Allowed)
				}
			},
		},
		{
			field: "ai.allowed", dir: weaken, name: "approve suppliers with no org baseline", held: true,
			repo: "version: 1\nai: {allowed: [{provider: anthropic, models: [m]}]}\n", paths: []string{"/ai/allowed"},
			check: func(t *testing.T, got *Policy) {
				if got.AI.Allowed != nil {
					t.Errorf("allowed = %+v, want none", got.AI.Allowed)
				}
			},
		},
		{
			field: "ai.allowed", dir: tighten, name: "narrow the org's allow list",
			org:  "version: 1\nai: {provider: bedrock, model: cheap, allowed: [{provider: bedrock, models: [cheap, mid]}, {provider: anthropic, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://llm.corp.example\"]}]}\n",
			repo: "version: 1\nai: {allowed: [{provider: anthropic, models: [cheap]}]}\n",
			check: func(t *testing.T, got *Policy) {
				want := []Supplier{{Provider: "anthropic", Models: []string{"cheap"}}}
				if !reflect.DeepEqual(got.AI.Allowed, want) {
					t.Errorf("allowed = %+v, want %+v", got.AI.Allowed, want)
				}
			},
		},
		{
			field: "ai.max_input_tokens", dir: weaken, name: "raise the input cap",
			org:  "version: 1\nai: {enabled: true, max_input_tokens: 50000}\n",
			repo: "version: 1\nai: {max_input_tokens: 90000}\n", paths: []string{"/ai/max_input_tokens"},
			check: func(t *testing.T, got *Policy) { intsEq(t, "max_input_tokens", &got.AI.MaxInputTokens, 50000) },
		},
		{
			field: "ai.max_input_tokens", dir: tighten, name: "lower the input cap",
			org:   "version: 1\nai: {enabled: true, max_input_tokens: 50000}\n",
			repo:  "version: 1\nai: {max_input_tokens: 20000}\n",
			check: func(t *testing.T, got *Policy) { intsEq(t, "max_input_tokens", &got.AI.MaxInputTokens, 20000) },
		},
		{
			field: "ai.timeout_seconds", dir: weaken, name: "raise the timeout",
			org:  "version: 1\nai: {enabled: true, timeout_seconds: 60}\n",
			repo: "version: 1\nai: {timeout_seconds: 600}\n", paths: []string{"/ai/timeout_seconds"},
			check: func(t *testing.T, got *Policy) { intsEq(t, "timeout_seconds", &got.AI.TimeoutSeconds, 60) },
		},
		{
			field: "waivers", dir: weaken, name: "waive a rule the org sets",
			org:  "version: 1\ntriggers: {G1.ci-workflows: {risk: high}}\n",
			repo: "version: 1\nwaivers: [{id: W-1, rule: G1.ci-workflows, paths: [a], justification: j, owner: o, expires: 2027-01-31}]\n", paths: []string{"/waivers/W-1"},
			check: func(t *testing.T, got *Policy) {
				if got.Waivers != nil {
					t.Errorf("waivers = %+v, want none", got.Waivers)
				}
			},
		},
		{
			field: "waivers", dir: tighten, name: "an org waiver stands when the repo repeats it",
			org:  "version: 1\nwaivers: [{id: W-1, rule: G1.ci-workflows, paths: [a], justification: j, owner: o, expires: 2027-01-31}]\n",
			repo: "version: 1\nwaivers: [{id: W-1, rule: G1.ci-workflows, paths: [a], justification: j, owner: o, expires: 2027-01-31}]\n",
			check: func(t *testing.T, got *Policy) {
				if len(got.Waivers) != 1 {
					t.Errorf("waivers = %+v, want the org's once", got.Waivers)
				}
			},
		},
		{
			field: "ai.timeout_seconds", dir: tighten, name: "lower the timeout",
			org:   "version: 1\nai: {enabled: true, timeout_seconds: 60}\n",
			repo:  "version: 1\nai: {timeout_seconds: 30}\n",
			check: func(t *testing.T, got *Policy) { intsEq(t, "timeout_seconds", &got.AI.TimeoutSeconds, 30) },
		},
	}
}

// For every field: weakening is rejected and reported, tightening is applied
// and not reported (issue #21 acceptance criterion).
func TestMergeEveryField(t *testing.T) {
	for _, tc := range fieldCases() {
		label := map[direction]string{weaken: "weaken", tighten: "tighten"}[tc.dir]
		t.Run(tc.field+"/"+label+"/"+tc.name, func(t *testing.T) {
			got, ws := layered(t, tc.org, tc.repo)
			var paths []string
			for _, w := range ws {
				paths = append(paths, w.Path)
				if w.Message == "" {
					t.Errorf("weakening at %s has no message", w.Path)
				}
			}
			sort.Strings(paths)
			want := slices.Clone(tc.paths)
			sort.Strings(want)
			if !slices.Equal(paths, want) {
				t.Errorf("weakenings at %v, want %v", paths, want)
			}
			tc.check(t, got)
		})
	}
}

// Every policy field in the schema has a weakening and a tightening case, or
// is listed here as unable to do one of them.
func TestEveryFieldHasBothCases(t *testing.T) {
	var s map[string]any
	if err := json.Unmarshal(SchemaJSON(), &s); err != nil {
		t.Fatal(err)
	}
	fields := map[string]bool{}
	var walk func(prefix string, node map[string]any)
	walk = func(prefix string, node map[string]any) {
		props, _ := node["properties"].(map[string]any)
		for name, raw := range props {
			if prefix == "" && (name == "version" || name == "extends") {
				continue
			}
			child := raw.(map[string]any)
			path := name
			if prefix != "" {
				path = prefix + "." + name
			}
			switch {
			case name == "triggers":
				def := s["$defs"].(map[string]any)["trigger"].(map[string]any)
				walk(path, def)
				fields[path+".new"] = true
			case name == "factors":
				walk(path, child)
			case child["properties"] != nil:
				walk(path, child)
			default:
				fields[path] = true
			}
		}
	}
	walk("", s)

	// Additive-only or inherited fields cannot be weakened.
	noWeakening := map[string]bool{
		"scoring.floors":       true,
		"triggers.add_paths":   true,
		"triggers.description": true,
		"triggers.new":         true,
	}
	have := map[string]map[direction]bool{}
	for _, tc := range fieldCases() {
		if have[tc.field] == nil {
			have[tc.field] = map[direction]bool{}
		}
		have[tc.field][tc.dir] = true
		if !fields[tc.field] {
			t.Errorf("case for %s, which is not a schema field", tc.field)
		}
	}
	for f := range fields {
		if !have[f][tighten] {
			t.Errorf("%s has no tightening case", f)
		}
		if !have[f][weaken] && !noWeakening[f] {
			t.Errorf("%s has no weakening case", f)
		}
	}
}

func TestMergeLeavesInputsAlone(t *testing.T) {
	base := Defaults()
	repo := mustParse(t, `
version: 1
limits: {max_changed_lines: 10}
triggers:
  G7.security-paths: {add_paths: ["a/**"], reviewers: [security, payments], risk: high}
  repo.x: {paths: ["x/**"]}
scoring:
  thresholds: {medium: 5, high: 10}
  exclude_paths: ["**/vendor/**"]
ai: {enabled: true, provider: anthropic}
`)
	Merge(base, repo)
	if !reflect.DeepEqual(base, Defaults()) {
		t.Error("Merge changed the base policy")
	}
	merged, _ := Merge(base, repo)
	merged.Triggers["G1.ci-workflows"].Paths[0] = "mutated"
	merged.Scoring.Factors.Size[0].Points = 99
	if !reflect.DeepEqual(base, Defaults()) {
		t.Error("the merged policy shares memory with the base")
	}
}

func TestMergeEmptyRepoChangesNothing(t *testing.T) {
	got, ws := Merge(Defaults(), mustParse(t, "version: 1\n"))
	if len(ws) != 0 {
		t.Errorf("weakenings = %+v", ws)
	}
	if !reflect.DeepEqual(got, Defaults()) {
		t.Error("an empty repo policy changed the baseline")
	}
}

// A repo that weakens one field and tightens another gets the tightening and
// a report for the weakening.
func TestMergeMixed(t *testing.T) {
	got, ws := layered(t, "", `
version: 1
limits: {max_changed_lines: 100, max_changed_files: 1000}
triggers:
  G3.lint-config: {risk: low, reviewers: [platform, lint-owners]}
`)
	intsEq(t, "max_changed_lines", got.Limits.MaxChangedLines, 100)
	intsEq(t, "max_changed_files", got.Limits.MaxChangedFiles, 300)
	tr := trigger(t, got, "G3.lint-config")
	if tr.Risk != RiskMedium || !slices.Equal(tr.Reviewers, []string{"platform", "lint-owners"}) {
		t.Errorf("rule = %+v", tr)
	}
	if len(ws) != 2 {
		t.Errorf("weakenings = %+v", ws)
	}
	for _, w := range ws {
		if strings.HasPrefix(w.Path, "/triggers/") && w.Rule != "G3.lint-config" {
			t.Errorf("Rule = %q for %s", w.Rule, w.Path)
		}
	}
}

func TestOverlayLetsOrgReplaceBaselineValues(t *testing.T) {
	org := mustParse(t, `
version: 1
limits: {max_changed_lines: 9000}
triggers:
  G1.ci-workflows: {reviewers: [acme/platform-eng], add_paths: ["ci/**"]}
  G9.suppressions: {enabled: false}
  org.pci: {paths: ["pci/**"], reviewers: [acme/pci], risk: high}
scoring:
  thresholds: {medium: 25, high: 60}
  exclude_paths: ["**/vendor/**"]
ai: {enabled: true, required: true, provider: bedrock}
`)
	got := Overlay(Defaults(), org)
	intsEq(t, "max_changed_lines", got.Limits.MaxChangedLines, 9000)
	g1 := trigger(t, got, "G1.ci-workflows")
	if !slices.Equal(g1.Reviewers, []string{"acme/platform-eng"}) || !slices.Contains(g1.Paths, "ci/**") || !slices.Contains(g1.Paths, ".github/workflows/**") || len(g1.AddPaths) != 0 {
		t.Errorf("G1 = %+v", g1)
	}
	if trigger(t, got, "G9.suppressions").IsEnabled() {
		t.Error("org could not disable a default rule")
	}
	if trigger(t, got, "org.pci").Risk != RiskHigh {
		t.Error("org rule missing")
	}
	intsEq(t, "medium", &got.Scoring.Thresholds.Medium, 25)
	if !slices.Equal(got.Scoring.ExcludePaths, []string{"**/vendor/**"}) {
		t.Errorf("exclude_paths = %v", got.Scoring.ExcludePaths)
	}
	if !got.AI.IsEnabled() || !got.AI.IsRequired() || got.AI.Provider != "bedrock" {
		t.Errorf("ai = %+v", got.AI)
	}
	// Untouched fields keep the defaults.
	if !reflect.DeepEqual(got.Scoring.Factors, Defaults().Scoring.Factors) {
		t.Error("factors changed")
	}
}

func TestResolve(t *testing.T) {
	t.Run("no org and no repo policy is the defaults", func(t *testing.T) {
		res, err := Resolve(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(res.Policy, Defaults()) || len(res.Triggers) != 0 || len(res.Weakenings) != 0 {
			t.Errorf("res = %+v", res)
		}
	})

	t.Run("a tightening repo policy fires nothing", func(t *testing.T) {
		res, err := Resolve(nil, []byte("version: 1\nlimits: {max_changed_lines: 10}\n"))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Triggers) != 0 {
			t.Errorf("triggers = %v", res.Triggers)
		}
		intsEq(t, "max_changed_lines", res.Policy.Limits.MaxChangedLines, 10)
	})

	t.Run("a repo policy loosening the defaults applies and reports it", func(t *testing.T) {
		res, err := Resolve(nil, []byte("version: 1\ntriggers:\n  G1.ci-workflows: {enabled: false}\n"))
		if err != nil {
			t.Fatal(err)
		}
		want := []Weakening{{Rule: "G1.ci-workflows", Path: "/triggers/G1.ci-workflows/enabled", Message: "disables a baseline rule", Applied: true}}
		if len(res.Triggers) != 0 || !reflect.DeepEqual(res.Weakenings, want) {
			t.Errorf("res = %+v", res)
		}
		if trigger(t, res.Policy, "G1.ci-workflows").IsEnabled() {
			t.Error("rule is still enabled")
		}
	})

	t.Run("a repo policy loosening the org baseline fires policy-weakening-attempt and keeps the baseline", func(t *testing.T) {
		org := []byte("version: 1\ntriggers:\n  G1.ci-workflows: {enabled: true}\n")
		res, err := Resolve(org, []byte("version: 1\ntriggers:\n  G1.ci-workflows: {enabled: false}\n"))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Triggers, []string{TriggerPolicyWeakeningAttempt}) || len(res.Weakenings) != 1 || res.Weakenings[0].Applied {
			t.Errorf("res = %+v", res)
		}
		if !trigger(t, res.Policy, "G1.ci-workflows").IsEnabled() {
			t.Error("rule was disabled")
		}
	})

	t.Run("an org baseline locks only the fields it sets", func(t *testing.T) {
		org := []byte("version: 1\ntriggers:\n  G7.security-paths: {add_paths: [\"billing/**\"]}\n")
		repo := []byte("version: 1\ntriggers:\n  G7.security-paths: {paths: [\"**/auth/**\"]}\n  G3.lint-config: {risk: low}\n")
		res, err := Resolve(org, repo)
		if err != nil {
			t.Fatal(err)
		}
		applied := map[string]bool{}
		for _, w := range res.Weakenings {
			applied[w.Path] = w.Applied
		}
		want := map[string]bool{"/triggers/G7.security-paths/paths": false, "/triggers/G3.lint-config/risk": true}
		if !reflect.DeepEqual(applied, want) || !slices.Equal(res.Triggers, []string{TriggerPolicyWeakeningAttempt}) {
			t.Errorf("weakenings %+v, triggers %v", res.Weakenings, res.Triggers)
		}
		if !slices.Contains(trigger(t, res.Policy, "G7.security-paths").Paths, "billing/**") {
			t.Error("org paths were dropped")
		}
		if trigger(t, res.Policy, "G3.lint-config").Risk != RiskLow {
			t.Error("the repo could not lower a default risk")
		}
	})

	t.Run("a repo can't disable a rule the org configures", func(t *testing.T) {
		org := []byte("version: 1\ntriggers:\n  G7.security-paths: {add_paths: [\"billing/**\"]}\n")
		repo := []byte("version: 1\ntriggers:\n  G7.security-paths: {enabled: false}\n")
		res, err := Resolve(org, repo)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Weakenings) != 1 || res.Weakenings[0].Path != "/triggers/G7.security-paths/enabled" || res.Weakenings[0].Applied {
			t.Errorf("weakenings %+v", res.Weakenings)
		}
		if !slices.Equal(res.Triggers, []string{TriggerPolicyWeakeningAttempt}) {
			t.Errorf("triggers %v", res.Triggers)
		}
		if !trigger(t, res.Policy, "G7.security-paths").IsEnabled() {
			t.Error("the repo disabled an org-configured rule")
		}
	})

	t.Run("an invalid repo policy falls back to the baseline and fires config-invalid", func(t *testing.T) {
		org := "version: 1\nlimits: {max_changed_lines: 9000}\n"
		for name, repo := range map[string]string{
			"unknown key":         "version: 1\nbogus: 1\n",
			"unsupported version": "version: 2\n",
			"not yaml":            "version: [\n",
			"empty":               "",
		} {
			t.Run(name, func(t *testing.T) {
				res, err := Resolve([]byte(org), []byte(repo))
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(res.Triggers, []string{TriggerConfigInvalid}) || res.ConfigErr == nil {
					t.Errorf("res = %+v", res)
				}
				intsEq(t, "max_changed_lines", res.Policy.Limits.MaxChangedLines, 9000)
				if len(res.Weakenings) != 0 {
					t.Errorf("weakenings = %+v", res.Weakenings)
				}
			})
		}
	})

	t.Run("an absent repo policy is not config-invalid", func(t *testing.T) {
		res, err := Resolve([]byte("version: 1\n"), nil)
		if err != nil || len(res.Triggers) != 0 {
			t.Errorf("res = %+v, err = %v", res, err)
		}
	})

	t.Run("an invalid org baseline is an error, not a fallback", func(t *testing.T) {
		if _, err := Resolve([]byte("version: 1\nbogus: 1\n"), nil); err == nil || !strings.Contains(err.Error(), "org baseline") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("an org rule without paths is rejected", func(t *testing.T) {
		if _, err := Resolve([]byte("version: 1\ntriggers:\n  org.x: {reviewers: [a]}\n"), nil); err == nil {
			t.Error("a path-less org rule must be rejected")
		}
	})
}

// Every weakening case: with no org baseline the repo's value takes effect,
// exactly as if it were laid over the defaults, and each field is reported as
// applied. With an org baseline that sets the field, it is held (ADR 0010).
func TestResolveEveryWeakening(t *testing.T) {
	for _, tc := range fieldCases() {
		if tc.dir != weaken {
			continue
		}
		t.Run(tc.field+"/"+tc.name, func(t *testing.T) {
			var org []byte
			if tc.org != "" {
				org = []byte(tc.org)
			}
			res, err := Resolve(org, []byte(tc.repo))
			if err != nil {
				t.Fatal(err)
			}
			var paths []string
			applied := tc.org == "" && !tc.held
			for _, w := range res.Weakenings {
				paths = append(paths, w.Path)
				if w.Applied != applied {
					t.Errorf("%s: Applied = %v with org %q", w.Path, w.Applied, tc.org)
				}
			}
			sort.Strings(paths)
			want := slices.Clone(tc.paths)
			sort.Strings(want)
			if !slices.Equal(paths, want) {
				t.Errorf("weakenings at %v, want %v", paths, want)
			}
			if !applied {
				if !slices.Equal(res.Triggers, []string{TriggerPolicyWeakeningAttempt}) {
					t.Errorf("triggers = %v", res.Triggers)
				}
				tc.check(t, res.Policy)
				return
			}
			if len(res.Triggers) != 0 {
				t.Errorf("triggers = %v", res.Triggers)
			}
			wantP := Overlay(Defaults(), mustParse(t, tc.repo))
			// The org may replace the default exclusions; a repo only adds.
			wantP.Scoring.ExcludePaths = union(Defaults().Scoring.ExcludePaths, mustParse(t, tc.repo).Scoring.ExcludePaths)
			if !reflect.DeepEqual(res.Policy, wantP) {
				t.Errorf("policy differs from the repo laid over the defaults:\n%+v\nwant\n%+v", res.Policy, wantP)
			}
		})
	}
}

func TestSetByCoversEveryReportedPath(t *testing.T) {
	org := mustDecode(t, `
version: 1
match: {case_sensitive: true}
limits: {max_file_bytes: 1, max_changed_files: 1, max_changed_lines: 1}
triggers:
  G1.ci-workflows: {enabled: true, paths: ["a/**"], reviewers: [x], risk: high, comment_only: full}
  G2.gate-governance: {add_paths: ["b/**"]}
comment_only: {risk: medium}
scoring:
  repo_skip_tests: false
  thresholds: {medium: 1, high: 2}
  factors:
    size: [{points: 1}]
    files: [{points: 1}]
    diffusion: [{points: 1}]
    complexity_delta: [{points: 1}]
    test_signal: [{points: 1}]
  exclude_paths: []
  exclude_limits: {max_excluded_percent: 1, max_repo_patterns: 1}
ai: {enabled: true, required: true, provider: bedrock, model: m, endpoint: "https://e.example", max_input_tokens: 1, timeout_seconds: 1, allowed: [{provider: vertex, models: [m]}]}
`)
	locked := setBy(org)
	// TestEveryFieldHasBothCases gives every setting a weakening case, so
	// this fails for a setting whose reported path the org file can't lock.
	for _, tc := range fieldCases() {
		// A waiver is locked by the rule it waives, not by its own path.
		if tc.dir != weaken || tc.field == "waivers" {
			continue
		}
		for _, p := range tc.paths {
			if rest, ok := strings.CutPrefix(p, "/triggers/"); ok {
				_, field, _ := strings.Cut(rest, "/")
				p = "/triggers/G1.ci-workflows/" + field
			}
			if !locked(p) {
				t.Errorf("%s/%s: an org that sets everything leaves %s open", tc.field, tc.name, p)
			}
		}
	}
	for _, p := range []string{"/triggers/G2.gate-governance/enabled", "/triggers/G2.gate-governance/paths"} {
		if !locked(p) {
			t.Errorf("add_paths leaves %s open", p)
		}
	}
	only := setBy(mustDecode(t, "version: 1\ntriggers:\n  G3.lint-config: {description: x}\nscoring: {thresholds: {medium: 1, high: 2}}\n"))
	for _, p := range []string{"/triggers/G3.lint-config/enabled", "/triggers/G3.lint-config/paths", "/ai/model", "/scoring/exclude_paths"} {
		if only(p) {
			t.Errorf("%s is locked by an org that doesn't set it", p)
		}
	}
	if !only("/scoring/thresholds/high") {
		t.Error("thresholds set by the org are open")
	}
}

func mustDecode(t *testing.T, s string) map[string]any {
	t.Helper()
	doc, err := decodeYAML([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return doc.(map[string]any)
}

// wantChoice fails unless got's provider, model and endpoint are as given.
func wantChoice(t *testing.T, got *Policy, provider, model, endpoint string) {
	t.Helper()
	if got.AI.Provider != provider || got.AI.Model != model || got.AI.Endpoint != endpoint {
		t.Errorf("ai = %q, %q, %q; want %q, %q, %q", got.AI.Provider, got.AI.Model, got.AI.Endpoint, provider, model, endpoint)
	}
}
