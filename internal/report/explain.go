package report

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

// WriteExplanation writes why v came out as it did: each rule that fired with
// its settings and evidence, what else counted, and the effective policy p. A
// nil p means evaluation failed before the policy was known.
func WriteExplanation(w io.Writer, v verdict.Verdict, p *policy.Policy) error {
	var b strings.Builder
	fmt.Fprintf(&b, "risk: %s\nhuman review: %s\nevaluation: %s\n", v.Risk, v.HumanReview, v.Evaluation)

	fmt.Fprintf(&b, "\nrules that fired: %d\n", len(v.Triggers))
	for _, id := range v.Triggers {
		explainRule(&b, id, v, p)
	}

	var other, waivers []string
	for _, r := range v.Reasons {
		if r.Rule == verdict.RuleWaiver {
			waivers = append(waivers, reasonText(r))
		} else if !slices.Contains(v.Triggers, r.Rule) {
			other = append(other, r.Rule+": "+reasonText(r))
		}
	}
	section(&b, "waivers", waivers)
	section(&b, "floors and score", other)
	section(&b, "not checked yet", v.NotEvaluated)

	if p == nil {
		b.WriteString("\neffective policy: not known, evaluation failed first\n")
	} else {
		text, err := yaml.Marshal(p)
		if err != nil {
			return fmt.Errorf("encode effective policy: %w", err)
		}
		fmt.Fprintf(&b, "\npolicy layers:\n  built-in defaults: priskinator %s\n  org baseline: %s\n  repo policy: %s\n",
			v.Inputs.ToolVersion, layer(v.Inputs.OrgPolicySHA256), layer(v.Inputs.RepoPolicySHA256))
		fmt.Fprintf(&b, "\neffective policy (sha256 %s):\n\n%s", v.Inputs.PolicySHA256, text)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// explainRule writes one fired rule. A trigger priskinator fires itself, such
// as oversize, is not in the policy and has no settings to show.
func explainRule(b *strings.Builder, id string, v verdict.Verdict, p *policy.Policy) {
	fmt.Fprintf(b, "\n  %s\n", id)
	if d := v.Descriptions[id]; d != "" {
		fmt.Fprintf(b, "    %s\n", d)
	}
	if p != nil && p.Triggers[id] != nil {
		t := p.Triggers[id]
		// The verdict counts a rule that sets no risk as high.
		risk := t.Risk
		if risk == "" {
			risk = policy.RiskHigh
		}
		fmt.Fprintf(b, "    risk: %s, reviewers: %s\n", risk, list(t.Reviewers))
	}
	for _, r := range v.Reasons {
		if r.Rule == id {
			fmt.Fprintf(b, "    - %s\n", reasonText(r))
		}
	}
}

func section(b *strings.Builder, title string, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%s:\n", title)
	for _, l := range lines {
		fmt.Fprintf(b, "  - %s\n", l)
	}
}

func reasonText(r verdict.Reason) string {
	if r.File == "" {
		return r.Detail
	}
	return r.File + ": " + r.Detail
}

func layer(hash string) string {
	if hash == "" {
		return "none"
	}
	return "sha256 " + hash
}
