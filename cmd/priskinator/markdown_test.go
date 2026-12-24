package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

func TestMarkdownCoversEverySection(t *testing.T) {
	v := verdict.Verdict{
		Risk:              policy.RiskMedium,
		HumanReview:       "required",
		Triggers:          []string{"G7.security-paths"},
		RequiredReviewers: []string{"security"},
		Descriptions:      map[string]string{"G7.security-paths": "Security *paths*"},
		Reasons: []verdict.Reason{
			{Rule: "G7.security-paths", File: "auth/login.go", Detail: `matches "auth/**"`},
			{Rule: "score.size", Detail: "60 added and 0 removed lines in 1 file"},
		},
		Evaluation: verdict.EvaluationDegraded,
		Error:      "AI assessment unavailable",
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
	golden(t, "markdown-all.md", markdown(v))
}

func TestMarkdownEvaluationError(t *testing.T) {
	golden(t, "markdown-error.md", markdown(withEmptyLists(verdict.Failed(errors.New("git failed")))))
}

func TestMarkdownRiskMarks(t *testing.T) {
	for risk, want := range map[policy.Risk]string{
		policy.RiskLow:    "### 🟢 low risk · human review not required\n",
		policy.RiskMedium: "### 🟡 medium risk · human review not required\n",
		policy.RiskHigh:   "### 🔴 high risk · human review not required\n",
	} {
		got := markdown(verdict.Verdict{Risk: risk, HumanReview: "not required", Evaluation: verdict.EvaluationOK})
		if first := got[:len(want)]; first != want {
			t.Errorf("risk %s heading = %q, want %q", risk, first, want)
		}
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
	got := markdown(verdict.Verdict{Risk: policy.RiskHigh, Evaluation: verdict.EvaluationOK, Score: &scoring.Result{Points: 7, Risk: policy.RiskHigh}})
	if !strings.Contains(got, "| **Score** | 7 |\n") || !strings.Contains(got, "| **Set by** | the score |\n") || strings.Contains(got, "Each square") {
		t.Errorf("markdown = %q", got)
	}
}

func TestMeter(t *testing.T) {
	th := policy.Thresholds{Medium: 20, High: 50}
	for points, want := range map[int]string{
		0:  "⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜",
		1:  "🟩⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜⬜",
		20: "🟩🟩🟩🟩⬜⬜⬜⬜⬜⬜⬜⬜",
		21: "🟩🟩🟩🟩🟨⬜⬜⬜⬜⬜⬜⬜",
		51: "🟩🟩🟩🟩🟨🟨🟨🟨🟨🟨🟥⬜",
		99: "🟩🟩🟩🟩🟨🟨🟨🟨🟨🟨🟥🟥",
	} {
		if got := meter(points, th); got != want {
			t.Errorf("meter(%d) = %s, want %s", points, got, want)
		}
	}
}

func TestMarkdownCard(t *testing.T) {
	for _, c := range []struct {
		v    verdict.Verdict
		want bool
	}{
		{verdict.Verdict{Risk: policy.RiskHigh, Evaluation: verdict.EvaluationOK}, true},
		{verdict.Verdict{Risk: policy.RiskHigh, Evaluation: verdict.EvaluationError}, false},
		{verdict.Verdict{Risk: "unknown", Evaluation: verdict.EvaluationOK}, false},
	} {
		got := strings.Contains(markdown(c.v), cardsURL+string(c.v.Risk)+"-light.svg")
		if got != c.want {
			t.Errorf("risk %q evaluation %q: card shown = %v, want %v", c.v.Risk, c.v.Evaluation, got, c.want)
		}
	}
}
