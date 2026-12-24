package main

import (
	"fmt"
	"strings"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

// cardRisks are the risk levels that have a rating card.
var cardRisks = map[policy.Risk]bool{policy.RiskLow: true, policy.RiskMedium: true, policy.RiskHigh: true}

// cardsURL is where the rating images live: priskinator's own public repo, so
// every repo's comment can show them without hosting or uploading anything.
// scripts/verdict-cards.go writes them; the version folder keeps old comments
// pointing at the card they were posted with.
const cardsURL = "https://raw.githubusercontent.com/zendern/priskinator/main/assets/verdict/v1/"

// docsURL explains how to read a verdict.
const docsURL = "https://github.com/zendern/priskinator/blob/main/docs/verdict.md"

// markdown renders a verdict as GitHub-flavoured Markdown for a PR comment.
// Paths and details come from the change under review, so every one of them is
// escaped: a crafted file name can't add formatting, links or @mentions.
func markdown(v verdict.Verdict) string {
	var b strings.Builder
	// The card shows the risk level, with alt text for when it doesn't load, so
	// only a failed evaluation or a score with no thresholds, which have no
	// card, gets a heading.
	name, ok := cardName(v.Risk, v.Score, v.HumanReview == verdict.HumanReviewRequired)
	if !ok || !cardRisks[v.Risk] || v.Evaluation == verdict.EvaluationError {
		fmt.Fprintf(&b, "### ⚠️ %s risk · human review %s\n\n", v.Risk, v.HumanReview)
	} else {
		fmt.Fprintf(&b, "<picture><source media=\"(prefers-color-scheme: dark)\" srcset=\"%[1]s%[2]s-dark.svg\"><img src=\"%[1]s%[2]s-light.svg\" alt=\"%[3]s merge risk, human review %[4]s\" height=\"104\"></picture>\n\n", cardsURL, name, v.Risk, v.HumanReview)
	}
	if v.Evaluation != verdict.EvaluationOK {
		fmt.Fprintf(&b, "> [!WARNING]\n> Evaluation %s: %s\n\n", v.Evaluation, text(v.Error))
	}
	fmt.Fprintf(&b, "| Human review | %s |\n|:--|:--|\n", v.HumanReview)
	if sc := v.Score; sc != nil {
		// Floors and triggers are both policy rules to a reader; the rule
		// itself is named under Triggers or in the breakdown.
		setBy := "the score"
		alone := sc.Risk
		if th := sc.Thresholds; th != nil {
			alone = pointsTier(sc.Points, *th)
		}
		if v.Risk != alone {
			setBy = fmt.Sprintf("a policy rule (score: %s)", alone)
		}
		fmt.Fprintf(&b, "| **Set by** | %s |\n| **Score** | %s |\n", setBy, scoreCell(sc))
	}
	fmt.Fprintf(&b, "| **Triggers** | %s |\n| **Reviewers** | %s |\n", rules(v), codes(v.RequiredReviewers))
	if sc := v.Score; sc != nil {
		writeBreakdown(&b, sc)
	}
	// The score table already shows each factor's detail.
	var reasons []verdict.Reason
	for _, r := range v.Reasons {
		if !strings.HasPrefix(r.Rule, "score.") {
			reasons = append(reasons, r)
		}
	}
	if len(reasons) > 0 {
		fmt.Fprintf(&b, "\n<details>\n<summary>Reasons (%d)</summary>\n\n| Rule | File | Detail |\n|---|---|---|\n", len(reasons))
		for _, r := range reasons {
			file := ""
			if r.File != "" {
				file = code(r.File)
			}
			fmt.Fprintf(&b, "| %s | %s | %s |\n", code(r.Rule), file, text(r.Detail))
		}
		b.WriteString("\n</details>\n")
	}
	return b.String()
}

// rules lists the fired rules with what each is for, or "none".
func rules(v verdict.Verdict) string {
	if len(v.Triggers) == 0 {
		return "none"
	}
	out := make([]string, len(v.Triggers))
	for i, id := range v.Triggers {
		out[i] = code(id)
		if d := v.Descriptions[id]; d != "" {
			out[i] += " (" + text(d) + ")"
		}
	}
	return strings.Join(out, ", ")
}

// scoreCell shows the points and, when known, the thresholds they are read
// against.
func scoreCell(s *scoring.Result) string {
	if th := s.Thresholds; th != nil {
		return fmt.Sprintf("%d (medium from %d, high from %d)", s.Points, th.Medium, th.High)
	}
	return fmt.Sprintf("%d", s.Points)
}

// pointsTier is the tier the points alone fall in, before floors.
func pointsTier(points int, th policy.Thresholds) policy.Risk {
	if points >= th.High {
		return policy.RiskHigh
	}
	if points >= th.Medium {
		return policy.RiskMedium
	}
	return policy.RiskLow
}

var rank = map[policy.Risk]int{policy.RiskLow: 0, policy.RiskMedium: 1, policy.RiskHigh: 2}

// cardSteps is how many dot positions each tier of a rating card has.
const cardSteps = 5

// cardName picks the rating card for a verdict, as scripts/verdict-cards.go
// names them: the risk level, then the tier the score falls in and how far
// into it, then whether a human must review. Without a score or thresholds
// there is nothing to place, so there is no card.
func cardName(risk policy.Risk, s *scoring.Result, review bool) (string, bool) {
	r := "noreview"
	if review {
		r = "review"
	}
	if s == nil || s.Thresholds == nil {
		return "", false
	}
	th := *s.Thresholds
	tier := pointsTier(s.Points, th)
	// Policy rules only raise the risk, so the score can't sit above it; a
	// card for that doesn't exist, so show the score at the top of the risk.
	if rank[tier] > rank[risk] {
		return fmt.Sprintf("%s-%s-%d-%s", risk, risk, cardSteps-1, r), true
	}
	// High has no end, so it is read over the same width as medium.
	start, span := th.High, th.High-th.Medium
	if tier == policy.RiskLow {
		start, span = 0, th.Medium
	}
	if tier == policy.RiskMedium {
		start = th.Medium
	}
	step := 0
	if span > 0 {
		step = min((s.Points-start)*cardSteps/span, cardSteps-1)
	}
	return fmt.Sprintf("%s-%s-%d-%s", risk, tier, step, r), true
}

// writeBreakdown puts the detail behind the score in a collapsed section: only
// the factors that added points, then floors, exclusions and notes. The bands
// behind each factor are policy detail that the JSON keeps.
func writeBreakdown(b *strings.Builder, s *scoring.Result) {
	b.WriteString("\n<details>\n<summary>Score breakdown</summary>\n\n")
	table := "\n| Factor | Points | Detail |\n|---|--:|---|\n"
	for _, f := range s.Factors {
		if f.Points > 0 {
			fmt.Fprintf(b, "%s| %s | +%d | %s |\n", table, f.Name, f.Points, text(f.Detail))
			table = ""
		}
	}
	for _, fl := range s.Floors {
		fmt.Fprintf(b, "\nFloor: %s raises the risk to %s for %s\n", text(fl.Description), fl.Risk, codes(fl.Paths))
	}
	if len(s.Excluded) > 0 {
		fmt.Fprintf(b, "\nExcluded from scoring: %s\n", codes(s.Excluded))
	}
	for _, n := range s.Notes {
		fmt.Fprintf(b, "\nNote: %s\n", text(n))
	}
	fmt.Fprintf(b, "\n<sub>Factors that added no points are hidden. [How priskinator scores a PR](%s)</sub>\n\n</details>\n", docsURL)
}

// codes renders a list as inline code spans, or "none".
func codes(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = code(x)
	}
	return strings.Join(out, ", ")
}

// code renders s as an inline code span, fenced with one more backtick than
// the longest run inside it so s can't close the span early. Pipes are escaped
// because GitHub splits table cells on them even inside code.
func code(s string) string {
	s = oneLine(s)
	run, longest := 0, 0
	for _, r := range s {
		run++
		if r != '`' {
			run = 0
		}
		longest = max(longest, run)
	}
	fence := strings.Repeat("`", longest+1)
	return fence + " " + strings.ReplaceAll(s, "|", `\|`) + " " + fence
}

// markdownEscaper backslash-escapes Markdown punctuation, turns HTML
// delimiters into entities, and writes @ as an entity so no mention pings.
var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", `*`, `\*`, `_`, `\_`, `[`, `\[`, `]`, `\]`,
	`#`, `\#`, `|`, `\|`, `~`, `\~`, `!`, `\!`,
	`<`, "&lt;", `>`, "&gt;", `&`, "&amp;", `@`, "&#64;",
)

// text renders s as plain text on one line.
func text(s string) string {
	return markdownEscaper.Replace(oneLine(s))
}

// lineBreaks would end a table row or a code span early.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

func oneLine(s string) string {
	return lineBreaks.Replace(s)
}
