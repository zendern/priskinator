package report

import (
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/approval"
	"github.com/zendern/priskinator/internal/codeowners"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

func TestGateMarkdownShowsTheApprovals(t *testing.T) {
	ana := []approval.Approver{{Login: "ana"}}
	for name, tc := range map[string]struct {
		result approval.Result
		want   string
	}{
		"met": {approval.Result{Met: true, Total: 1, Approvers: ana}, "**Approvals:** all done, by ` ana `\n"},
		"nobody": {
			approval.Result{Total: 2, Missing: []approval.Need{{More: 2}}},
			"**Approvals:** 0 of 2. Still needed:\n\n- 2 more approvals\n",
		},
		"some": {
			approval.Result{
				Total: 2, Approvers: ana, Problems: []string{"no *answer*"},
				Missing: []approval.Need{
					{More: 1},
					{Owned: codeowners.Owned{Owners: []string{"@x", "@o/core"}, Paths: []string{"a.go", "b.go", "c.go"}}},
					{Owned: codeowners.Owned{Owners: []string{"@y"}, Paths: []string{"d.go"}}},
					{Team: "platform"},
				},
			},
			"**Approvals:** 1 of 2, by ` ana `. Still needed:\n\n- 1 more approval\n" +
				"- a code owner of ` a.go ` and 2 more: ` @x `, ` @o/core `\n- a code owner of ` d.go `: ` @y `\n" +
				"- a member of team ` platform `\n- a check that failed: no \\*answer\\*\n",
		},
	} {
		v := verdict.Verdict{Risk: policy.RiskHigh, HumanReview: "required", Evaluation: verdict.EvaluationOK}
		got := GateMarkdown(v, tc.result)
		if want := "**Reviewers:** none\n\n" + tc.want + "\n<details>"; !strings.Contains(got, want) {
			t.Errorf("%s: got %s\nwant %s", name, got, want)
		}
		if strings.Replace(got, "\n"+tc.want, "", 1) != MarkdownText(v) {
			t.Errorf("%s: more than the approvals differs from MarkdownText", name)
		}
	}
}

func TestApprovedTitle(t *testing.T) {
	if got := ApprovedTitle(verdict.Verdict{Risk: policy.RiskHigh}); got != "high risk, approved" {
		t.Errorf("ApprovedTitle = %q", got)
	}
}
