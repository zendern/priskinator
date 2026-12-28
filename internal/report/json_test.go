package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(SchemaJSON()))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("verdict.v1.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("verdict.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func jsonOf(t *testing.T, v verdict.Verdict) string {
	t.Helper()
	var b bytes.Buffer
	if err := Write(&b, JSON, v); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func validate(t *testing.T, s *jsonschema.Schema, doc string) error {
	t.Helper()
	inst, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	return s.Validate(inst)
}

func TestJSONCoversEverySection(t *testing.T) {
	golden(t, "json-all.json", jsonOf(t, fullVerdict()))
}

// TestJSONMatchesSchema checks real verdicts, as each path builds them,
// against the published schema.
func TestJSONMatchesSchema(t *testing.T) {
	s := compileSchema(t)
	partial := verdict.Failed(errors.New("resolve head: unknown revision"))
	partial.Inputs = verdict.Inputs{ToolVersion: "dev", Base: strings.Repeat("a", 40)}
	orgOnly := verdict.Failed(errors.New("org baseline: invalid"))
	orgOnly.Inputs = verdict.Inputs{ToolVersion: "dev", Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40), OrgPolicySHA256: strings.Repeat("d", 64)}

	merged := fullVerdict()
	merged.Inputs.MergeBase = strings.Repeat("e", 40)
	if got := jsonOf(t, merged); !strings.Contains(got, `"merge_base_sha": "`+merged.Inputs.MergeBase+`"`) {
		t.Errorf("JSON = %s, want the merge base", got)
	}

	ok := fullVerdict()
	ok.Evaluation, ok.Error = verdict.EvaluationOK, ""
	ok.Score.Thresholds = nil
	ok.ChangeClass, ok.BotEligible = "docs", true
	for name, v := range map[string]verdict.Verdict{
		"full":     fullVerdict(),
		"ok":       ok,
		"failed":   verdict.Failed(errors.New("git failed")),
		"partial":  partial,
		"org only": orgOnly,
		"merged":   merged,
	} {
		if err := validate(t, s, jsonOf(t, v)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestSchemaRejects checks that the schema catches documents a v1 reader
// could not trust.
func TestSchemaRejects(t *testing.T) {
	s := compileSchema(t)
	good := map[string]any{}
	if err := json.Unmarshal([]byte(jsonOf(t, fullVerdict())), &good); err != nil {
		t.Fatal(err)
	}
	if err := validate(t, s, mustJSON(t, good)); err != nil {
		t.Fatalf("the full verdict fails its own schema: %v", err)
	}
	tests := map[string]func(m map[string]any){
		"unknown key":          func(m map[string]any) { m["extra"] = true },
		"unknown score key":    func(m map[string]any) { m["score"].(map[string]any)["extra"] = 1 },
		"other schema":         func(m map[string]any) { m["schema"] = "priskinator.verdict/v2" },
		"no tool":              func(m map[string]any) { delete(m, "tool") },
		"short commit":         func(m map[string]any) { m["head_sha"] = "abc123" },
		"bad policy hash":      func(m map[string]any) { m["policy"] = map[string]any{"sha256": "x"} },
		"unknown risk":         func(m map[string]any) { m["risk"] = "none" },
		"computed, no commits": func(m map[string]any) { delete(m, "base_sha") },
		"computed, no policy":  func(m map[string]any) { delete(m, "policy") },
		"computed, no effective policy hash": func(m map[string]any) {
			delete(m["policy"].(map[string]any), "sha256")
		},
		"empty policy":         func(m map[string]any) { m["policy"] = map[string]any{} },
		"bad org hash":         func(m map[string]any) { m["policy"].(map[string]any)["org_sha256"] = "x" },
		"empty risk":           func(m map[string]any) { m["risk"] = "" },
		"computed, no score":   func(m map[string]any) { delete(m, "score") },
		"degraded, no error":   func(m map[string]any) { delete(m, "error") },
		"unknown trigger risk": func(m map[string]any) { m["trigger_risks"] = map[string]any{"G1.ci-workflows": "none"} },
		"null triggers":        func(m map[string]any) { m["triggers"] = nil },
	}
	for name, edit := range tests {
		t.Run(name, func(t *testing.T) {
			m := map[string]any{}
			if err := json.Unmarshal([]byte(mustJSON(t, good)), &m); err != nil {
				t.Fatal(err)
			}
			edit(m)
			if err := validate(t, s, mustJSON(t, m)); err == nil {
				t.Error("schema accepted it")
			}
		})
	}
}

// TestSchemaAcceptsVerdictsWithoutTriggerRisks keeps stored verdicts from
// before the field valid.
func TestSchemaAcceptsVerdictsWithoutTriggerRisks(t *testing.T) {
	m := map[string]any{}
	if err := json.Unmarshal([]byte(jsonOf(t, fullVerdict())), &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["trigger_risks"]; !ok {
		t.Fatal("the full verdict has no trigger_risks")
	}
	delete(m, "trigger_risks")
	if err := validate(t, compileSchema(t), mustJSON(t, m)); err != nil {
		t.Error(err)
	}
}

// A floor's risk is in the score, so trigger_risks holds triggers only.
func TestJSONTriggerRisksLeaveOutFloors(t *testing.T) {
	got := jsonOf(t, verdict.Verdict{
		Triggers:  []string{"G6.build-scripts", "G9.suppressions"},
		RuleRisks: map[string]policy.Risk{"G6.build-scripts": policy.RiskLow, "G9.suppressions": policy.RiskMedium, verdict.RuleFloor: policy.RiskHigh},
	})
	if want := "\"trigger_risks\": {\n    \"G6.build-scripts\": \"low\",\n    \"G9.suppressions\": \"medium\"\n  }"; !strings.Contains(got, want) {
		t.Errorf("JSON = %s\nwant %s", got, want)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestJSONIsByteIdentical(t *testing.T) {
	v := fullVerdict()
	v.Descriptions = map[string]string{"z": "last", "a": "first", "m": "middle"}
	first := jsonOf(t, v)
	for range 20 {
		if got := jsonOf(t, v); got != first {
			t.Fatalf("output changed between writes:\n%s\n%s", first, got)
		}
	}
	if !strings.Contains(first, "\"a\": \"first\",\n    \"m\": \"middle\",\n    \"z\": \"last\"") {
		t.Errorf("descriptions not in key order:\n%s", first)
	}
}

func TestJSONFields(t *testing.T) {
	got := jsonOf(t, verdict.Verdict{Inputs: verdict.Inputs{ToolVersion: "v9"}})
	for _, want := range []string{
		"{\n  \"schema\": \"priskinator.verdict/v1\",\n",
		`"tool": {
    "name": "priskinator",
    "version": "v9"
  },`,
		`"triggers": []`, `"required_reviewers": []`, `"reasons": []`, `"not_evaluated": []`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("JSON = %s\nwant %q", got, want)
		}
	}
	for _, absent := range []string{"base_sha", "merge_base_sha", "head_sha", "policy", "score", "error", "change_class", "descriptions", "trigger_risks"} {
		if strings.Contains(got, `"`+absent+`"`) {
			t.Errorf("JSON = %s\nwant no %q when unknown or empty", got, absent)
		}
	}
	nilPaths := jsonOf(t, verdict.Verdict{Score: &scoring.Result{Floors: []scoring.FloorHit{{Description: "d"}}}})
	if !strings.Contains(nilPaths, `"paths": []`) {
		t.Errorf("floor paths = %s, want []", nilPaths)
	}
}

func TestSchemaJSONIsACopy(t *testing.T) {
	a := SchemaJSON()
	a[0] = 'X'
	if SchemaJSON()[0] != '{' {
		t.Error("SchemaJSON returned the embedded slice")
	}
}
