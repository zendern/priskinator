package engine

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

func TestEvaluateAppliesTheBaseWaiversOnly(t *testing.T) {
	waiver := func(days int) string {
		return fmt.Sprintf("version: 1\nwaivers:\n  - {id: W-1, rule: G6.build-scripts, paths: [Makefile], justification: j, owner: o, expires: %s}\n",
			time.Now().UTC().AddDate(0, 0, days).Format(time.DateOnly))
	}
	fires := func(v verdict.Verdict) bool { return slices.Contains(v.Triggers, "G6.build-scripts") }

	r := testgit.New(t)
	before := r.Commit("no policy")
	r.Write("Makefile", "all:\n")
	r.Write(PolicyPath, waiver(30))
	added := r.Commit("waive its own change")
	if v := Evaluate(t.Context(), Request{Repo: r.Dir, Base: before, Head: added}); !fires(v) || !slices.Contains(v.Triggers, verdict.TriggerPolicyLoosening) {
		t.Errorf("triggers %v, want the rule to fire and the new waiver called out", v.Triggers)
	}
	r.Write("Makefile", "all: build\n")
	later := r.Commit("later change")
	req := Request{Repo: r.Dir, Base: added, Head: later}
	if v := Evaluate(t.Context(), req); fires(v) || v.EvaluationFailed() {
		t.Errorf("triggers %v (error %q), want the rule waived", v.Triggers, v.Error)
	}
	req.Now = time.Now().AddDate(0, 0, 32)
	if v := Evaluate(t.Context(), req); !fires(v) {
		t.Errorf("triggers %v, want the rule back after the waiver expired", v.Triggers)
	}
}
