package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

// writeCards writes n generated card images under assets/cards.
func writeCards(r *testgit.Repo, n int, body string) {
	for i := range n {
		r.Write(fmt.Sprintf("assets/cards/c%d.svg", i), body)
	}
}

func hasReason(v verdict.Verdict, rule, file, detail string) bool {
	return slices.ContainsFunc(v.Reasons, func(r verdict.Reason) bool {
		return r.Rule == rule && r.File == file && strings.Contains(r.Detail, detail)
	})
}

// Cards the base's .gitattributes marks as generated stay out of size and
// spread, as #139's 120 SVG cards would (issue #160).
func TestEvaluateLeavesMarkedCardsOutOfScoring(t *testing.T) {
	r := testgit.New(t)
	r.Write(".gitattributes", "assets/cards/** linguist-generated\n")
	r.Write("main.go", "package main\n")
	base := r.Commit("base")
	writeCards(r, 30, "<svg/>\n")
	head := r.Commit("cards")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.EvaluationFailed() || v.Score == nil || len(v.Score.Excluded) != 30 {
		t.Fatalf("verdict = %+v, want the 30 cards excluded", v)
	}
	if v.Score.Points != 0 || slices.Contains(v.Triggers, policy.TriggerPolicyWeakeningAttempt) {
		t.Errorf("points %d, triggered %v; want no points and no refusal", v.Score.Points, v.Triggers)
	}
}

// Breadth is judged against the base commit's tracked files: once cards are
// most of the repository, marking them all generated is refused.
func TestEvaluateRefusesExclusionsThatCoverTooMuch(t *testing.T) {
	r := testgit.New(t)
	r.Write(".gitattributes", "assets/cards/** linguist-generated\n")
	r.Write(PolicyPath, "version: 1\nscoring:\n  exclude_paths: [\"**\", \"docs/**\"]\n")
	r.Write("main.go", "package main\n")
	writeCards(r, 30, "<svg/>\n")
	base := r.Commit("base")
	writeCards(r, 30, "<svg>v2</svg>\n")
	head := r.Commit("regenerate")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.EvaluationFailed() || v.Score == nil {
		t.Fatalf("verdict = %+v", v)
	}
	if len(v.Score.Excluded) != 0 || !slices.Contains(v.Triggers, policy.TriggerPolicyWeakeningAttempt) {
		t.Errorf("excluded %v, triggered %v; want the cards scored and the refusal fired", v.Score.Excluded, v.Triggers)
	}
	if !hasReason(v, policy.TriggerPolicyWeakeningAttempt, ".gitattributes", "mark on assets/cards/**: with it, the repository's exclusions cover 30 of the 33 files") {
		t.Errorf("reasons %+v, want the refused mark", v.Reasons)
	}
	if !hasReason(v, policy.TriggerPolicyWeakeningAttempt, "/scoring/exclude_paths", "refuses **: it names no directory") {
		t.Errorf("reasons %+v, want the refused catch-all", v.Reasons)
	}
	if slices.Contains(v.Triggers, verdict.TriggerPolicyLoosening) {
		t.Errorf("reasons %+v: the policy is unchanged, so nothing is a new loosening", v.Reasons)
	}
}

// A change that adds or widens an exclusion is called out on that change,
// judged against the base policy, and one that removes an exclusion is not.
func TestEvaluateCallsOutANewExclusion(t *testing.T) {
	r := testgit.New(t)
	r.Write(PolicyPath, "version: 1\nscoring:\n  exclude_paths: [\"docs/**\", \"gen/**\"]\n")
	r.Write("main.go", "package main\n")
	base := r.Commit("base")
	r.Write(PolicyPath, "version: 1\nscoring:\n  exclude_paths: [\"docs/**\", \"gen/**\", \"assets/**\"]\n")
	added := r.Commit("add")
	r.Git("checkout", "-q", base)
	r.Write(PolicyPath, "version: 1\nscoring:\n  exclude_paths: [\"docs/**\"]\n")
	removed := r.Commit("remove")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: added})
	if !hasReason(v, verdict.TriggerPolicyLoosening, "/scoring/exclude_paths", "excludes paths the baseline scores: assets/**") {
		t.Errorf("added exclusion: reasons %+v", v.Reasons)
	}
	if hasReason(v, verdict.TriggerPolicyLoosening, "/scoring/exclude_paths", "docs/**") {
		t.Errorf("added exclusion: reasons %+v call out an exclusion the base already has", v.Reasons)
	}
	v = Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: removed})
	if slices.Contains(v.Triggers, verdict.TriggerPolicyLoosening) {
		t.Errorf("removed exclusion: triggered %v, reasons %+v", v.Triggers, v.Reasons)
	}
}

// A head policy is held to the base's tracked files too, so a refused
// exclusion on the head is reported the way the base would report it.
func TestEvaluateGuardsTheHeadPolicy(t *testing.T) {
	r := testgit.New(t)
	r.Write("main.go", "package main\n")
	writeCards(r, 3, "<svg/>\n")
	base := r.Commit("base")
	r.Write(PolicyPath, "version: 1\nscoring:\n  exclude_paths: [\"assets/**\"]\n")
	head := r.Commit("exclude cards")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if !hasReason(v, verdict.TriggerPolicyLoosening, "/scoring/exclude_paths", "refuses assets/**: with it, the repository's exclusions cover 3 of the 4 files") {
		t.Errorf("reasons %+v, want the head's refused exclusion", v.Reasons)
	}
}

func TestEvaluateFailsClosedWhenTrackedFilesCannotBeListed(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.txt", "a\n")
	base := r.Commit("base")
	r.Write("a.txt", "b\n")
	head := r.Commit("head")
	_, err := evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Git: fakeGit(t, "--name-only")}, &verdict.Inputs{})
	if err == nil || !strings.Contains(err.Error(), "list files at") {
		t.Errorf("error = %v, want the listing failure", err)
	}
}
