package changeset

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
)

func TestBlame(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.go", "one\ntwo\nthree\nfour\n")
	first := r.Commit("first")
	r.Write("a.go", "one\nTWO\nthree\nfour\n")
	second := r.Commit("second")
	r.Git("checkout", "-q", "-b", "topic")
	r.Write("a.go", "one\nTWO\nTHREE\nfour\n")
	r.Commit("on the topic branch")
	r.Git("checkout", "-q", "main")
	r.Git("merge", "-q", "--no-ff", "-m", "merge", "topic")
	merge := r.Git("rev-parse", "HEAD")
	// A repository can't hide a commit from the blame.
	r.Write(".ignore-revs", second+"\n")
	r.Git("config", "blame.ignoreRevsFile", ".ignore-revs")

	for name, tc := range map[string]struct {
		since string
		lines []int
		want  []string
	}{
		"every line":        {first, []int{4, 3, 2, 1}, []string{first, second, merge}},
		"one line":          {first, []int{2}, []string{second}},
		"merged branch":     {first, []int{3}, []string{merge}},
		"older than since":  {second, []int{1, 3}, []string{second, merge}},
		"no lines, no read": {first, nil, nil},
	} {
		got, err := Blame(context.Background(), r.Dir, merge, tc.since, "a.go", tc.lines, Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		slices.Sort(got)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestBlameErrors(t *testing.T) {
	r := testgit.New(t)
	head := r.Commit("empty")
	for name, tc := range map[string]struct {
		commit, since string
		opts          Options
		want          string
	}{
		"no git":       {head, head, Options{Git: "/no/such/git"}, "no such file"},
		"bad commit":   {"main", head, Options{}, `"main" is not a full commit ID`},
		"bad since":    {head, "--all", Options{}, `"--all" is not a full commit ID`},
		"missing file": {head, head, Options{}, "blame gone.go"},
	} {
		if _, err := Blame(context.Background(), r.Dir, tc.commit, tc.since, "gone.go", []int{1}, tc.opts); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tc.want)
		}
	}
}

func TestLineRanges(t *testing.T) {
	for _, tc := range []struct {
		in   []int
		want []string
	}{
		{nil, nil},
		{[]int{7}, []string{"7,7"}},
		{[]int{3, 1, 2, 2, 9, 10, 12}, []string{"1,3", "9,10", "12,12"}},
	} {
		if got := lineRanges(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("lineRanges(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseBlameIgnoresFileContent(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	out := a + " 1 1 1\nauthor x\nprevious " + b + " f\n\t" + b + " 2 2 2\n" + a + " 2 2\n\tx\n"
	if got := parseBlame(out); !slices.Equal(got, []string{a}) {
		t.Errorf("got %v, want only %s", got, a)
	}
}
