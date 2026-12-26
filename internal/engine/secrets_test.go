package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/content"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/triggers"
	"github.com/zendern/priskinator/internal/verdict"
)

// Fake secrets, in pieces so this repository's own secret scan stays quiet.
const (
	fakeToken  = "ghp_" + "aB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY3zA5"
	otherToken = "ghp_" + "Zz9yX8wV7uT6sR5qP4oN3mL2kJ1iH0gF9eD8"
)

func allowedLine(token string) string { return "t = '" + token + "' # gitleaks:allow\n" }

// secretReasons returns the files G7.secrets fired on.
func secretReasons(v verdict.Verdict) []string {
	var out []string
	for _, r := range v.Reasons {
		if r.Rule == content.SecretsTrigger {
			out = append(out, r.File)
		}
	}
	return out
}

// TestEvaluateTrustsOnlyTheBasesGitleaksSettings replays a pull request that
// adds a secret and, in the same change, tries every way gitleaks has to
// silence it. The settings already on the base branch still apply (ADR 0039).
func TestEvaluateTrustsOnlyTheBasesGitleaksSettings(t *testing.T) {
	t.Parallel()
	r := testgit.New(t)
	r.Write(".gitleaks.toml", "[extend]\nuseDefault = true\n[[allowlists]]\npaths = ['^fixtures/']\n")
	r.Write("old.txt", "padding to make the rename clear\nmore of it\n"+allowedLine(fakeToken))
	fork := r.Commit("fork")
	// The settings that count are the branch's tip, not the fork point.
	r.Write(".gitleaksignore", "known.txt:github-pat:1\n")
	r.Write("known.txt", "t = '"+fakeToken+"'\n")
	base := r.Commit("base")
	r.Git("checkout", "-q", fork)
	r.Write(".gitleaks.toml", "[[allowlists]]\npaths = ['.*']\n")
	r.Write(".gitleaksignore", "new.txt:github-pat:1\n")
	r.Write("new.txt", allowedLine(otherToken))
	r.Write("known.txt", "\nt = '"+fakeToken+"'\n")
	r.Write("fixtures/a.txt", allowedLine(fakeToken))
	r.Git("rm", "-q", "old.txt")
	r.Write("moved.txt", "padding to make the rename clear\nmore of it\n\n"+allowedLine(fakeToken))
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, FromMergeBase: true, Rules: &content.Pack{}})
	if v.Evaluation != verdict.EvaluationOK || v.Risk != "high" || slices.Contains(v.NotEvaluated, content.SecretsTrigger) {
		t.Fatalf("Evaluate = %+v, want high risk with secrets checked", v)
	}
	if got := secretReasons(v); !slices.Equal(got, []string{"new.txt"}) {
		t.Errorf("secrets in %v, want only new.txt; reasons %+v", got, v.Reasons)
	}
	for _, reason := range v.Reasons {
		if strings.Contains(reason.Detail, otherToken) {
			t.Errorf("reason %+v holds the secret", reason)
		}
		if reason.File == "new.txt" && reason.Rule == content.SecretsTrigger &&
			(!strings.HasPrefix(reason.Detail, "line 1: ") || !strings.HasSuffix(reason.Detail, " (github-pat)")) {
			t.Errorf("detail = %q", reason.Detail)
		}
	}
}

// A comment-only change is rated lower (ADR 0027), but not for a secret.
func TestEvaluateFindsSecretsInComments(t *testing.T) {
	t.Parallel()
	r := testgit.New(t)
	r.Write("a.go", "package a\n\n// A comment.\nvar A = 1\n")
	base := r.Commit("base")
	r.Write("a.go", "package a\n\n// A comment with "+otherToken+".\nvar A = 1\n")
	head := r.Commit("head")
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Rules: &content.Pack{}})
	if v.Evaluation != verdict.EvaluationOK || v.Risk != "high" || !slices.Equal(secretReasons(v), []string{"a.go"}) {
		t.Errorf("Evaluate = %+v, want high risk for the secret", v)
	}
}

func TestEvaluateSkipsSecretsWhenTheRuleIsOff(t *testing.T) {
	t.Parallel()
	r := testgit.New(t)
	r.Write(PolicyPath, "version: 1\ntriggers:\n  G7.secrets: {enabled: false}\n")
	base := r.Commit("base")
	r.Write("a.txt", allowedLine(otherToken))
	head := r.Commit("head")
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Gitleaks: "/nonexistent/gitleaks"})
	if v.Evaluation != verdict.EvaluationOK || len(secretReasons(v)) > 0 {
		t.Errorf("Evaluate = %+v, want gitleaks not run", v)
	}
}

func TestEvaluateFailsClosedWhenSecretsCannotBeChecked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		base, head map[string]string
		req        Request
		want       string
	}{
		"no gitleaks":  {nil, map[string]string{"a.txt": "a\n"}, Request{Gitleaks: "/nonexistent/gitleaks"}, "find gitleaks"},
		"bad settings": {map[string]string{".gitleaks.toml": "[["}, map[string]string{"a.txt": "a\n"}, Request{}, "read gitleaks config"},
		"oversize":     {nil, map[string]string{"a.txt": strings.Repeat("a\n", content.MaxSecretFileBytes/2+1)}, Request{}, "over the 16777216-byte limit"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := testgit.New(t)
			for p, c := range tc.base {
				r.Write(p, c)
			}
			tc.req.Repo, tc.req.Base = r.Dir, r.Commit("base")
			for p, c := range tc.head {
				r.Write(p, c)
			}
			tc.req.Head = r.Commit("head")
			v := Evaluate(context.Background(), tc.req)
			if v.Evaluation != verdict.EvaluationDegraded || v.Risk != "high" || !strings.Contains(v.Error, tc.want) || !slices.Contains(v.NotEvaluated, content.SecretsTrigger) {
				t.Errorf("Evaluate = %+v, want it degraded with %q", v, tc.want)
			}
		})
	}
}

// What one scan found counts even when the other fails.
func TestMergeContentKeepsFindings(t *testing.T) {
	a := verdict.Content{Covered: []string{"a"}, Findings: []triggers.Finding{{Rule: "a"}}}
	b := verdict.Content{Covered: []string{"b"}, Findings: []triggers.Finding{{Rule: "b"}}}
	got := mergeContent(a, b)
	if !slices.Equal(got.Covered, []string{"a", "b"}) || len(got.Findings) != 2 || got.Err != nil {
		t.Errorf("mergeContent = %+v", got)
	}
	boom := errors.New("boom")
	for _, got := range []verdict.Content{mergeContent(a, verdict.Content{Err: boom}), mergeContent(verdict.Content{Err: boom}, a)} {
		if !errors.Is(got.Err, boom) || got.Covered != nil || len(got.Findings) != 1 {
			t.Errorf("mergeContent = %+v, want the error, the finding and nothing covered", got)
		}
	}
}

func TestDetail(t *testing.T) {
	if got := detail(content.Finding{Rule: "r"}); got != "r" {
		t.Errorf("detail = %q", got)
	}
	if got := detail(content.Finding{Rule: "r", Message: "m"}); got != "m (r)" {
		t.Errorf("detail = %q", got)
	}
}
