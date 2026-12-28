package ai

import (
	"strings"
	"testing"
)

const valid = `{"risk":"high","escalate":true,` +
	`"triggers":[{"id":"ai.intent-mismatch","rationale":"r","file":"a.go","line":4}],` +
	`"findings":[{"category":"authorization","severity":"medium","confidence":0.5,"rationale":"f","file":"","line":0}],` +
	`"summary":"s"}`

func TestParseValid(t *testing.T) {
	a, err := parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if a.Risk != "high" || !a.Escalate || a.Summary != "s" {
		t.Errorf("assessment = %+v", a)
	}
	if len(a.Triggers) != 1 || a.Triggers[0] != (Trigger{ID: "ai.intent-mismatch", Rationale: "r", File: "a.go", Line: 4}) {
		t.Errorf("triggers = %+v", a.Triggers)
	}
	if len(a.Findings) != 1 || a.Findings[0] != (Finding{Category: "authorization", Severity: "medium", Confidence: 0.5, Rationale: "f"}) {
		t.Errorf("findings = %+v", a.Findings)
	}
}

func TestParseAcceptsTheEndsOfARange(t *testing.T) {
	for _, confidence := range []string{"0", "1"} {
		if _, err := parse([]byte(strings.Replace(valid, "0.5", confidence, 1))); err != nil {
			t.Errorf("confidence %s: %v", confidence, err)
		}
	}
	if _, err := parse([]byte(strings.Replace(valid, `"line":4`, `"line":0`, 1))); err != nil {
		t.Errorf("trigger on line 0: %v", err)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, tc := range map[string]struct{ old, new, want string }{
		"empty":                 {valid, "", "not a single JSON document"},
		"prose":                 {valid, "The change is safe.", "not a single JSON document"},
		"cut short":             {`,"summary":"s"}`, "", "not a single JSON document"},
		"text after":            {`"s"}`, `"s"} {"risk":"low"}`, "not a single JSON document"},
		"code fence":            {valid, "```json\n" + valid + "\n```", "not a single JSON document"},
		"not an object":         {valid, "null", "/ fails type"},
		"unknown risk":          {`"risk":"high"`, `"risk":"injected"`, "/risk fails enum"},
		"capitalized risk":      {`"risk":"high"`, `"risk":"High"`, "/risk fails enum"},
		"risk missing":          {`"risk":"high",`, "", "/ fails required"},
		"extra property":        {`"summary"`, `"injected":1,"summary"`, "/ fails additionalProperties"},
		"rule ID":               {"ai.intent-mismatch", "G2.gate-files", "/triggers/0/id fails pattern"},
		"ID with a new line":    {"ai.intent-mismatch", `ai.x\n::error::injected`, "/triggers/0/id fails pattern"},
		"no rationale":          {`"rationale":"r"`, `"rationale":""`, "/triggers/0/rationale is empty"},
		"no category":           {`"authorization"`, `""`, "/findings/0 has an empty category or rationale"},
		"no rationale, finding": {`"rationale":"f"`, `"rationale":""`, "/findings/0 has an empty category or rationale"},
		"line as text":          {`"line":4`, `"line":"4"`, "/triggers/0/line fails type"},
		"huge line":             {`"line":4`, `"line":1e30`, "a line number is not a plain integer in range"},
		"negative line":         {`"line":4`, `"line":-1`, "/triggers/0/line is negative"},
		"negative line, finding": {
			`"line":0`, `"line":-1`, "/findings/0/line is negative",
		},
		"confidence below": {"0.5", "-0.1", "/findings/0/confidence is not between 0 and 1"},
		"confidence above": {"0.5", "1.1", "/findings/0/confidence is not between 0 and 1"},
		"three problems": {
			valid, `{"risk":1,"escalate":1,"triggers":1,"findings":[],"summary":"injected"}`,
			"/escalate fails type; /risk fails type; /triggers fails type",
		},
		"more problems": {
			valid, `{"risk":1,"escalate":1,"triggers":1,"findings":1,"summary":1}`,
			"/escalate fails type; /findings fails type; /risk fails type; and 2 more",
		},
	} {
		t.Run(name, func(t *testing.T) {
			output := strings.Replace(valid, tc.old, tc.new, 1)
			if output == valid {
				t.Fatal("the case changes nothing")
			}
			a, err := parse([]byte(output))
			if err == nil || err.Error() != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if a.Risk != "" || a.Triggers != nil || a.Findings != nil {
				t.Errorf("assessment = %+v, want none", a)
			}
		})
	}
}

func TestDescribeOtherErrors(t *testing.T) {
	if got := describe(strings.NewReader("").UnreadByte()); got.Error() != "could not be checked against the schema" {
		t.Errorf("describe = %v", got)
	}
}

func TestCompileSchemaPanicsOnABrokenSchema(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("compileSchema accepted a broken schema")
		}
	}()
	compileSchema([]byte("{"))
}
