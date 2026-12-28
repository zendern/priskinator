package report

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

// fullVerdict has every section a report can show.
func fullVerdict() verdict.Verdict {
	return verdict.Verdict{
		Inputs: verdict.Inputs{
			ToolVersion:  "1.2.3",
			Base:         strings.Repeat("a", 40),
			Head:         strings.Repeat("b", 40),
			PolicySHA256: strings.Repeat("c", 64),
			// The org and repo files' hashes.
			OrgPolicySHA256:  strings.Repeat("d", 64),
			RepoPolicySHA256: strings.Repeat("e", 64),
		},
		Risk:              policy.RiskMedium,
		HumanReview:       "required",
		Triggers:          []string{"G7.security-paths"},
		RuleRisks:         map[string]policy.Risk{"G7.security-paths": policy.RiskMedium},
		RequiredReviewers: []string{"security"},
		Descriptions:      map[string]string{"G7.security-paths": "Security *paths*"},
		Reasons: []verdict.Reason{
			{Rule: "G7.security-paths", File: "auth/login.go", Detail: `matches "auth/**"`},
			{Rule: "score.size", Detail: "60 added and 0 removed lines in 1 file"},
		},
		NotEvaluated: []string{"G7.security-content", "G9.test-skips"},
		Evaluation:   verdict.EvaluationDegraded,
		Error:        "AI assessment unavailable",
		Score: &scoring.Result{
			Points: 5, Tier: policy.RiskLow, Risk: policy.RiskMedium,
			Thresholds: &policy.Thresholds{Medium: 20, High: 50},
			Factors: []scoring.Factor{
				{Name: "size", Measured: true, Value: 60, Points: 5, Band: "51-200", Detail: "60 lines"},
				{Name: "complexity_delta", Detail: "not measured"},
			},
			Floors:   []scoring.FloorHit{{Description: "auth code", Risk: policy.RiskMedium, Paths: []string{"auth/login.go"}}},
			Excluded: []string{"go.sum"},
			Notes:    []string{"a note"},
		},
	}
}

func TestMarkdownCoversEverySection(t *testing.T) {
	golden(t, "markdown-all.md", MarkdownText(fullVerdict()))
}

// A comment keeps the card and the guide of the version that wrote it.
func TestMarkdownLinksToItsVersion(t *testing.T) {
	sha := strings.Repeat("0a", 20)
	for version, ref := range map[string]string{
		"v0.1.0":             "v0.1.0",
		"v12.34.56-rc.78":    "v12.34.56-rc.78",
		sha:                  sha,
		"":                   "main",
		"dev":                "main",
		"0.1.0":              "main",
		"v0.1.0-3-g87365f4":  "main",
		"v0.1.0-dirty":       "main",
		"v0.1.0-rc.1-dirty":  "main",
		sha + "0":            "main",
		"x" + sha:            "main",
		"v0.1.0/../../other": "main",
	} {
		v := fullVerdict()
		v.Inputs.ToolVersion = version
		got := MarkdownText(v)
		for link, want := range map[string]int{
			"https://raw.githubusercontent.com/zendern/priskinator/" + ref + "/assets/verdict/v2/medium-low-1-review-": 2,
			"https://github.com/zendern/priskinator/blob/" + ref + "/docs/verdict.md":                                  1,
		} {
			if n := strings.Count(got, link); n != want {
				t.Errorf("version %q: %d links to %s, want %d", version, n, link, want)
			}
		}
	}
}

func TestMarkdownEvaluationError(t *testing.T) {
	golden(t, "markdown-error.md", MarkdownText(withEmptyLists(verdict.Failed(errors.New("git failed")))))
}

func TestMarkdownHeading(t *testing.T) {
	ok := MarkdownText(verdict.Verdict{Risk: policy.RiskLow, HumanReview: "not required", Evaluation: verdict.EvaluationOK, Score: &scoring.Result{Points: 1, Thresholds: &policy.Thresholds{Medium: 20, High: 50}}})
	if !strings.HasPrefix(ok, "<picture>") || !strings.Contains(ok, "**Reviewers:** none\n") {
		t.Errorf("ok verdict = %q", ok)
	}
	failed := MarkdownText(verdict.Verdict{Risk: policy.RiskHigh, HumanReview: "required", Evaluation: verdict.EvaluationError})
	if !strings.HasPrefix(failed, "### ⚠️ high risk · human review required\n") {
		t.Errorf("failed verdict = %q", failed)
	}
}

func TestCode(t *testing.T) {
	for in, want := range map[string]string{
		"a.go":          "` a.go `",
		"a`b":           "`` a`b ``",
		"a``b`c":        "``` a``b`c ```",
		"x|y":           "` x\\|y `",
		"line\nbreak":   "` line break `",
		"cr\r\nlf":      "` cr lf `",
		"`":             "`` ` ``",
		"no ` run ``  ": "``` no ` run ``   ```",
	} {
		if got := code(in); got != want {
			t.Errorf("code(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTextEscapesMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		"plain words":                "plain words",
		`matches "src/**"`:           `matches "src/\*\*"`,
		"hi @octocat":                "hi &#64;octocat",
		"[link](http://x)":           `\[link\](http://x)`,
		"<img src=x>":                "&lt;img src=x&gt;",
		"a & b":                      "a &amp; b",
		"_e_ `c` #h ~s~ !b | \\":     `\_e\_ \` + "`c\\`" + ` \#h \~s\~ \!b \| \\`,
		"two\nlines\rand\r\nwindows": "two lines and windows",
	} {
		if got := text(in); got != want {
			t.Errorf("text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCodesNone(t *testing.T) {
	if got := codes(nil); got != "none" {
		t.Errorf("codes(nil) = %q, want none", got)
	}
	if got := codes([]string{"a", "b"}); got != "` a `, ` b `" {
		t.Errorf("codes = %q", got)
	}
}

func TestMarkdownScoreWithoutThresholds(t *testing.T) {
	got := MarkdownText(verdict.Verdict{Risk: policy.RiskHigh, Evaluation: verdict.EvaluationOK, Score: &scoring.Result{Points: 7, Risk: policy.RiskHigh}})
	if !strings.Contains(got, "**Score:** 7, which sets the level\n") {
		t.Errorf("markdown = %q", got)
	}
}

func TestMarkdownNamesWhatRaisedTheRisk(t *testing.T) {
	th := &policy.Thresholds{Medium: 20, High: 50}
	for _, c := range []struct {
		points int
		by     map[string]policy.Risk
		want   string
	}{
		{5, map[string]policy.Risk{"G6.build-scripts": "medium", "G4.hook-managers": "medium", "G9.suppressions": "low"}, "5, which alone is low; raised to medium by ` G4.hook-managers `, ` G6.build-scripts `"},
		{5, map[string]policy.Risk{"G6.build-scripts": "medium", "floor": "medium"}, "5, which alone is low; raised to medium by ` G6.build-scripts `, a policy rule"},
		{5, nil, "5, which alone is low; raised to medium by a rule"},
		// The score is medium by itself, so no rule raised it.
		{20, map[string]policy.Risk{"G6.build-scripts": "medium"}, "20, which sets the level"},
	} {
		got := MarkdownText(verdict.Verdict{Risk: policy.RiskMedium, RuleRisks: c.by, Evaluation: verdict.EvaluationOK, Score: &scoring.Result{Points: c.points, Thresholds: th}})
		if !strings.Contains(got, "**Score:** "+c.want+"\n") {
			t.Errorf("%d points, rule risks %v: markdown = %q, want %q", c.points, c.by, got, c.want)
		}
	}
}

func TestCardName(t *testing.T) {
	th := &policy.Thresholds{Medium: 20, High: 50}
	for _, c := range []struct {
		risk   policy.Risk
		points int
		want   string
	}{
		{policy.RiskLow, 0, "low-low-0-review"},
		{policy.RiskLow, 4, "low-low-1-review"},
		{policy.RiskLow, 19, "low-low-4-review"},
		{policy.RiskMedium, 20, "medium-medium-0-review"},
		{policy.RiskMedium, 26, "medium-medium-1-review"},
		{policy.RiskMedium, 49, "medium-medium-4-review"},
		{policy.RiskHigh, 50, "high-high-0-review"},
		{policy.RiskHigh, 500, "high-high-4-review"},
		{policy.RiskHigh, 5, "high-low-1-review"},
	} {
		if got, _ := cardName(c.risk, &scoring.Result{Points: c.points, Thresholds: th}, true); got != c.want {
			t.Errorf("cardName(%s, %d) = %s, want %s", c.risk, c.points, got, c.want)
		}
	}
	if _, ok := cardName(policy.RiskHigh, nil, false); ok {
		t.Error("no score: got a card")
	}
	if _, ok := cardName(policy.RiskLow, &scoring.Result{Points: 3}, true); ok {
		t.Error("no thresholds: got a card")
	}
	if got, _ := cardName(policy.RiskLow, &scoring.Result{Points: 3, Thresholds: &policy.Thresholds{}}, true); got != "low-low-4-review" {
		t.Errorf("zero thresholds: %s", got)
	}
	if got, _ := cardName(policy.RiskHigh, &scoring.Result{Points: 3, Thresholds: &policy.Thresholds{}}, false); got != "high-high-0-noreview" {
		t.Errorf("zero thresholds, high risk: %s", got)
	}
}

// Every card the renderer can name must exist, or the comment shows a broken
// image: scripts/verdict-cards.go and cardName have to agree.
func TestCardFilesExist(t *testing.T) {
	th := &policy.Thresholds{Medium: 20, High: 50}
	for _, risk := range []policy.Risk{policy.RiskLow, policy.RiskMedium, policy.RiskHigh} {
		var names []string
		for _, review := range []bool{true, false} {
			for points := 0; points <= 100; points++ {
				name, _ := cardName(risk, &scoring.Result{Points: points, Thresholds: th}, review)
				names = append(names, name)
			}
		}
		for _, name := range names {
			for _, theme := range []string{"light", "dark"} {
				if _, err := os.Stat("../../assets/verdict/v2/" + name + "-" + theme + ".svg"); err != nil {
					t.Error(err)
				}
			}
		}
	}
}

func TestMarkdownCard(t *testing.T) {
	sc := &scoring.Result{Points: 60, Thresholds: &policy.Thresholds{Medium: 20, High: 50}}
	for _, c := range []struct {
		v    verdict.Verdict
		want bool
	}{
		{verdict.Verdict{Risk: policy.RiskHigh, HumanReview: verdict.HumanReviewRequired, Evaluation: verdict.EvaluationOK, Score: sc}, true},
		{verdict.Verdict{Risk: policy.RiskHigh, Evaluation: verdict.EvaluationOK}, false},
		{verdict.Verdict{Risk: policy.RiskHigh, Evaluation: verdict.EvaluationError, Score: sc}, false},
		{verdict.Verdict{Risk: "unknown", Evaluation: verdict.EvaluationOK, Score: sc}, false},
	} {
		got := strings.Contains(MarkdownText(c.v), "<picture>")
		if got != c.want {
			t.Errorf("risk %q evaluation %q: card shown = %v, want %v", c.v.Risk, c.v.Evaluation, got, c.want)
		}
	}
}

func TestMarkdownFloorReason(t *testing.T) {
	got := MarkdownText(verdict.Verdict{Risk: policy.RiskMedium, Evaluation: verdict.EvaluationOK, Reasons: []verdict.Reason{{Rule: "floor", File: "a.go", Detail: "medium floor: core code"}}})
	if !strings.Contains(got, "| policy rule | medium | ` a.go ` | core code |\n") {
		t.Errorf("markdown = %q", got)
	}
}

func TestMarkdownFloorTextOnlyForFloors(t *testing.T) {
	got := MarkdownText(verdict.Verdict{Risk: policy.RiskMedium, RuleRisks: map[string]policy.Risk{"G1.ci": policy.RiskHigh}, Evaluation: verdict.EvaluationOK, Reasons: []verdict.Reason{
		{Rule: "G1.ci", File: "a.yml", Detail: "a floor: b"},
		{Rule: "floor", File: "b.go", Detail: "no separator"},
	}})
	for _, want := range []string{"| ` G1.ci ` | high | ` a.yml ` | a floor: b |\n", "| ` floor ` |  | ` b.go ` | no separator |\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("markdown = %q, want %q", got, want)
		}
	}
}

func TestMarkdownNoExclusionsSection(t *testing.T) {
	got := MarkdownText(verdict.Verdict{Risk: policy.RiskLow, Evaluation: verdict.EvaluationOK, Score: &scoring.Result{Points: 1}})
	if strings.Contains(got, "Excluded from scoring") {
		t.Errorf("markdown = %q, want no exclusions section", got)
	}
}

func TestMarkdownNotCheckedSection(t *testing.T) {
	if got := MarkdownText(verdict.Verdict{}); strings.Contains(got, "Not checked yet") {
		t.Errorf("MarkdownText() = %q, want no not-checked section when every rule ran", got)
	}
	v := verdict.Verdict{NotEvaluated: []string{"G8.new-dependency"}, Descriptions: map[string]string{"G8.new-dependency": "New *direct* dependency"}}
	if got := MarkdownText(v); !strings.Contains(got, "<summary>Not checked yet (1)</summary>") || !strings.Contains(got, "- ` G8.new-dependency ` New \\*direct\\* dependency\n") {
		t.Errorf("MarkdownText() = %q, want the rule listed with its escaped description", got)
	}
}

func TestTitle(t *testing.T) {
	v := verdict.Verdict{Risk: "medium", HumanReview: verdict.HumanReviewOptional, Evaluation: verdict.EvaluationDegraded}
	if got, want := Title(v), "medium risk, human review optional"; got != want {
		t.Errorf("Title = %q, want %q", got, want)
	}
	if got, want := Title(verdict.Failed(errors.New("x"))), "evaluation failed, human review required"; got != want {
		t.Errorf("Title = %q, want %q", got, want)
	}
}
