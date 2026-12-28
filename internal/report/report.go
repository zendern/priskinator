package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/zendern/priskinator/internal/verdict"
)

// Format is an output format for a verdict.
type Format string

const (
	Human    Format = "human"
	JSON     Format = "json"
	Markdown Format = "markdown"
)

// Formats lists every format Write accepts, in the order a usage message
// names them.
var Formats = []Format{Human, JSON, Markdown}

// ParseFormat returns the format named s, and false when there is none.
func ParseFormat(s string) (Format, bool) {
	for _, f := range Formats {
		if string(f) == s {
			return f, true
		}
	}
	return "", false
}

// Write renders v in format f to w. An unknown format is an error, so a
// caller can't print nothing by mistake.
func Write(w io.Writer, f Format, v verdict.Verdict) error {
	v = withEmptyLists(v)
	var out string
	switch f {
	case JSON:
		return writeJSON(w, v)
	case Human:
		out = HumanText(v)
	case Markdown:
		out = MarkdownText(v)
	default:
		return fmt.Errorf("unknown format %q", f)
	}
	_, err := io.WriteString(w, out)
	return err
}

// withEmptyLists replaces nil lists with empty ones, so JSON readers see []
// rather than null.
func withEmptyLists(v verdict.Verdict) verdict.Verdict {
	v.Triggers = orEmpty(v.Triggers)
	v.RequiredReviewers = orEmpty(v.RequiredReviewers)
	v.Reasons = orEmpty(v.Reasons)
	v.NotEvaluated = orEmpty(v.NotEvaluated)
	if v.Score != nil {
		s := *v.Score
		s.Factors = orEmpty(s.Factors)
		s.Floors = orEmpty(s.Floors)
		s.Excluded = orEmpty(s.Excluded)
		s.Notes = orEmpty(s.Notes)
		v.Score = &s
	}
	return v
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// HumanText renders a verdict for a person reading a terminal.
func HumanText(v verdict.Verdict) string {
	var b strings.Builder
	fmt.Fprintf(&b, "risk: %s\nhuman review: %s\nevaluation: %s\n", v.Risk, v.HumanReview, v.Evaluation)
	if v.Error != "" {
		fmt.Fprintf(&b, "error: %s\n", v.Error)
	}
	fmt.Fprintf(&b, "triggers: %s\n", list(v.Triggers))
	fmt.Fprintf(&b, "required reviewers: %s\n", list(v.RequiredReviewers))
	if len(v.NotEvaluated) > 0 {
		fmt.Fprintf(&b, "not checked yet: %s\n", list(v.NotEvaluated))
	}
	if s := v.Score; s != nil {
		fmt.Fprintf(&b, "\nscore: %d points, %s tier, %s risk after floors\n", s.Points, s.Tier, s.Risk)
		for _, f := range s.Factors {
			if !f.Measured {
				fmt.Fprintf(&b, "  %-16s -  %s\n", f.Name, f.Detail)
				continue
			}
			fmt.Fprintf(&b, "  %-16s +%d (%d, band %s)  %s\n", f.Name, f.Points, f.Value, f.Band, f.Detail)
		}
		if len(s.Excluded) > 0 {
			fmt.Fprintf(&b, "  excluded: %s\n", strings.Join(s.Excluded, ", "))
		}
		for _, n := range s.Notes {
			fmt.Fprintf(&b, "  note: %s\n", n)
		}
	}
	if len(v.Reasons) > 0 {
		b.WriteString("\nreasons:\n")
	}
	for _, r := range v.Reasons {
		if r.File == "" {
			fmt.Fprintf(&b, "  %s: %s\n", r.Rule, r.Detail)
			continue
		}
		fmt.Fprintf(&b, "  %s: %s: %s\n", r.Rule, r.File, r.Detail)
	}
	return b.String()
}

func list(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}

// Title sums v up in one line, for a check run or a list.
func Title(v verdict.Verdict) string {
	what := string(v.Risk) + " risk"
	if v.EvaluationFailed() {
		what = "evaluation failed"
	}
	return what + ", human review " + v.HumanReview
}

// ApprovedTitle is Title once v has every approval it needs.
func ApprovedTitle(v verdict.Verdict) string {
	return string(v.Risk) + " risk, approved"
}
