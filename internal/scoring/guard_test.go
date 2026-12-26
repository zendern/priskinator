package scoring

import (
	"fmt"
	"slices"
	"testing"

	"github.com/zendern/priskinator/internal/policy"
)

// trackedFiles returns n SVG files under dir, named f0.svg, f1.svg and so on.
func trackedFiles(dir string, n int) []string {
	return named(dir, ".svg", n)
}

func named(dir, ext string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s/f%d%s", dir, i, ext)
	}
	return out
}

func resolve(t *testing.T, org, repo string) *policy.Result {
	t.Helper()
	var o []byte
	if org != "" {
		o = []byte(org)
	}
	res, err := policy.Resolve(o, []byte(repo))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func messages(ws []policy.Weakening) []string {
	var out []string
	for _, w := range ws {
		out = append(out, fmt.Sprintf("%s %s %t", w.Path, w.Message, w.Applied))
	}
	return out
}

// 30 asset files and 70 source files: assets are 30% of the repository.
func repo100() []string {
	return append(trackedFiles("assets", 30), trackedFiles("src", 70)...)
}

func TestGuardAdmitsExclusionsWithinTheShare(t *testing.T) {
	res := resolve(t, "", "version: 1\nscoring: {exclude_paths: [\"assets/**\"]}\n")
	gen := Guard(res, ParseAttributes([]byte("docs/** linguist-generated\n")), repo100())
	if !slices.Equal(res.RepoExcludes, []string{"assets/**"}) || !slices.Contains(res.Policy.Scoring.ExcludePaths, "assets/**") {
		t.Errorf("RepoExcludes %v, exclude_paths %v", res.RepoExcludes, res.Policy.Scoring.ExcludePaths)
	}
	if !gen.Matches("docs/a.md") || len(res.Triggers) != 0 {
		t.Errorf("marks %v, triggers %v", gen, res.Triggers)
	}
}

func TestGuardRefusesWhatCoversTooMuch(t *testing.T) {
	org := "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 25}}\n"
	t.Run("a repo pattern", func(t *testing.T) {
		res := resolve(t, org, "version: 1\nscoring: {exclude_paths: [\"assets/**\", \"src/f1.svg\"]}\n")
		Guard(res, Generated{}, repo100())
		if !slices.Equal(res.RepoExcludes, []string{"src/f1.svg"}) || slices.Contains(res.Policy.Scoring.ExcludePaths, "assets/**") {
			t.Errorf("RepoExcludes %v, exclude_paths %v", res.RepoExcludes, res.Policy.Scoring.ExcludePaths)
		}
		want := []string{
			"/scoring/exclude_paths excludes paths the baseline scores: src/f1.svg true",
			"/scoring/exclude_paths refuses assets/**: with it, the repository's exclusions cover 30 of the 100 files tracked at the base commit (30%), over the 25% limit false",
		}
		if got := messages(res.Weakenings); !slices.Equal(got, want) {
			t.Errorf("weakenings\n%q\nwant\n%q", got, want)
		}
		if !slices.Equal(res.Triggers, []string{policy.TriggerPolicyWeakeningAttempt}) {
			t.Errorf("triggers = %v", res.Triggers)
		}
	})
	t.Run("patterns together", func(t *testing.T) {
		// 20 and 10 files: each alone fits 25%, both together don't.
		res := resolve(t, "", "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 25}, exclude_paths: [\"assets/f1*\", \"assets/f2*\"]}\n")
		Guard(res, Generated{}, append(trackedFiles("assets", 30), trackedFiles("src", 70)...))
		// assets/f1* is f1 and f10-f19 (11 files); assets/f2* is f2 and f20-f29 (11 files).
		if !slices.Equal(res.RepoExcludes, []string{"assets/f1*", "assets/f2*"}) {
			t.Errorf("RepoExcludes = %v", res.RepoExcludes)
		}
		res = resolve(t, "", "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 15}, exclude_paths: [\"assets/f1*\", \"assets/f2*\"]}\n")
		Guard(res, Generated{}, repo100())
		if !slices.Equal(res.RepoExcludes, []string{"assets/f1*"}) {
			t.Errorf("RepoExcludes = %v, want only the first within 15%%", res.RepoExcludes)
		}
		if got := messages(res.Weakenings); !slices.Contains(got, "/scoring/exclude_paths refuses assets/f2*: with it, the repository's exclusions cover 22 of the 100 files tracked at the base commit (22%), over the 15% limit false") {
			t.Errorf("weakenings = %q", got)
		}
	})
	t.Run("a mark, which counts before repo patterns", func(t *testing.T) {
		res := resolve(t, org, "version: 1\nscoring: {exclude_paths: [\"src/f1.svg\"]}\n")
		marks := ParseAttributes([]byte("assets/** linguist-generated\nsrc/f1*.svg linguist-vendored\nsrc/f15.svg -linguist-vendored\n"))
		gen := Guard(res, marks, repo100())
		if gen.Matches("assets/f1.svg") || !gen.Matches("src/f12.svg") || gen.Matches("src/f15.svg") {
			t.Errorf("marks after the guard = %+v", gen)
		}
		want := []string{
			"/scoring/exclude_paths excludes paths the baseline scores: src/f1.svg true",
			".gitattributes ignores the linguist-generated or linguist-vendored mark on assets/**: with it, the repository's exclusions cover 30 of the 100 files tracked at the base commit (30%), over the 25% limit false",
		}
		if got := messages(res.Weakenings); !slices.Equal(got, want) {
			t.Errorf("weakenings\n%q\nwant\n%q", got, want)
		}
		// src/f1*.svg covers f1 and f10-f19 but f15, so 10 files; the repo
		// pattern src/f1.svg adds nothing.
		if !slices.Equal(res.RepoExcludes, []string{"src/f1.svg"}) {
			t.Errorf("RepoExcludes = %v", res.RepoExcludes)
		}
	})
	t.Run("the share rounds up", func(t *testing.T) {
		res := resolve(t, "", "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 0}, exclude_paths: [\"a\"]}\n")
		Guard(res, Generated{}, append([]string{"a"}, trackedFiles("src", 199)...))
		if got := messages(res.Weakenings); !slices.Contains(got, "/scoring/exclude_paths refuses a: with it, the repository's exclusions cover 1 of the 200 files tracked at the base commit (1%), over the 0% limit false") {
			t.Errorf("weakenings = %q", got)
		}
	})
}

func TestGuardRefusesACatchAllMark(t *testing.T) {
	res := resolve(t, "", "version: 1\n")
	tracked := append(trackedFiles("assets", 30), named("src", ".go", 70)...)
	gen := Guard(res, ParseAttributes([]byte("* linguist-generated\n*.svg linguist-generated\n")), tracked)
	if gen.Matches("src/x.go") || !gen.Matches("src/x.svg") {
		t.Errorf("marks after the guard = %+v", gen)
	}
	want := []string{".gitattributes ignores the linguist-generated or linguist-vendored mark on **/*: it names no directory, file name or extension, so it matches every path false"}
	if got := messages(res.Weakenings); !slices.Equal(got, want) {
		t.Errorf("weakenings %q, want %q", got, want)
	}
}

func TestGuardLeavesTrustedExclusionsAlone(t *testing.T) {
	// The org's own exclusion covers everything and is neither judged nor
	// counted against the repo's share.
	res := resolve(t, "version: 1\nscoring: {exclude_paths: [\"src/**\"], exclude_limits: {max_excluded_percent: 30}}\n", "version: 1\n")
	Guard(res, ParseAttributes([]byte("assets/** linguist-generated\n")), repo100())
	if len(res.Weakenings) != 0 || !slices.Contains(res.Policy.Scoring.ExcludePaths, "src/**") {
		t.Errorf("weakenings %+v, exclude_paths %v", res.Weakenings, res.Policy.Scoring.ExcludePaths)
	}

	// With no share set, breadth is not limited, and with no tracked files
	// nothing is covered.
	res = resolve(t, "", "version: 1\nscoring: {exclude_paths: [\"assets/**\"]}\n")
	res.Policy.Scoring.ExcludeLimits.MaxExcludedPercent = nil
	Guard(res, Generated{}, repo100())
	if !slices.Equal(res.RepoExcludes, []string{"assets/**"}) {
		t.Errorf("no share: RepoExcludes = %v", res.RepoExcludes)
	}
	res = resolve(t, "", "version: 1\nscoring: {exclude_limits: {max_excluded_percent: 0}, exclude_paths: [\"assets/**\"]}\n")
	Guard(res, Generated{}, nil)
	if !slices.Equal(res.RepoExcludes, []string{"assets/**"}) {
		t.Errorf("no tracked files: RepoExcludes = %v", res.RepoExcludes)
	}
}
