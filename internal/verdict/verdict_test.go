package verdict

import (
	"errors"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/fixture"
	"github.com/zendern/priskinator/internal/fixture/changes"
	"github.com/zendern/priskinator/internal/fixture/fixturetest"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/triggers"
)

func TestFixtures(t *testing.T) {
	fixturetest.Run(t, "testdata", func(f fixture.Fixture) (fixture.Result, error) {
		res, err := policy.Resolve(nil, f.PolicyYAML())
		if err != nil {
			return fixture.Result{}, err
		}
		v := Evaluate(Input{Policy: res, ChangeSet: changes.Build(f.Change), Content: content(f.Content)})
		return fixture.Result{Risk: string(v.Risk), HumanReview: v.HumanReview, Triggers: v.Triggers, Reviewers: v.RequiredReviewers}, nil
	})
}

// content turns a fixture's content section into the verdict's input, as the
// engine passes it.
func content(c fixture.Content) Content {
	out := Content{Covered: c.Covered}
	for _, f := range c.Findings {
		out.Findings = append(out.Findings, triggers.Finding{Rule: f.Rule, Path: f.Path, Line: f.Line, Detail: f.Detail})
	}
	return out
}

func resolved(t *testing.T, repo string) *policy.Result {
	t.Helper()
	var data []byte
	if repo != "" {
		data = []byte(repo)
	}
	res, err := policy.Resolve(nil, data)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func lines(n int) []changeset.Line {
	out := make([]changeset.Line, n)
	for i := range out {
		out[i] = changeset.Line{Line: i + 1, Text: "x"}
	}
	return out
}

func file(path string, added int) changeset.File {
	return changeset.File{Path: path, Status: changeset.StatusModified, Hunks: []changeset.Hunk{{Added: lines(added)}}}
}

func docs() changeset.ChangeSet {
	return changeset.ChangeSet{Files: []changeset.File{file("docs/a.md", 3)}}
}

func hasReason(v Verdict, want Reason) bool { return slices.Contains(v.Reasons, want) }

func TestFailed(t *testing.T) {
	v := Failed(errors.New("git diff: exit 128"))
	want := Verdict{
		Risk:        policy.RiskHigh,
		HumanReview: HumanReviewRequired,
		Triggers:    []string{TriggerEvaluationError},
		RuleRisks:   map[string]policy.Risk{TriggerEvaluationError: policy.RiskHigh},
		Reasons:     []Reason{{Rule: TriggerEvaluationError, Detail: "git diff: exit 128"}},
		Evaluation:  EvaluationError,
		Error:       "git diff: exit 128",
	}
	if !reflect.DeepEqual(v, want) {
		t.Errorf("Failed =\n%+v\nwant\n%+v", v, want)
	}
}

func TestEvaluationFailed(t *testing.T) {
	for ev, want := range map[Evaluation]bool{EvaluationError: true, EvaluationOK: false, EvaluationDegraded: false, "": false} {
		if got := (Verdict{Evaluation: ev}).EvaluationFailed(); got != want {
			t.Errorf("EvaluationFailed(%q) = %v, want %v", ev, got, want)
		}
	}
	if !Failed(errors.New("x")).EvaluationFailed() {
		t.Error("Failed verdict is not an evaluation failure")
	}
}

func TestFailedNilError(t *testing.T) {
	v := Failed(nil)
	if v.Risk != policy.RiskHigh || v.Evaluation != EvaluationError || v.Error != "evaluation failed" ||
		v.Reasons[0].Detail != "evaluation failed" {
		t.Errorf("Failed(nil) = %+v", v)
	}
}

func TestEvaluateWithoutPolicyFails(t *testing.T) {
	for name, res := range map[string]*policy.Result{"nil result": nil, "nil policy": {}} {
		v := Evaluate(Input{Policy: res, ChangeSet: docs()})
		if v.Evaluation != EvaluationError || v.Risk != policy.RiskHigh || v.Error != "no base policy to evaluate against" {
			t.Errorf("%s: %+v", name, v)
		}
	}
}

func TestEvaluateLowChange(t *testing.T) {
	v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs()})
	if v.Risk != policy.RiskLow || len(v.Triggers) != 0 || v.Evaluation != EvaluationOK || v.HumanReview != HumanReviewRequired {
		t.Errorf("verdict = %+v", v)
	}
	if v.Score == nil || v.Score.Points != 0 || v.Reasons != nil || v.RequiredReviewers != nil {
		t.Errorf("score %+v, reasons %+v, reviewers %v", v.Score, v.Reasons, v.RequiredReviewers)
	}
	if v.BotEligible || v.ChangeClass != "" {
		t.Error("eligible for bot approval with no change class")
	}
}

func TestEvaluateCollectsTriggerReasonsAndReviewers(t *testing.T) {
	cs := changeset.ChangeSet{Files: []changeset.File{
		file(".github/workflows/ci.yml", 1),
		file(".github/workflows/release.yml", 1),
		file("internal/auth/token.go", 1),
	}}
	v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: cs})
	if !slices.Equal(v.Triggers, []string{"G1.ci-workflows", "G7.security-paths"}) {
		t.Errorf("triggers = %v", v.Triggers)
	}
	if !slices.Equal(v.RequiredReviewers, []string{"platform", "security"}) {
		t.Errorf("reviewers = %v", v.RequiredReviewers)
	}
	want := map[string]string{"G1.ci-workflows": "CI/CD pipeline definitions", "G7.security-paths": "Security-sensitive paths"}
	for _, id := range v.NotEvaluated {
		want[id] = resolved(t, "").Policy.Triggers[id].Description
	}
	if !maps.Equal(v.Descriptions, want) {
		t.Errorf("descriptions = %v, want the fired and unevaluated rules' %v", v.Descriptions, want)
	}
	for _, want := range []Reason{
		{Rule: "G1.ci-workflows", File: ".github/workflows/ci.yml", Detail: `matches ".github/workflows/**"`},
		{Rule: "G1.ci-workflows", File: ".github/workflows/release.yml", Detail: `matches ".github/workflows/**"`},
		{Rule: "G7.security-paths", File: "internal/auth/token.go", Detail: `matches "**/auth/**"`},
	} {
		if !hasReason(v, want) {
			t.Errorf("missing reason %+v in %+v", want, v.Reasons)
		}
	}
}

func TestEvaluateReportsScoreFactorsAndFloors(t *testing.T) {
	res := resolved(t, "version: 1\nscoring:\n  floors:\n    - {description: Migrations, paths: [\"db/migrations/**\"], risk: high}\n")
	cs := changeset.ChangeSet{Files: []changeset.File{file("db/migrations/1.sql", 1), file("app/main.go", 60)}}
	v := Evaluate(Input{Policy: res, ChangeSet: cs})
	if v.Risk != policy.RiskHigh {
		t.Errorf("risk = %s", v.Risk)
	}
	for _, want := range []Reason{
		{Rule: "floor", File: "db/migrations/1.sql", Detail: "high floor: Migrations"},
		{Rule: "score.size", Detail: "61 added and 0 removed lines in 2 files"},
		{Rule: "score.test_signal", Detail: "60 source lines changed with no test change"},
	} {
		if !hasReason(v, want) {
			t.Errorf("missing reason %+v in %+v", want, v.Reasons)
		}
	}
	for _, r := range v.Reasons {
		if r.Rule == "score.files" || r.Rule == "score.complexity_delta" {
			t.Errorf("factor with no points listed: %+v", r)
		}
	}
}

func TestEvaluatePolicyLayerTriggers(t *testing.T) {
	v := Evaluate(Input{Policy: resolved(t, "version: 1\nbogus: 1\n"), ChangeSet: docs()})
	if !slices.Equal(v.Triggers, []string{policy.TriggerConfigInvalid}) || v.Risk != policy.RiskHigh {
		t.Errorf("config-invalid: %+v", v)
	}
	if len(v.Reasons) != 1 || v.Reasons[0].Rule != policy.TriggerConfigInvalid || v.Reasons[0].Detail[:21] != "repo policy ignored: " {
		t.Errorf("reasons = %+v", v.Reasons)
	}

	res := &policy.Result{
		Policy:     policy.Defaults(),
		Triggers:   []string{policy.TriggerPolicyWeakeningAttempt},
		Weakenings: []policy.Weakening{{Rule: "G1.ci-workflows", Path: "/triggers/G1.ci-workflows/enabled", Message: "disables a baseline rule"}},
	}
	v = Evaluate(Input{Policy: res, ChangeSet: docs()})
	if !slices.Equal(v.Triggers, []string{policy.TriggerPolicyWeakeningAttempt}) || v.Risk != policy.RiskHigh {
		t.Errorf("weakening: %+v", v)
	}
	want := Reason{Rule: policy.TriggerPolicyWeakeningAttempt, File: "/triggers/G1.ci-workflows/enabled", Detail: "disables a baseline rule"}
	if !hasReason(v, want) {
		t.Errorf("missing %+v in %+v", want, v.Reasons)
	}
}

func TestEvaluateProposedLoosening(t *testing.T) {
	inForce := policy.Weakening{Path: "/limits/max_file_bytes", Message: "raises 1 to 2"}
	res := &policy.Result{Policy: policy.Defaults(), Weakenings: []policy.Weakening{inForce}}

	applied := inForce
	applied.Applied = true
	v := Evaluate(Input{Policy: &policy.Result{Policy: policy.Defaults(), Weakenings: []policy.Weakening{applied}}, ChangeSet: docs()})
	if len(v.Reasons) != 0 || len(v.Triggers) != 0 {
		t.Errorf("a merged, applied loosening showed on an unrelated change: %+v", v)
	}

	added := []policy.Weakening{
		{Path: "/limits/max_file_bytes", Message: "raises 1 to 3"},
		{Path: "/triggers/G7.security-paths/paths", Message: "removes baseline paths: [**/session*/**]"},
	}
	v = Evaluate(Input{Policy: res, ChangeSet: docs(), Proposed: added})
	if !slices.Equal(v.Triggers, []string{TriggerPolicyLoosening}) || v.Risk != policy.RiskHigh {
		t.Errorf("verdict = %+v", v)
	}
	var got []Reason
	for _, r := range v.Reasons {
		if r.Rule == TriggerPolicyLoosening {
			got = append(got, r)
		}
	}
	want := []Reason{
		{Rule: TriggerPolicyLoosening, File: "/limits/max_file_bytes", Detail: "raises 1 to 3"},
		{Rule: TriggerPolicyLoosening, File: "/triggers/G7.security-paths/paths", Detail: "removes baseline paths: [**/session*/**]"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reasons = %+v, want %+v", got, want)
	}
}

func loosenings(v Verdict) []Reason {
	var got []Reason
	for _, r := range v.Reasons {
		if r.Rule == TriggerPolicyLoosening {
			got = append(got, r)
		}
	}
	return got
}

func TestEvaluateDeletedRepoPolicy(t *testing.T) {
	res := &policy.Result{Policy: policy.Defaults()}
	removed := []policy.Weakening{
		{Path: "/limits/max_changed_lines", Message: "raises 4000 to 5000"},
		{Rule: "repo.payments", Path: "/triggers/repo.payments", Message: "removes the rule"},
	}
	head := HeadPolicy{Path: ".priskinator/policy.yaml", Deleted: true}
	v := Evaluate(Input{Policy: res, ChangeSet: docs(), Proposed: removed, Head: head})
	want := []Reason{
		{Rule: TriggerPolicyLoosening, File: ".priskinator/policy.yaml", Detail: "deletes the repo policy; the repo rules below stop applying"},
		{Rule: TriggerPolicyLoosening, File: "/limits/max_changed_lines", Detail: "raises 4000 to 5000"},
		{Rule: TriggerPolicyLoosening, File: "/triggers/repo.payments", Detail: "removes the rule"},
	}
	if got := loosenings(v); !reflect.DeepEqual(got, want) || !slices.Contains(v.Triggers, TriggerPolicyLoosening) || v.Risk != policy.RiskHigh {
		t.Errorf("verdict = %+v\nreasons %+v, want %+v", v, got, want)
	}

	// Deleting a policy that only loosened the defaults removes nothing.
	v = Evaluate(Input{Policy: res, ChangeSet: docs(), Head: head})
	if got := loosenings(v); got != nil || slices.Contains(v.Triggers, TriggerPolicyLoosening) {
		t.Errorf("deleting a loosening-only policy = %+v, want no policy-loosening", v)
	}
}

func TestEvaluateInvalidHeadPolicy(t *testing.T) {
	res := &policy.Result{Policy: policy.Defaults()}
	head := HeadPolicy{Path: ".priskinator/policy.yaml", Err: errors.New("invalid policy: version 99")}
	for name, proposed := range map[string][]policy.Weakening{
		"nothing tighter": nil,
		"repo rules lost": {{Rule: "repo.payments", Path: "/triggers/repo.payments", Message: "removes the rule"}},
	} {
		v := Evaluate(Input{Policy: res, ChangeSet: docs(), Proposed: proposed, Head: head})
		got := loosenings(v)
		first := Reason{Rule: TriggerPolicyLoosening, File: ".priskinator/policy.yaml", Detail: "makes the repo policy invalid, so later changes ignore it: invalid policy: version 99"}
		if len(got) != 1+len(proposed) || got[0] != first || !slices.Contains(v.Triggers, TriggerPolicyLoosening) || v.Risk != policy.RiskHigh {
			t.Errorf("%s: verdict = %+v, reasons %+v", name, v, got)
		}
		// Deleted is ignored when the policy is invalid: one leading reason.
		head.Deleted = true
	}
}

func TestEvaluateListsUnevaluatedRules(t *testing.T) {
	v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs()})
	want := []string{
		"G7.secrets", "G7.security-content",
		"G8.base-image", "G8.install-hooks", "G8.new-dependency",
		"G9.ci-escape-hatches", "G9.suppressions", "G9.test-skips",
	}
	if !slices.Equal(v.NotEvaluated, want) {
		t.Errorf("NotEvaluated = %v, want %v", v.NotEvaluated, want)
	}
	if d := v.Descriptions["G9.test-skips"]; d != "Test skipped or marked expected to fail" {
		t.Errorf("description of an unevaluated rule = %q", d)
	}
	if slices.ContainsFunc(want, func(id string) bool { return slices.Contains(v.Triggers, id) }) || v.Risk != policy.RiskLow {
		t.Errorf("an unevaluated rule changed the verdict: %+v", v)
	}
	if f := Failed(errors.New("x")); f.NotEvaluated != nil {
		t.Errorf("Failed lists %v as not evaluated, want nil", f.NotEvaluated)
	}
}

func TestEvaluateOversize(t *testing.T) {
	res := resolved(t, "version: 1\nlimits: {max_changed_files: 2, max_changed_lines: 10}\n")
	ai := AI{Enabled: true}

	v := Evaluate(Input{Policy: res, ChangeSet: changeset.ChangeSet{Files: []changeset.File{file("a.md", 10), file("b.md", 0)}}, AI: ai})
	if slices.Contains(v.Triggers, TriggerOversize) {
		t.Errorf("at the limits: %+v", v.Triggers)
	}
	if v.Evaluation != EvaluationDegraded {
		t.Error("the AI was skipped for a change within the limits")
	}

	cs := changeset.ChangeSet{Files: []changeset.File{file("a.md", 9), file("b.md", 1), file("c.md", 1)}}
	v = Evaluate(Input{Policy: res, ChangeSet: cs, AI: ai})
	if !slices.Equal(v.Triggers, []string{TriggerOversize}) || v.Risk != policy.RiskHigh {
		t.Errorf("verdict = %+v", v)
	}
	want := []Reason{
		{Rule: TriggerOversize, Detail: "3 changed files, over the limit of 2"},
		{Rule: TriggerOversize, Detail: "11 changed lines, over the limit of 10"},
	}
	for _, w := range want {
		if !hasReason(v, w) {
			t.Errorf("missing %+v in %+v", w, v.Reasons)
		}
	}
	if v.Evaluation != EvaluationOK {
		t.Errorf("oversize should skip the AI, not degrade: %s", v.Evaluation)
	}

	p := policy.Defaults()
	p.Limits = policy.Limits{}
	v = Evaluate(Input{Policy: &policy.Result{Policy: p}, ChangeSet: cs})
	if slices.Contains(v.Triggers, TriggerOversize) {
		t.Error("oversize fired with no limits")
	}
}

func TestEvaluateAI(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs(), AI: AI{Runs: []AIRun{{Risk: policy.RiskHigh}}}})
		if v.Risk != policy.RiskLow {
			t.Errorf("a disabled AI changed the risk to %s", v.Risk)
		}
	})
	t.Run("unavailable", func(t *testing.T) {
		v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs(), AI: AI{Enabled: true, Err: errors.New("timeout")}})
		if v.Evaluation != EvaluationDegraded || !slices.Equal(v.Triggers, []string{TriggerAIUnavailable}) || v.BotEligible {
			t.Errorf("verdict = %+v", v)
		}
		if v.Risk != policy.RiskLow {
			t.Errorf("ai-unavailable changed the risk to %s", v.Risk)
		}
		want := "AI assessment did not return a result: timeout"
		if v.Error != want || !hasReason(v, Reason{Rule: TriggerAIUnavailable, Detail: want}) {
			t.Errorf("error %q, reasons %+v", v.Error, v.Reasons)
		}
	})
	t.Run("unavailable without an error", func(t *testing.T) {
		v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs(), AI: AI{Enabled: true}})
		if v.Error != "AI assessment did not return a result" {
			t.Errorf("error = %q", v.Error)
		}
	})
	t.Run("escalations are sticky across runs", func(t *testing.T) {
		ai := AI{Enabled: true, Err: errors.New("later run failed"), Runs: []AIRun{
			{Risk: policy.RiskMedium, Findings: []AIFinding{{Rule: "ai.description-mismatch", Detail: "body says docs only"}}},
			{Risk: policy.RiskLow},
		}}
		v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs(), AI: ai})
		if v.Risk != policy.RiskMedium || !slices.Equal(v.Triggers, []string{"ai.description-mismatch"}) || v.Evaluation != EvaluationOK {
			t.Errorf("verdict = %+v", v)
		}
		if !hasReason(v, Reason{Rule: "ai.description-mismatch", Detail: "body says docs only"}) {
			t.Errorf("reasons = %+v", v.Reasons)
		}
	})
}

// Property test (ADR 0003, Confirmation): no AI input lowers the risk or
// removes a trigger.
func TestAINeverLowersTheVerdict(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	risks := []policy.Risk{policy.RiskLow, policy.RiskMedium, policy.RiskHigh}
	paths := []string{"docs/a.md", ".github/workflows/ci.yml", "internal/auth/x.go", ".golangci.yml", "app/main.go", "go.sum"}
	res := resolved(t, "")
	for i := range 500 {
		var cs changeset.ChangeSet
		for _, p := range paths {
			if rng.IntN(3) == 0 {
				cs.Files = append(cs.Files, file(p, rng.IntN(400)))
			}
		}
		det := Evaluate(Input{Policy: res, ChangeSet: cs})

		ai := AI{Enabled: true}
		if rng.IntN(4) == 0 {
			ai.Err = errors.New("failed")
		} else {
			for range rng.IntN(3) + 1 {
				run := AIRun{Risk: risks[rng.IntN(3)]}
				if rng.IntN(2) == 0 {
					run.Findings = []AIFinding{{Rule: "ai.finding", Detail: "x"}}
				}
				ai.Runs = append(ai.Runs, run)
			}
		}
		got := Evaluate(Input{Policy: res, ChangeSet: cs, AI: ai})

		if got.Risk.Rank() < det.Risk.Rank() {
			t.Fatalf("case %d: AI lowered risk from %s to %s", i, det.Risk, got.Risk)
		}
		for _, tr := range det.Triggers {
			if !slices.Contains(got.Triggers, tr) {
				t.Fatalf("case %d: AI removed trigger %s", i, tr)
			}
		}
	}
}

func TestEligible(t *testing.T) {
	ok := Verdict{Risk: policy.RiskLow, Evaluation: EvaluationOK, ChangeClass: "docs-only"}
	if !eligible(ok) {
		t.Error("a low, trigger-free, ok verdict in a change class is not eligible")
	}
	for name, v := range map[string]Verdict{
		"medium risk":     {Risk: policy.RiskMedium, Evaluation: EvaluationOK, ChangeClass: "docs-only"},
		"a trigger":       {Risk: policy.RiskLow, Evaluation: EvaluationOK, ChangeClass: "docs-only", Triggers: []string{"G10.binary"}},
		"degraded":        {Risk: policy.RiskLow, Evaluation: EvaluationDegraded, ChangeClass: "docs-only"},
		"no change class": {Risk: policy.RiskLow, Evaluation: EvaluationOK},
		"a waiver":        {Risk: policy.RiskLow, Evaluation: EvaluationOK, ChangeClass: "docs-only", Reasons: []Reason{{Rule: RuleWaiver}}},
	} {
		if eligible(v) {
			t.Errorf("%s: eligible", name)
		}
	}
}

func TestEvaluateRuleWithoutRiskIsHigh(t *testing.T) {
	res := resolved(t, "version: 1\ntriggers:\n  repo.no-risk:\n    paths: [\"docs/**\"]\n")
	v := Evaluate(Input{Policy: res, ChangeSet: docs()})
	if !slices.Contains(v.Triggers, "repo.no-risk") || v.Risk != policy.RiskHigh {
		t.Errorf("verdict = %+v, want the rule fired and high risk", v)
	}
	for _, r := range []policy.Risk{policy.RiskLow, policy.RiskMedium} {
		v := Verdict{Risk: policy.RiskLow}
		builder{v: &v}.raise("", r)
		if v.Risk != r {
			t.Errorf("raise(%s) = %s", r, v.Risk)
		}
	}
}

func TestContentFindingsFireLikePathRules(t *testing.T) {
	v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs(), Content: Content{
		Covered:  []string{"G9.suppressions"},
		Findings: []triggers.Finding{{Rule: "G9.suppressions", Path: "a.go", Line: 3, Detail: "nolint suppression (go-nolint)"}},
	}})
	if v.Risk != policy.RiskMedium || !slices.Contains(v.Triggers, "G9.suppressions") || !slices.Contains(v.RequiredReviewers, "platform") {
		t.Fatalf("verdict = %+v, want G9.suppressions at medium for platform", v)
	}
	if !hasReason(v, Reason{Rule: "G9.suppressions", File: "a.go", Detail: "line 3: nolint suppression (go-nolint)"}) {
		t.Fatalf("reasons = %+v", v.Reasons)
	}
	if v.Descriptions["G9.suppressions"] == "" {
		t.Fatal("no description for the content rule that fired")
	}
	if slices.Contains(v.NotEvaluated, "G9.suppressions") || !slices.Contains(v.NotEvaluated, "G9.test-skips") {
		t.Fatalf("NotEvaluated = %v, want the covered rule dropped and the rest kept", v.NotEvaluated)
	}
	if v.Evaluation != EvaluationOK {
		t.Fatalf("Evaluation = %q", v.Evaluation)
	}
}

func TestContentErrorFailsClosed(t *testing.T) {
	v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs(), Content: Content{
		Covered: []string{"G9.suppressions"},
		Err:     errors.New("ast-grep scan: exit status 8"),
	}})
	want := "content rules did not run: ast-grep scan: exit status 8"
	if v.Risk != policy.RiskHigh || v.Evaluation != EvaluationDegraded || v.Error != want || v.EvaluationFailed() {
		t.Fatalf("verdict = %+v", v)
	}
	if !slices.Contains(v.Triggers, TriggerContentUnavailable) || !hasReason(v, Reason{Rule: TriggerContentUnavailable, Detail: want}) {
		t.Fatalf("triggers %v, reasons %+v", v.Triggers, v.Reasons)
	}
	if !slices.Contains(v.NotEvaluated, "G9.suppressions") {
		t.Fatalf("NotEvaluated = %v, want the rules that didn't run kept", v.NotEvaluated)
	}
	if v.Score == nil {
		t.Fatal("a degraded verdict still carries its score")
	}
}

func TestSkippedFileFailsClosedAndIsNamed(t *testing.T) {
	v := Evaluate(Input{Policy: resolved(t, ""), ChangeSet: docs(), Content: Content{
		Covered:  []string{"G7.secrets"},
		Findings: []triggers.Finding{{Rule: "G9.suppressions", Path: "a.go", Line: 3, Detail: "nolint"}},
		Unread:   []UnreadFile{{Path: "big.yaml", Reason: "too large"}},
	}})
	want := "content rules skipped a file: too large"
	if v.Risk != policy.RiskHigh || v.Evaluation != EvaluationDegraded || v.Error != want {
		t.Fatalf("verdict = %+v", v)
	}
	if !hasReason(v, Reason{Rule: TriggerContentUnavailable, File: "big.yaml", Detail: want}) || !slices.Contains(v.Triggers, "G9.suppressions") {
		t.Fatalf("triggers %v, reasons %+v", v.Triggers, v.Reasons)
	}
	if slices.Contains(v.NotEvaluated, "G7.secrets") || !slices.Contains(v.NotEvaluated, "G9.suppressions") {
		t.Fatalf("NotEvaluated = %v, want only the finished check dropped", v.NotEvaluated)
	}
}

func TestDegradedErrorsAreJoined(t *testing.T) {
	v := Evaluate(Input{
		Policy:    resolved(t, "version: 1\nai: {enabled: true}\n"),
		ChangeSet: docs(),
		Content:   Content{Err: errors.New("no ast-grep")},
		AI:        AI{Enabled: true, Err: errors.New("timeout")},
	})
	want := "content rules did not run: no ast-grep; AI assessment did not return a result: timeout"
	if v.Error != want || v.Evaluation != EvaluationDegraded {
		t.Fatalf("Error = %q (%q), want %q", v.Error, v.Evaluation, want)
	}
}

func TestCommentOnlyReasonNamesTheRule(t *testing.T) {
	res := resolved(t, "version: 1\ntriggers:\n  G2.gate-governance: {add_paths: [\"internal/policy/defaults.yaml\"]}\n")
	cs := changeset.ChangeSet{Files: []changeset.File{{Path: "internal/policy/defaults.yaml", Status: changeset.StatusModified, CommentOnly: true}}}
	v := Evaluate(Input{Policy: res, ChangeSet: cs})
	want := Reason{Rule: "G2.gate-governance", File: "internal/policy/defaults.yaml", Detail: `comment-only change, matches "internal/policy/defaults.yaml"`}
	if v.Risk != policy.RiskLow || !hasReason(v, want) {
		t.Fatalf("verdict risk %s, reasons %+v; want low with %+v", v.Risk, v.Reasons, want)
	}
}

// TestCommentOnlyNeverRaisesRisk is a property test (ADR 0027): marking any
// files of a change comment-only never raises its risk.
func TestCommentOnlyNeverRaisesRisk(t *testing.T) {
	res := resolved(t, "version: 1\ntriggers:\n  G3.lint-config: {comment_only: full}\nscoring:\n  floors:\n    - {description: core, paths: [\"internal/**\"], risk: high}\n")
	paths := []string{".github/workflows/ci.yml", ".golangci.yml", "internal/a/a.go", "internal/a/a_test.go", "docs/a.md", "cmd/x/main.go", "auth/login.py"}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		var plain, marked changeset.ChangeSet
		for _, p := range paths {
			if rng.IntN(2) == 0 {
				continue
			}
			f := file(p, rng.IntN(300))
			plain.Files = append(plain.Files, f)
			f.CommentOnly = rng.IntN(2) == 0
			marked.Files = append(marked.Files, f)
		}
		a := Evaluate(Input{Policy: res, ChangeSet: plain})
		b := Evaluate(Input{Policy: res, ChangeSet: marked})
		if b.Risk.Rank() > a.Risk.Rank() {
			t.Fatalf("marking files comment-only raised %s to %s:\n%+v", a.Risk, b.Risk, marked.Files)
		}
	}
}

func TestFloorSkipTestsKeepsNonTestFiles(t *testing.T) {
	res := resolved(t, "version: 1\nscoring:\n  floors:\n    - {description: core, paths: [\"internal/**\"], risk: high, skip_tests: true}\n")
	test := file("internal/engine/engine_test.go", 10)
	test.Test = true
	v := Evaluate(Input{Policy: res, ChangeSet: changeset.ChangeSet{Files: []changeset.File{test, file("internal/testgit/testgit.go", 10)}}})
	if v.Risk != policy.RiskHigh || !hasReason(v, Reason{Rule: "floor", File: "internal/testgit/testgit.go", Detail: "high floor: core"}) {
		t.Fatalf("risk %s, reasons %+v; want the helper still floored", v.Risk, v.Reasons)
	}
	if hasReason(v, Reason{Rule: "floor", File: "internal/engine/engine_test.go", Detail: "high floor: core"}) {
		t.Fatal("the test file still reached a floor that skips tests")
	}
	only := Evaluate(Input{Policy: res, ChangeSet: changeset.ChangeSet{Files: []changeset.File{test}}})
	if only.Risk != policy.RiskLow {
		t.Fatalf("a test-only change = %s, want low", only.Risk)
	}
}

func TestRuleRisksHoldWhatEachRuleFiredAt(t *testing.T) {
	floors := resolved(t, "version: 1\nscoring:\n  floors:\n    - {description: core, paths: [\"internal/**\"], risk: medium}\n")
	comment := file("mise.toml", 1)
	comment.CommentOnly = true
	for name, tc := range map[string]struct {
		in   Input
		want map[string]policy.Risk
	}{
		"no rule": {Input{Policy: floors, ChangeSet: docs()}, nil},
		"one trigger, two files": {
			Input{Policy: floors, ChangeSet: changeset.ChangeSet{Files: []changeset.File{file("mise.lock", 1), file("mise.toml", 1)}}},
			map[string]policy.Risk{"G6.build-scripts": "medium"},
		},
		"two triggers at different risks": {
			Input{Policy: floors, ChangeSet: changeset.ChangeSet{Files: []changeset.File{file(".github/workflows/ci.yml", 1), file("mise.toml", 1)}}},
			map[string]policy.Risk{"G1.ci-workflows": "high", "G6.build-scripts": "medium"},
		},
		"a trigger at low risk": {Input{Policy: floors, ChangeSet: changeset.ChangeSet{Files: []changeset.File{comment}}}, map[string]policy.Risk{"G6.build-scripts": "low"}},
		"a floor and a trigger": {
			Input{Policy: floors, ChangeSet: changeset.ChangeSet{Files: []changeset.File{file("internal/a.go", 1), file("mise.toml", 1)}}},
			map[string]policy.Risk{"G6.build-scripts": "medium", RuleFloor: "medium"},
		},
		// The path rule fires at low for a comment-only edit, the content rule at
		// its full risk: the higher one counts.
		"one rule from two engines": {
			Input{
				Policy: floors, ChangeSet: changeset.ChangeSet{Files: []changeset.File{comment}},
				Content: Content{Findings: []triggers.Finding{
					{Rule: "G6.build-scripts", Path: "mise.toml", Line: 1, Detail: "x"},
					{Rule: "G3.lint-config", Path: "mise.toml", Line: 1, Detail: "x"},
				}},
			},
			map[string]policy.Risk{"G3.lint-config": "medium", "G6.build-scripts": "medium"},
		},
		"the AI alone, above a trigger": {
			Input{
				Policy: floors, ChangeSet: changeset.ChangeSet{Files: []changeset.File{file("mise.toml", 1)}},
				AI: AI{Enabled: true, Runs: []AIRun{{Risk: policy.RiskHigh}}},
			},
			map[string]policy.Risk{"G6.build-scripts": "medium"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Evaluate(tc.in).RuleRisks; !maps.Equal(got, tc.want) {
				t.Errorf("RuleRisks = %q, want %q", got, tc.want)
			}
		})
	}
}
