package report

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/zendern/priskinator/internal/approval"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

// cardRisks are the risk levels that have a rating card.
var cardRisks = map[policy.Risk]bool{policy.RiskLow: true, policy.RiskMedium: true, policy.RiskHigh: true}

// cardsURL is where the rating images live, at the ref sourceRef picks:
// priskinator's own public repo, so every repo's comment can show them without
// hosting or uploading anything. scripts/verdict-cards.go writes them; the
// version folder keeps old comments pointing at the card they were posted with.
const cardsURL = "https://raw.githubusercontent.com/zendern/priskinator/%s/assets/verdict/v2/"

// docsURL explains how to read a verdict, at the ref sourceRef picks.
const docsURL = "https://github.com/zendern/priskinator/blob/%s/docs/verdict.md"

// releasedVersion matches the versions that name a commit GitHub has: a
// release's tag, and the full commit ID the gate's image is built with.
var releasedVersion = regexp.MustCompile(`^(v\d+\.\d+\.\d+(-rc\.\d+)?|[0-9a-f]{40})$`)

// sourceRef is the git ref to link to for a priskinator version, so a comment
// keeps showing what the version that wrote it shipped with. Any other build,
// such as a local one, may not be on GitHub, so it links to main.
func sourceRef(version string) string {
	if releasedVersion.MatchString(version) {
		return version
	}
	return "main"
}

// MarkdownText renders a verdict as GitHub-flavoured Markdown for a PR comment.
// Paths and details come from the change under review, so every one of them is
// escaped: a crafted file name can't add formatting, links or @mentions.
func MarkdownText(v verdict.Verdict) string {
	return markdown(v, "")
}

// GateMarkdown is MarkdownText with the approvals counted so far.
func GateMarkdown(v verdict.Verdict, a approval.Result) string {
	return markdown(v, approvalsText(a))
}

// approvalsText says who approved, and what is still needed.
func approvalsText(a approval.Result) string {
	who := make([]string, len(a.Approvers))
	for i, p := range a.Approvers {
		who[i] = p.Login
	}
	if a.Met {
		return fmt.Sprintf("\n**Approvals:** all done, by %s\n", codes(who))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n**Approvals:** %d of %d", len(who), a.Total)
	if len(who) > 0 {
		fmt.Fprintf(&b, ", by %s", codes(who))
	}
	b.WriteString(". Still needed:\n\n")
	for _, n := range a.Missing {
		fmt.Fprintf(&b, "- %s\n", need(n))
	}
	for _, p := range a.Problems {
		fmt.Fprintf(&b, "- a check that failed: %s\n", text(p))
	}
	return b.String()
}

// need names one missing approval.
func need(n approval.Need) string {
	if n.Team != "" {
		return "a member of team " + code(n.Team)
	}
	if n.More == 1 {
		return "1 more approval"
	}
	if n.More > 0 {
		return fmt.Sprintf("%d more approvals", n.More)
	}
	more := ""
	if rest := len(n.Owned.Paths) - 1; rest > 0 {
		more = fmt.Sprintf(" and %d more", rest)
	}
	return fmt.Sprintf("a code owner of %s%s: %s", codes(n.Owned.Paths[:1]), more, codes(n.Owned.Owners))
}

// markdown renders v with approvals below its reviewers.
func markdown(v verdict.Verdict, approvals string) string {
	var b strings.Builder
	ref := sourceRef(v.Inputs.ToolVersion)
	// The card shows the risk level, with alt text for when it doesn't load, so
	// only a failed evaluation or a score with no thresholds, which have no
	// card, gets a heading.
	name, ok := cardName(v.Risk, v.Score, v.HumanReview == verdict.HumanReviewRequired)
	if !ok || !cardRisks[v.Risk] || v.Evaluation == verdict.EvaluationError {
		fmt.Fprintf(&b, "### ⚠️ %s risk · human review %s\n\n", v.Risk, v.HumanReview)
	} else {
		fmt.Fprintf(&b, "<picture><source media=\"(prefers-color-scheme: dark)\" srcset=\"%[1]s%[2]s-dark.svg\"><img src=\"%[1]s%[2]s-light.svg\" alt=\"%[3]s merge risk, human review %[4]s\" height=\"104\"></picture>\n\n", fmt.Sprintf(cardsURL, ref), name, v.Risk, v.HumanReview)
	}
	if v.Evaluation != verdict.EvaluationOK {
		fmt.Fprintf(&b, "> [!WARNING]\n> Evaluation %s: %s\n\n", v.Evaluation, text(v.Error))
	}
	// Only who must review and which rules fired stay in view; everything
	// else waits in one collapsed section.
	fmt.Fprintf(&b, "**Reviewers:** %s\n%s", codes(v.RequiredReviewers), approvals)
	b.WriteString("\n<details>\n<summary>Details</summary>\n\n")
	if sc := v.Score; sc != nil {
		writeBreakdown(&b, v, sc)
	}
	// The score table already shows each factor's detail.
	var reasons []verdict.Reason
	for _, r := range v.Reasons {
		// The warning above already states the evaluation error.
		if !strings.HasPrefix(r.Rule, "score.") && r.Rule != verdict.TriggerEvaluationError && r.Rule != verdict.TriggerAIUnavailable {
			reasons = append(reasons, r)
		}
	}
	if len(reasons) > 0 {
		b.WriteString("\n| Rule | Risk | File | Detail |\n|---|---|---|---|\n")
		for _, r := range reasons {
			file := ""
			if r.File != "" {
				file = code(r.File)
			}
			rule, risk, detail := rule(v, r.Rule), string(v.RuleRisks[r.Rule]), r.Detail
			// A floor is a policy rule too, and its detail starts with its own
			// risk: "medium floor: auth code".
			if floor, desc, ok := strings.Cut(detail, " floor: "); ok && r.Rule == verdict.RuleFloor {
				rule, risk, detail = "policy rule", floor, desc
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", rule, risk, file, text(detail))
		}
	}
	// Rules with no engine yet are listed so nobody takes them as checked.
	if len(v.NotEvaluated) > 0 {
		fmt.Fprintf(&b, "\n<details>\n<summary>Not checked yet (%d)</summary>\n\n", len(v.NotEvaluated))
		b.WriteString("These rules are on, but priskinator can't check them yet, so a human reviewer should:\n\n")
		for _, id := range v.NotEvaluated {
			fmt.Fprintf(&b, "- %s\n", rule(v, id))
		}
		b.WriteString("\n</details>\n")
	}
	// Exclusions come last: they are the files that didn't count.
	if v.Score != nil && len(v.Score.Excluded) > 0 {
		fmt.Fprintf(&b, "\n<details>\n<summary>Excluded from scoring (%d)</summary>\n\n", len(v.Score.Excluded))
		for _, path := range v.Score.Excluded {
			fmt.Fprintf(&b, "- %s\n", code(path))
		}
		b.WriteString("\n</details>\n")
	}
	fmt.Fprintf(&b, "\n[How priskinator rates a PR](%s)\n\n</details>\n", fmt.Sprintf(docsURL, ref))
	return b.String()
}

// rule names a fired rule with what it is for.
func rule(v verdict.Verdict, id string) string {
	if d := v.Descriptions[id]; d != "" {
		return code(id) + " " + text(d)
	}
	return code(id)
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

// writeBreakdown states the score and which rules set the risk, then lists the
// factors that added points, the policy rules that raised the risk,
// exclusions and notes. The bands behind each factor are policy detail that
// the JSON keeps.
func writeBreakdown(b *strings.Builder, v verdict.Verdict, s *scoring.Result) {
	alone := s.Risk
	if th := s.Thresholds; th != nil {
		alone = pointsTier(s.Points, *th)
	}
	setBy := "which sets the level"
	if v.Risk != alone {
		by := "a rule"
		var ids []string
		for id, risk := range v.RuleRisks {
			if risk == v.Risk {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			slices.Sort(ids)
			// The rule table calls a floor a policy rule too.
			by = strings.ReplaceAll(codes(ids), code(verdict.RuleFloor), "a policy rule")
		}
		setBy = fmt.Sprintf("which alone is %s; raised to %s by %s", alone, v.Risk, by)
	}
	fmt.Fprintf(b, "**Score:** %d, %s\n", s.Points, setBy)
	if th := s.Thresholds; th != nil {
		fmt.Fprintf(b, "\n<sub>Levels: low 0–%d · medium %d–%d · high %d+</sub>\n", th.Medium-1, th.Medium, th.High-1, th.High)
	}
	table := "\n| Factor | Points | Detail |\n|---|--:|---|\n"
	for _, f := range s.Factors {
		if f.Points > 0 {
			fmt.Fprintf(b, "%s| %s | +%d | %s |\n", table, f.Name, f.Points, text(f.Detail))
			table = ""
		}
	}
	for _, n := range s.Notes {
		fmt.Fprintf(b, "\n%s\n", text(n))
	}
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
