package gate_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The broker refuses a token when the caller and the trust policy name
// different commits, so the templates people copy have to agree.
func TestTemplatePinsAgree(t *testing.T) {
	pin := func(file, before string) string {
		b, err := os.ReadFile("../../templates/github/" + file)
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
	caller := pin("priskinator-gate.yml", "uses: "+workflow)
	policy := pin("priskinator.sts.yaml", "job_workflow_ref: "+strings.ReplaceAll(workflow, ".", `\.`))
	if caller != policy {
		t.Errorf("the caller pins %s and the trust policy %s", caller, policy)
	}
}
