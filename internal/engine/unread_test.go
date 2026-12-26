package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/content"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

// reasonsFor returns v's reasons for one rule.
func reasonsFor(v verdict.Verdict, rule string) []verdict.Reason {
	var out []verdict.Reason
	for _, r := range v.Reasons {
		if r.Rule == rule {
			out = append(out, r)
		}
	}
	return out
}

// A file too large to read is named in the verdict, and every other file is
// still checked (ADR 0041). Each large file sorts first, so a check that
// stopped there would miss the rest.
func TestEvaluateChecksTheOtherFilesBesideALargeOne(t *testing.T) {
	t.Parallel()
	pad := strings.Repeat("x", content.MaxFileBytes)
	for name, tc := range map[string]struct {
		base, head map[string]string
		large      string
		want       verdict.Reason
		unchecked  string
	}{
		"added lines": {
			base:      map[string]string{"a.go": "package a\n", "b.go": "package a\n"},
			head:      map[string]string{"a.go": "package a\n\n//" + pad + "\n", "b.go": "package a\n\nvar y = 2 //nolint:all\n"},
			large:     "a.go",
			want:      verdict.Reason{Rule: "G9.suppressions", File: "b.go", Detail: "line 3: lint suppression (go-nolint)"},
			unchecked: "G9.suppressions",
		},
		"removed lines, large at the head": {
			base:      map[string]string{"a.py": "@login_required\ndef a():\n    pass\n", "b.py": "@login_required\ndef b():\n    pass\n"},
			head:      map[string]string{"a.py": "def a():\n    pass\n#" + pad + "\n", "b.py": "def b():\n    pass\n"},
			large:     "a.py",
			want:      verdict.Reason{Rule: "G7.security-content", File: "b.py", Detail: "removed line 1: auth guard removed (python-auth-guard-removed)"},
			unchecked: "G7.security-content",
		},
		"removed lines, large at the base": {
			base:      map[string]string{"a.py": "@login_required\ndef a():\n    pass\n#" + pad + "\n", "b.py": "@login_required\ndef b():\n    pass\n"},
			head:      map[string]string{"a.py": "def a():\n    pass\n", "b.py": "def b():\n    pass\n"},
			large:     "a.py",
			want:      verdict.Reason{Rule: "G7.security-content", File: "b.py", Detail: "removed line 1: auth guard removed (python-auth-guard-removed)"},
			unchecked: "G7.security-content",
		},
		"manifest, large at the head": {
			base:      map[string]string{"a/requirements.txt": "requests\n", "b/requirements.txt": "requests\n"},
			head:      map[string]string{"a/requirements.txt": "requests\n#" + pad + "\n", "b/requirements.txt": "requests\nleft-pad\n"},
			large:     "a/requirements.txt",
			want:      verdict.Reason{Rule: "G8.new-dependency", File: "b/requirements.txt", Detail: "line 2: new direct dependency left-pad"},
			unchecked: "G8.new-dependency",
		},
		"manifest, large at the base": {
			base:      map[string]string{"a/requirements.txt": "requests\n#" + pad + "\n", "b/requirements.txt": "requests\n"},
			head:      map[string]string{"a/requirements.txt": "requests\n", "b/requirements.txt": "requests\nleft-pad\n"},
			large:     "a/requirements.txt",
			want:      verdict.Reason{Rule: "G8.new-dependency", File: "b/requirements.txt", Detail: "line 2: new direct dependency left-pad"},
			unchecked: "G8.new-dependency",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := testgit.New(t)
			for p, c := range tc.base {
				r.Write(p, c)
			}
			base := r.Commit("base")
			for p, c := range tc.head {
				r.Write(p, c)
			}
			head := r.Commit("head")

			v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
			if v.Evaluation != verdict.EvaluationDegraded || v.Risk != "high" || v.BotEligible {
				t.Errorf("risk %s, evaluation %s; want a high, degraded verdict", v.Risk, v.Evaluation)
			}
			skipped := reasonsFor(v, verdict.TriggerContentUnavailable)
			if len(skipped) != 1 || skipped[0].File != tc.large || !strings.Contains(skipped[0].Detail, "over the 1048576-byte limit") {
				t.Errorf("content-unavailable reasons = %+v, want one naming %s", skipped, tc.large)
			}
			if got := reasonsFor(v, tc.want.Rule); !slices.Equal(got, []verdict.Reason{tc.want}) {
				t.Errorf("%s reasons = %+v, want %+v", tc.want.Rule, got, tc.want)
			}
			// The check that skipped the file isn't complete; the secret scan,
			// whose limit is higher, is.
			if !slices.Contains(v.NotEvaluated, tc.unchecked) || slices.Contains(v.NotEvaluated, content.SecretsTrigger) {
				t.Errorf("NotEvaluated = %v, want %s but not %s", v.NotEvaluated, tc.unchecked, content.SecretsTrigger)
			}
		})
	}
}

func TestEvaluateFindsSecretsBesideAFileTooLargeToScan(t *testing.T) {
	t.Parallel()
	r := testgit.New(t)
	r.Write("z.txt", "a\n")
	base := r.Commit("base")
	r.Write("a.txt", strings.Repeat("x", content.MaxSecretFileBytes)+"\n")
	r.Write("z.txt", "a\nt = "+otherToken+"\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	skipped := reasonsFor(v, verdict.TriggerContentUnavailable)
	if len(skipped) != 1 || skipped[0].File != "a.txt" {
		t.Errorf("content-unavailable reasons = %+v, want one naming a.txt", skipped)
	}
	if got := reasonsFor(v, content.SecretsTrigger); len(got) != 1 || got[0].File != "z.txt" {
		t.Errorf("secret reasons = %+v, want the one in z.txt", got)
	}
}

func TestMergeContentNamesASkippedFileOnce(t *testing.T) {
	a := verdict.Content{Unread: []verdict.UnreadFile{{Path: "a", Reason: "first"}}}
	b := verdict.Content{Covered: []string{"b"}, Unread: []verdict.UnreadFile{{Path: "a", Reason: "second"}, {Path: "b", Reason: "b"}}}
	got := mergeContent(a, b)
	want := []verdict.UnreadFile{{Path: "a", Reason: "first"}, {Path: "b", Reason: "b"}}
	if !slices.Equal(got.Unread, want) || !slices.Equal(got.Covered, []string{"b"}) {
		t.Errorf("mergeContent = %+v, want unread %+v", got, want)
	}
	if got := mergeContent(a, verdict.Content{Err: errors.New("boom")}); len(got.Unread) != 1 || got.Err == nil {
		t.Errorf("mergeContent = %+v, want the skipped file and the error", got)
	}
}
