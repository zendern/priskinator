package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/content"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

// TestEvaluateRunsTheSupplyChainChecks replays a pull request that adds a
// dependency and an install hook, renames a Dockerfile while changing its
// base image, and deletes a manifest (ADR 0036, #27).
func TestEvaluateRunsTheSupplyChainChecks(t *testing.T) {
	r := testgit.New(t)
	r.Write("web/package.json", "{\n  \"dependencies\": {\n    \"react\": \"^18\"\n  }\n}\n")
	r.Write("svc/Dockerfile", "FROM golang:1.25\nRUN go build ./...\nCOPY . /app\n")
	r.Write("old/requirements.txt", "requests\n")
	base := r.Commit("base")
	r.Write("web/package.json", "{\n  \"scripts\": {\"postinstall\": \"node x.js\"},\n  \"dependencies\": {\n    \"react\": \"^19\",\n    \"left-pad\": \"1\"\n  }\n}\n")
	r.Git("mv", "svc/Dockerfile", "svc/Dockerfile.prod")
	r.Write("svc/Dockerfile.prod", "FROM golang:1.26\nRUN go build ./...\nCOPY . /app\n")
	r.Git("rm", "-q", "old/requirements.txt")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationOK {
		t.Fatalf("Evaluate = %+v, want a computed verdict", v)
	}
	for _, rule := range content.SupplyChainRules {
		if slices.Contains(v.NotEvaluated, rule) {
			t.Errorf("NotEvaluated = %v lists %s", v.NotEvaluated, rule)
		}
	}
	want := []verdict.Reason{
		{Rule: "G8.base-image", File: "svc/Dockerfile.prod", Detail: "line 1: base image golang:1.26"},
		{Rule: "G8.install-hooks", File: "web/package.json", Detail: "line 2: install hook postinstall added or changed"},
		{Rule: "G8.new-dependency", File: "web/package.json", Detail: "line 5: new direct dependency left-pad"},
	}
	var got []verdict.Reason
	for _, reason := range v.Reasons {
		if strings.HasPrefix(reason.Rule, "G8.") {
			got = append(got, reason)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("G8 reasons =\n%+v\nwant\n%+v", got, want)
	}
}

func TestEvaluateFailsClosedOnABadManifest(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.go", "package a\n")
	base := r.Commit("base")
	r.Write("package.json", "{ not json\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationDegraded || !strings.Contains(v.Error, "read package.json") {
		t.Fatalf("Evaluate = %+v, want an unreadable manifest to fail closed", v)
	}
}

func TestEvaluateFailsClosedOnAnOversizeManifest(t *testing.T) {
	r := testgit.New(t)
	r.Write("requirements.txt", "requests\n")
	base := r.Commit("base")
	r.Write("requirements.txt", "requests\n#"+strings.Repeat("x", content.MaxFileBytes)+"\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationDegraded || !strings.Contains(v.Error, "limit") {
		t.Fatalf("Evaluate = %+v, want an oversize manifest to fail closed", v)
	}
}

func TestSupplyChainSkipsDisabledRulesAndOddFiles(t *testing.T) {
	r := testgit.New(t)
	r.Write("package.json", "{}\n")
	base := r.Commit("base")
	r.Write("package.json", "{\"dependencies\": {\"a\": \"1\"}, \"scripts\": {\"prepare\": \"x\"}}\n")
	r.Write("web/.keep", "")
	r.Symlink("../package.json", "web/package.json")
	head := r.Commit("head")

	res := resolvedFor(t, "version: 1\ntriggers:\n  G8.new-dependency: {enabled: false}\n")
	cs, err := changeset.FromGit(context.Background(), r.Dir, base, head, changeset.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := supplyChain(context.Background(), Request{Repo: r.Dir}, res, cs, changeset.Options{})
	if got.Err != nil || slices.Contains(got.Covered, "G8.new-dependency") || len(got.Findings) != 1 || got.Findings[0].Rule != "G8.install-hooks" {
		t.Fatalf("supplyChain = %+v, want only the install hook from the regular file", got)
	}
	off := resolvedFor(t, "version: 1\ntriggers:\n  G8.new-dependency: {enabled: false}\n  G8.install-hooks: {enabled: false}\n  G8.base-image: {enabled: false}\n  G8.registry-config: {enabled: false}\n")
	if got := supplyChain(context.Background(), Request{Repo: r.Dir}, off, cs, changeset.Options{}); got.Err != nil || got.Covered != nil || got.Findings != nil {
		t.Fatalf("supplyChain with every rule off = %+v", got)
	}
}

func TestMergeContent(t *testing.T) {
	a := verdict.Content{Covered: []string{"G9.x", "G7.y"}, Findings: nil}
	b := verdict.Content{Covered: []string{"G7.y", "G8.z"}}
	if got := mergeContent(a, b); !slices.Equal(got.Covered, []string{"G7.y", "G8.z", "G9.x"}) || got.Err != nil {
		t.Fatalf("mergeContent = %+v", got)
	}
	if got := mergeContent(a, verdict.Content{Err: errTest}); got.Err == nil || got.Covered != nil {
		t.Fatalf("mergeContent with an error = %+v", got)
	}
	if got := mergeContent(verdict.Content{Err: errTest}, b); got.Err == nil {
		t.Fatalf("mergeContent with an error first = %+v", got)
	}
}

var errTest = errors.New("test")

func resolvedFor(t *testing.T, repo string) *policy.Policy {
	t.Helper()
	res, err := policy.Resolve(nil, []byte(repo))
	if err != nil || res.ConfigErr != nil {
		t.Fatalf("Resolve = %+v, %v", res, err)
	}
	return res.Policy
}

// TestSupplyChainReadsOnlyTextManifests checks which copies supplyChain
// reads: a binary, LFS or non-manifest file is skipped without reading, so
// it can't fail the checks, and a file that didn't exist at the base has no
// base copy read, whatever its old mode says.
func TestSupplyChainReadsOnlyTextManifests(t *testing.T) {
	r := testgit.New(t)
	r.Write("README.md", "x\n")
	base := r.Commit("base")
	r.Write("package.json", "{\"dependencies\": {\"a\": \"1\"}}\n")
	head := r.Commit("head")
	res := resolvedFor(t, "version: 1\n")
	modified := changeset.File{Status: changeset.StatusModified, OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular}
	skipped := []changeset.File{
		withPath(modified, "web/package.json", func(f *changeset.File) { f.Binary = true }),
		withPath(modified, "app/package.json", func(f *changeset.File) { f.LFS = true }),
		withPath(modified, "notes.md", func(*changeset.File) {}),
	}
	added := changeset.File{Path: "package.json", Status: changeset.StatusAdded, OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular}
	cs := &changeset.ChangeSet{Base: base, Head: head, Files: append(skipped, added)}
	got := supplyChain(context.Background(), Request{Repo: r.Dir}, res, cs, changeset.Options{})
	if got.Err != nil || len(got.Findings) != 1 || got.Findings[0].Detail != "new direct dependency a" {
		t.Fatalf("supplyChain = %+v, want the skipped files left unread and the new file's dependency", got)
	}
}

func withPath(f changeset.File, path string, edit func(*changeset.File)) changeset.File {
	f.Path = path
	edit(&f)
	return f
}
