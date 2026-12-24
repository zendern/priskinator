package triggers

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/fixture"
	"github.com/zendern/priskinator/internal/fixture/changes"
	"github.com/zendern/priskinator/internal/fixture/fixturetest"
	"github.com/zendern/priskinator/internal/policy"
)

// TestFixtures checks the positive, negative, and rename fixture for every
// path and G10 rule (ADR 0006, Confirmation).
func TestFixtures(t *testing.T) {
	fixturetest.Run(t, "testdata", func(f fixture.Fixture) (fixture.Result, error) {
		res, err := policy.Resolve(nil, f.PolicyYAML())
		if err != nil {
			return fixture.Result{}, err
		}
		if len(res.Triggers) > 0 {
			return fixture.Result{}, fmt.Errorf("fixture policy fired %v: %w %v", res.Triggers, res.ConfigErr, res.Weakenings)
		}
		var got fixture.Result
		for _, h := range Evaluate(res.Policy, changes.Build(f.Change)) {
			got.Triggers = append(got.Triggers, h.Rule)
			got.Reviewers = append(got.Reviewers, h.Reviewers...)
		}
		return got, nil
	})
}

func ptr[T any](v T) *T { return &v }

func rules(hits []Hit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Rule)
	}
	return out
}

func TestEvaluateReportsRuleSettingsAndFileEvidence(t *testing.T) {
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{
		"G1.ci-workflows": {Paths: []string{".github/workflows/**"}, Reviewers: []string{"platform"}, Risk: policy.RiskHigh},
	}}
	cs := changeset.ChangeSet{Files: []changeset.File{
		{Path: ".github/workflows/ci.yml", Status: changeset.StatusModified},
		{Path: "README.md", Status: changeset.StatusModified},
		{Path: "docs/old.yml", OldPath: ".github/workflows/old.yml", Status: changeset.StatusRenamed},
	}}

	got := Evaluate(p, cs)

	want := []Hit{{
		Rule:      "G1.ci-workflows",
		Risk:      policy.RiskHigh,
		Reviewers: []string{"platform"},
		Files: []Evidence{
			{Path: ".github/workflows/ci.yml", Reason: `matches ".github/workflows/**"`},
			{Path: "docs/old.yml", OldPath: ".github/workflows/old.yml", Reason: `old path matches ".github/workflows/**"`},
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Evaluate =\n%+v\nwant\n%+v", got, want)
	}
}

func TestEvaluateReturnsACopyOfReviewers(t *testing.T) {
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{
		"G1.ci-workflows": {Paths: []string{"ci.yml"}, Reviewers: []string{"platform"}},
	}}
	hits := Evaluate(p, changeset.ChangeSet{Files: []changeset.File{{Path: "ci.yml"}}})
	hits[0].Reviewers[0] = "changed"
	if p.Triggers["G1.ci-workflows"].Reviewers[0] != "platform" {
		t.Error("changing a hit's reviewers changed the policy")
	}
}

func TestEvaluateSortsHitsByRule(t *testing.T) {
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{
		"b.rule": {Paths: []string{"x"}},
		"a.rule": {Paths: []string{"x"}},
		"c.rule": {Paths: []string{"x"}},
	}}
	got := rules(Evaluate(p, changeset.ChangeSet{Files: []changeset.File{{Path: "x"}}}))
	if want := []string{"a.rule", "b.rule", "c.rule"}; !slices.Equal(got, want) {
		t.Errorf("rules = %v, want %v", got, want)
	}
}

func TestEvaluateReportsTheFirstMatchingGlob(t *testing.T) {
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{
		"r": {Paths: []string{"nope/**", "a/**", "**"}},
	}}
	hits := Evaluate(p, changeset.ChangeSet{Files: []changeset.File{{Path: "a/b"}}})
	if got := hits[0].Files[0].Reason; got != `matches "a/**"` {
		t.Errorf("reason = %q", got)
	}
}

func TestEvaluateSkipsDisabledRules(t *testing.T) {
	p := &policy.Policy{
		Limits: policy.Limits{MaxFileBytes: ptr(int64(1))},
		Triggers: map[string]*policy.Trigger{
			"G1.ci-workflows":   {Enabled: ptr(false), Paths: []string{"**"}},
			RuleBinary:          {Enabled: ptr(false)},
			RuleOversizeFile:    {Enabled: ptr(false)},
			RuleWatchedPathMove: {Enabled: ptr(false)},
		},
	}
	cs := changeset.ChangeSet{Files: []changeset.File{{Path: "a", Status: changeset.StatusDeleted, Binary: true, Size: 5}}}
	if got := Evaluate(p, cs); len(got) != 0 {
		t.Errorf("Evaluate = %+v, want no hits", got)
	}
}

func TestEvaluateSkipsShapeRulesMissingFromPolicy(t *testing.T) {
	cs := changeset.ChangeSet{Files: []changeset.File{{Path: "a", Binary: true, LFS: true}}}
	if got := Evaluate(&policy.Policy{}, cs); len(got) != 0 {
		t.Errorf("Evaluate = %+v, want no hits", got)
	}
}

func TestEvaluateMatchesCaseSensitivelyWhenAsked(t *testing.T) {
	p := &policy.Policy{
		Match:    policy.Match{CaseSensitive: ptr(true)},
		Triggers: map[string]*policy.Trigger{"r": {Paths: []string{"Makefile"}}},
	}
	cs := changeset.ChangeSet{Files: []changeset.File{{Path: "makefile"}}}
	if got := Evaluate(p, cs); len(got) != 0 {
		t.Errorf("case-sensitive: Evaluate = %+v, want no hits", got)
	}
	p.Match.CaseSensitive = ptr(false)
	if got := rules(Evaluate(p, cs)); !slices.Equal(got, []string{"r"}) {
		t.Errorf("case-insensitive: rules = %v", got)
	}
	p.Match.CaseSensitive = nil
	if got := rules(Evaluate(p, cs)); !slices.Equal(got, []string{"r"}) {
		t.Errorf("unset: rules = %v", got)
	}
}

func TestEvaluateTreatsABadGlobAsAMatch(t *testing.T) {
	// Policy validation rejects bad globs; if one gets through, fail closed.
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{"r": {Paths: []string{"a/["}}}}
	hits := Evaluate(p, changeset.ChangeSet{Files: []changeset.File{{Path: "a/b"}}})
	if len(hits) != 1 || hits[0].Files[0].Reason != `invalid glob "a/[" counts as a match` {
		t.Errorf("Evaluate = %+v", hits)
	}
}

func TestShapeEvidence(t *testing.T) {
	all := map[string]*policy.Trigger{}
	for _, id := range []string{RuleSubmodule, RuleSymlink, RuleExecutableMode, RuleBinary, RuleLFS, RuleOversizeFile, RuleWatchedPathMove} {
		all[id] = &policy.Trigger{}
	}
	all["G1.ci-workflows"] = &policy.Trigger{Paths: []string{".github/workflows/**"}}
	all["G6.build-scripts"] = &policy.Trigger{Paths: []string{"**/Makefile"}}
	all["G9.suppressions"] = &policy.Trigger{}
	p := &policy.Policy{Limits: policy.Limits{MaxFileBytes: ptr(int64(10))}, Triggers: all}

	tests := []struct {
		name string
		file changeset.File
		rule string
		want string
	}{
		{"submodule", changeset.File{Path: "lib", OldMode: changeset.ModeSubmodule, NewMode: changeset.ModeSubmodule}, RuleSubmodule, "submodule pointer"},
		{"submodule removed", changeset.File{Path: "lib", Status: changeset.StatusDeleted, OldMode: changeset.ModeSubmodule}, RuleSubmodule, "submodule pointer"},
		{"symlink", changeset.File{Path: "l", NewMode: changeset.ModeSymlink, SymlinkTarget: "/etc/passwd"}, RuleSymlink, `symlink to "/etc/passwd"`},
		{"executable", changeset.File{Path: "s", OldMode: changeset.ModeRegular, NewMode: changeset.ModeExecutable}, RuleExecutableMode, "mode 100644 to 100755"},
		{"binary", changeset.File{Path: "b", Binary: true}, RuleBinary, "binary content"},
		{"lfs", changeset.File{Path: "w", LFS: true}, RuleLFS, "Git LFS pointer"},
		{"oversize", changeset.File{Path: "big", Size: 11}, RuleOversizeFile, "11 bytes, over the 10-byte limit"},
		{"deleted", changeset.File{Path: ".github/workflows/ci.yml", Status: changeset.StatusDeleted}, RuleWatchedPathMove, "deleted from G1.ci-workflows"},
		{"moved", changeset.File{Path: "docs/Makefile.txt", OldPath: "Makefile", Status: changeset.StatusRenamed}, RuleWatchedPathMove, "moved from G6.build-scripts"},
		{
			"moved from several",
			changeset.File{Path: "docs/x", OldPath: ".github/workflows/Makefile", Status: changeset.StatusRenamed},
			RuleWatchedPathMove, "moved from G1.ci-workflows, G6.build-scripts",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits := Evaluate(p, changeset.ChangeSet{Files: []changeset.File{tt.file}})
			i := slices.IndexFunc(hits, func(h Hit) bool { return h.Rule == tt.rule })
			if i < 0 {
				t.Fatalf("%s did not fire; got %v", tt.rule, rules(hits))
			}
			if got := hits[i].Files[0].Reason; got != tt.want {
				t.Errorf("reason = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestShapeRulesStayQuietOnPlainFiles(t *testing.T) {
	all := map[string]*policy.Trigger{}
	for _, id := range []string{RuleSubmodule, RuleSymlink, RuleExecutableMode, RuleBinary, RuleLFS, RuleOversizeFile, RuleWatchedPathMove} {
		all[id] = &policy.Trigger{}
	}
	all["G1.ci-workflows"] = &policy.Trigger{Paths: []string{".github/workflows/**"}}
	p := &policy.Policy{Limits: policy.Limits{MaxFileBytes: ptr(int64(10))}, Triggers: all}

	files := []changeset.File{
		{Path: "a.go", OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular, Size: 10},
		{Path: "new.sh", Status: changeset.StatusAdded, NewMode: changeset.ModeExecutable},
		{Path: "old.sh", Status: changeset.StatusModified, OldMode: changeset.ModeExecutable, NewMode: changeset.ModeExecutable},
		{Path: "gone", Status: changeset.StatusDeleted, OldMode: changeset.ModeSymlink},
		{Path: "docs/old.md", Status: changeset.StatusDeleted},
		{Path: "docs/ci.yml", OldPath: ".github/workflows/ci.yml", Status: changeset.StatusCopied},
	}
	for _, f := range files {
		hits := Evaluate(p, changeset.ChangeSet{Files: []changeset.File{f}})
		for _, h := range hits {
			if h.Rule != "G1.ci-workflows" {
				t.Errorf("%s: %s fired: %+v", f.Path, h.Rule, h.Files)
			}
		}
	}
}

func TestOversizeNeedsALimit(t *testing.T) {
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{RuleOversizeFile: {}}}
	cs := changeset.ChangeSet{Files: []changeset.File{{Path: "big", Size: 1 << 40}}}
	if got := Evaluate(p, cs); len(got) != 0 {
		t.Errorf("Evaluate = %+v, want no hits without a limit", got)
	}
}

func TestEvaluateFiresOncePerFileWhenBothPathsMatch(t *testing.T) {
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{"r": {Paths: []string{"ci/**"}}}}
	cs := changeset.ChangeSet{Files: []changeset.File{{Path: "ci/b", OldPath: "ci/a", Status: changeset.StatusRenamed}}}
	hits := Evaluate(p, cs)
	if len(hits) != 1 || len(hits[0].Files) != 1 || hits[0].Files[0].Reason != `matches "ci/**"` {
		t.Errorf("Evaluate = %+v, want one hit with one file on the new path", hits)
	}
}

func TestMoveNamesEveryRuleThatWatchedTheOldPath(t *testing.T) {
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{
		"a.everything":      {Paths: []string{"**"}},
		"b.old":             {Paths: []string{"old/**"}},
		RuleWatchedPathMove: {},
	}}
	cs := changeset.ChangeSet{Files: []changeset.File{{Path: "new/x", OldPath: "old/x", Status: changeset.StatusRenamed}}}
	hits := Evaluate(p, cs)
	i := slices.IndexFunc(hits, func(h Hit) bool { return h.Rule == RuleWatchedPathMove })
	if i < 0 || hits[i].Files[0].Reason != "moved from a.everything, b.old" {
		t.Errorf("Evaluate = %+v, want a move from a.everything and b.old", hits)
	}
}

func TestUnevaluated(t *testing.T) {
	got := Unevaluated(policy.Defaults())
	want := []string{
		"G7.secrets", "G7.security-content",
		"G8.base-image", "G8.install-hooks", "G8.new-dependency",
		"G9.ci-escape-hatches", "G9.suppressions", "G9.test-skips",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Unevaluated(defaults) = %v, want %v", got, want)
	}

	p := policy.Defaults()
	off := false
	p.Triggers["G9.suppressions"].Enabled = &off
	p.Triggers["G8.new-dependency"].Paths = []string{"go.mod"}
	p.Triggers["repo.content-only"] = &policy.Trigger{Risk: policy.RiskHigh}
	got = Unevaluated(p)
	if slices.Contains(got, "G9.suppressions") || slices.Contains(got, "G8.new-dependency") || !slices.Contains(got, "repo.content-only") {
		t.Errorf("Unevaluated = %v, want disabled and path rules left out and a custom rule without paths listed", got)
	}
	for _, id := range shapeRules {
		if p.Triggers[id] == nil {
			t.Errorf("shape rule %s is not in the defaults", id)
		}
		if slices.Contains(got, id) {
			t.Errorf("Unevaluated lists shape rule %s", id)
		}
	}
}

func TestContentHitsRouteFindingsByPolicy(t *testing.T) {
	p := &policy.Policy{Triggers: map[string]*policy.Trigger{
		"G9.suppressions": {Reviewers: []string{"platform"}, Risk: policy.RiskMedium},
		"G9.test-skips":   {Reviewers: []string{"qa"}, Risk: policy.RiskLow},
		"G9.off":          {Enabled: ptr(false), Risk: policy.RiskHigh},
	}}
	findings := []Finding{
		{Rule: "G9.test-skips", Path: "a_test.go", Line: 4, Detail: "t.Skip (go-skip)"},
		{Rule: "G9.suppressions", Path: "b.go", Line: 9, Detail: "nolint (go-nolint)"},
		{Rule: "G9.off", Path: "c.go", Line: 1, Detail: "ignored"},
		{Rule: "G9.suppressions", Path: "a.go", Line: 2, Detail: "nolint (go-nolint)"},
	}
	got := ContentHits(p, findings)
	want := []Hit{
		{Rule: "G9.suppressions", Risk: policy.RiskMedium, Reviewers: []string{"platform"}, Files: []Evidence{
			{Path: "b.go", Reason: "line 9: nolint (go-nolint)"},
			{Path: "a.go", Reason: "line 2: nolint (go-nolint)"},
		}},
		{Rule: "G9.test-skips", Risk: policy.RiskLow, Reviewers: []string{"qa"}, Files: []Evidence{
			{Path: "a_test.go", Reason: "line 4: t.Skip (go-skip)"},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ContentHits =\n%+v\nwant\n%+v", got, want)
	}
	got[0].Reviewers[0] = "changed"
	if p.Triggers["G9.suppressions"].Reviewers[0] != "platform" {
		t.Fatal("ContentHits shares the policy's reviewers slice")
	}
}

func TestContentHitsFailClosedOnAnUnknownRule(t *testing.T) {
	got := ContentHits(&policy.Policy{}, []Finding{{Rule: "X.custom", Path: "a.go", Line: 1, Detail: "d"}})
	want := []Hit{{Rule: "X.custom", Risk: policy.RiskHigh, Files: []Evidence{{Path: "a.go", Reason: "line 1: d"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ContentHits = %+v, want %+v", got, want)
	}
	if got := ContentHits(&policy.Policy{}, nil); len(got) != 0 {
		t.Fatalf("ContentHits(nil) = %+v, want none", got)
	}
}

func TestContentHitsNameRemovedLines(t *testing.T) {
	got := ContentHits(&policy.Policy{}, []Finding{{Rule: "G7.security-content", Path: "a.py", Line: 4, Detail: "auth guard removed (r)", Base: true}})
	if len(got) != 1 || got[0].Files[0].Reason != "removed line 4: auth guard removed (r)" {
		t.Fatalf("ContentHits = %+v, want the removed line named", got)
	}
}

func TestCommentOnlyFilesLowerAPathRule(t *testing.T) {
	p := &policy.Policy{
		CommentOnly: policy.CommentOnly{Risk: policy.RiskLow},
		Triggers: map[string]*policy.Trigger{
			"G2.gate-governance": {Paths: []string{"internal/policy/**"}, Reviewers: []string{"platform"}, Risk: policy.RiskHigh},
			"G3.lint-config":     {Paths: []string{".golangci.yml"}, Risk: policy.RiskMedium, CommentOnly: policy.CommentOnlyFull},
			"G7.security-paths":  {Paths: []string{"**/auth/**"}, Risk: policy.RiskHigh},
			"repo.low":           {Paths: []string{"docs/**"}, Risk: policy.RiskLow},
		},
	}
	p.Triggers["G10.oversize-file"] = &policy.Trigger{Risk: policy.RiskMedium}
	limit := int64(5)
	p.Limits.MaxFileBytes = &limit
	cs := changeset.ChangeSet{Files: []changeset.File{
		{Path: "internal/policy/defaults.yaml", Status: changeset.StatusModified, CommentOnly: true},
		{Path: ".golangci.yml", Status: changeset.StatusModified, CommentOnly: true},
		{Path: "a/auth/x.go", Status: changeset.StatusModified, CommentOnly: true},
		{Path: "a/auth/y.go", Status: changeset.StatusModified},
		{Path: "docs/a.md", Status: changeset.StatusModified, CommentOnly: true, Size: 10},
	}}
	got := map[string]Hit{}
	for _, h := range Evaluate(p, cs) {
		got[h.Rule] = h
	}
	g2 := got["G2.gate-governance"]
	if g2.Risk != policy.RiskLow || !slices.Equal(g2.Reviewers, []string{"platform"}) {
		t.Errorf("G2 = %+v, want low with its reviewers", g2)
	}
	if want := `comment-only change, matches "internal/policy/**"`; g2.Files[0].Reason != want || !g2.Files[0].CommentOnly {
		t.Errorf("G2 evidence = %+v, want reason %q", g2.Files[0], want)
	}
	if r := got["G3.lint-config"].Risk; r != policy.RiskMedium {
		t.Errorf("G3 with comment_only: full = %s, want medium", r)
	}
	if r := got["G7.security-paths"].Risk; r != policy.RiskHigh {
		t.Errorf("G7 matched a code change too = %s, want high", r)
	}
	if r := got["repo.low"].Risk; r != policy.RiskLow {
		t.Errorf("repo.low = %s", r)
	}
	if h := got["G10.oversize-file"]; h.Risk != policy.RiskMedium || h.Files[0].CommentOnly {
		t.Errorf("shape rule = %+v, want its own risk", h)
	}

	p.CommentOnly.Risk = ""
	for _, h := range Evaluate(p, cs) {
		if h.Rule == "G2.gate-governance" && h.Risk != policy.RiskHigh {
			t.Errorf("with no comment_only.risk, G2 = %s, want its own risk", h.Risk)
		}
	}
	p.CommentOnly.Risk = policy.RiskHigh
	for _, h := range Evaluate(p, cs) {
		if h.Rule == "repo.low" && h.Risk != policy.RiskLow {
			t.Errorf("a comment-only risk above the rule's raised it to %s", h.Risk)
		}
	}
	p.CommentOnly.Risk = policy.RiskMedium
	for _, h := range Evaluate(p, cs) {
		if h.Rule == "G2.gate-governance" && h.Risk != policy.RiskMedium {
			t.Errorf("G2 = %s, want the medium comment-only risk", h.Risk)
		}
	}
}

func TestCommentOnlyKeepsARiskItCannotRank(t *testing.T) {
	// A rule with no risk ranks highest, like high: a high comment-only risk
	// is not lower, so the rule keeps its own (empty) risk for the verdict to
	// treat as high.
	p := &policy.Policy{
		CommentOnly: policy.CommentOnly{Risk: policy.RiskHigh},
		Triggers:    map[string]*policy.Trigger{"repo.x": {Paths: []string{"x/**"}}},
	}
	hits := Evaluate(p, changeset.ChangeSet{Files: []changeset.File{{Path: "x/a.go", Status: changeset.StatusModified, CommentOnly: true}}})
	if len(hits) != 1 || hits[0].Risk != "" {
		t.Fatalf("hits = %+v, want the rule's own empty risk", hits)
	}
}

func TestCommentOnlyOldPathReason(t *testing.T) {
	p := &policy.Policy{
		CommentOnly: policy.CommentOnly{Risk: policy.RiskLow},
		Triggers:    map[string]*policy.Trigger{"G2.x": {Paths: []string{"old/**"}, Risk: policy.RiskHigh}},
	}
	hits := Evaluate(p, changeset.ChangeSet{Files: []changeset.File{{Path: "new/a", OldPath: "old/a", Status: changeset.StatusCopied, CommentOnly: true}}})
	if want := `comment-only change, old path matches "old/**"`; len(hits) != 1 || hits[0].Files[0].Reason != want {
		t.Fatalf("hits = %+v, want reason %q", hits, want)
	}
}
