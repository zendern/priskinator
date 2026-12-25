package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

const (
	loosePolicy = "version: 1\nlimits:\n  max_changed_files: 9000\n"
	tightPolicy = "version: 1\nlimits:\n  max_changed_files: 7000\n"
)

// diverged builds a repository whose main moved after change branched off:
// main tightened the policy and added main.txt; change added change.txt and,
// when headPolicy is not empty, replaced the policy.
func diverged(t *testing.T, headPolicy string) (r *testgit.Repo, fork, base, head string) {
	t.Helper()
	r = testgit.New(t)
	r.Write(PolicyPath, loosePolicy)
	fork = r.Commit("fork")
	r.Git("checkout", "-q", "-b", "change")
	r.Write("change.txt", "change\n")
	if headPolicy != "" {
		r.Write(PolicyPath, headPolicy)
	}
	head = r.Commit("change")
	r.Git("checkout", "-q", "main")
	r.Write(PolicyPath, tightPolicy)
	r.Write("main.txt", "main\n")
	base = r.Commit("main moved")
	return r, fork, base, head
}

func policyReasons(v verdict.Verdict) []verdict.Reason {
	return slices.DeleteFunc(slices.Clone(v.Reasons), func(r verdict.Reason) bool {
		return r.Rule != verdict.TriggerPolicyLoosening
	})
}

func TestEvaluateFromTheMergeBase(t *testing.T) {
	r, fork, base, head := diverged(t, "")
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, FromMergeBase: true})
	if v.EvaluationFailed() {
		t.Fatalf("Evaluate = %+v, want a computed verdict", v)
	}
	if v.Inputs.Base != base || v.Inputs.MergeBase != fork || v.Inputs.Head != head {
		t.Errorf("Inputs = %+v, want base %s, merge base %s and head %s", v.Inputs, base, fork, head)
	}
	if want := fileHash([]byte(tightPolicy), true); v.Inputs.RepoPolicySHA256 != want {
		t.Errorf("repo policy = %s, want the base's own, %s", v.Inputs.RepoPolicySHA256, want)
	}
	if !slices.ContainsFunc(v.Score.Factors, func(f scoring.Factor) bool { return f.Name == "size" && f.Value == 1 }) {
		t.Errorf("factors = %+v, want only change.txt's one line counted", v.Score.Factors)
	}
	// The branch still holds the old policy, which it never touched.
	if got := policyReasons(v); len(got) != 0 {
		t.Errorf("reasons = %+v, want no loosening for a policy the change left alone", got)
	}
}

func TestEvaluateFromTheMergeBaseReportsLoosenings(t *testing.T) {
	r, _, base, head := diverged(t, "version: 1\nlimits:\n  max_changed_files: 8000\n")
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, FromMergeBase: true})
	got := policyReasons(v)
	if len(got) != 1 || got[0].File != "/limits/max_changed_files" || !strings.Contains(got[0].Detail, "8000") {
		t.Errorf("reasons = %+v, want the change's own 8000 called out", got)
	}
}

func TestEvaluateFromTheMergeBaseFailsClosed(t *testing.T) {
	r, fork, base, head := diverged(t, "")
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, FromMergeBase: true, Git: fakeGit(t, "merge-base")})
	if !v.EvaluationFailed() || !strings.Contains(v.Error, "merge base of") || v.Inputs.MergeBase != "" {
		t.Errorf("Evaluate = %+v, want a failed verdict", v)
	}
	// The merge base's own policy is read last, after the base's and head's.
	v = Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, FromMergeBase: true, Git: fakeGit(t, "ls-tree -z --full-tree "+fork)})
	if !v.EvaluationFailed() || !strings.Contains(v.Error, "look up "+PolicyPath) || v.Inputs.MergeBase != fork {
		t.Errorf("Evaluate = %+v, want a failed verdict naming the merge base", v)
	}
}

func TestEvaluateWithoutFromMergeBase(t *testing.T) {
	r, _, base, head := diverged(t, "")
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.EvaluationFailed() || v.Inputs.MergeBase != "" || len(policyReasons(v)) == 0 {
		t.Errorf("Evaluate = %+v, want the two commits compared directly", v)
	}
}

// A stacked pull request is measured from the one below it, but judged by the
// policy of the branch the stack is based on.
func TestEvaluateFromTheParent(t *testing.T) {
	r, _, base, parent := diverged(t, "")
	r.Git("checkout", "-q", "change")
	r.Write("above.txt", "one\ntwo\n")
	head := r.Commit("above")
	req := Request{Repo: r.Dir, Base: base, Parent: parent, Head: head, FromMergeBase: true}
	v := Evaluate(context.Background(), req)
	if v.EvaluationFailed() || v.Inputs.Base != base || v.Inputs.MergeBase != parent {
		t.Fatalf("Evaluate = %+v, want a verdict measured from %s", v, parent)
	}
	if want := fileHash([]byte(tightPolicy), true); v.Inputs.RepoPolicySHA256 != want {
		t.Errorf("repo policy = %s, want the base's own, %s", v.Inputs.RepoPolicySHA256, want)
	}
	if !slices.ContainsFunc(v.Score.Factors, func(f scoring.Factor) bool { return f.Name == "size" && f.Value == 2 }) {
		t.Errorf("factors = %+v, want only above.txt's two lines counted", v.Score.Factors)
	}
	req.Parent = strings.Repeat("a", 40)
	if v := Evaluate(context.Background(), req); !v.EvaluationFailed() || v.Inputs.MergeBase != "" {
		t.Errorf("Evaluate = %+v, want a failed verdict for a missing parent", v)
	}
}
