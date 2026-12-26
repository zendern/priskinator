package gate_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The broker refuses a token when the caller and the trust policy name
// different commits, so the templates people copy and this repository's own
// copies have to agree.
func TestCallerAndTrustPolicyPinTheSameCommit(t *testing.T) {
	pin := func(file, before string) string {
		b, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(regexp.QuoteMeta(before) + `@([0-9a-f]{40})\n`).FindStringSubmatch(string(b))
		if m == nil {
			t.Fatalf("%s doesn't name %s at a full commit ID", file, before)
		}
		return m[1]
	}
	workflow := "zendern/priskinator/.github/workflows/gate.yml"
	for caller, policy := range map[string]string{
		"templates/github/priskinator-gate.yml":  "templates/github/priskinator.sts.yaml",
		".github/workflows/priskinator-gate.yml": ".github/chainguard/priskinator.sts.yaml",
	} {
		uses := pin(caller, "uses: "+workflow)
		trusted := pin(policy, "job_workflow_ref: "+strings.ReplaceAll(workflow, ".", `\.`))
		if uses != trusted {
			t.Errorf("%s pins %s and %s pins %s", caller, uses, policy, trusted)
		}
	}
}
