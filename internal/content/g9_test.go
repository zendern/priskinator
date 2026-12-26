package content

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// loadFixtures reads every file under dir as a scan input with every line
// added.
func loadFixtures(t *testing.T, dir string) []File {
	t.Helper()
	var files []File
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		var added []int
		for i := range strings.Count(string(data), "\n") + 1 {
			added = append(added, i+1)
		}
		files = append(files, File{Path: filepath.ToSlash(rel), Content: data, Added: added})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

type hit struct {
	path, rule string
	line       int
}

func scanHits(t *testing.T, pack Pack, files []File) []hit {
	t.Helper()
	found, err := Scan(context.Background(), pack, files, Options{Binary: astGrep(t)})
	if err != nil {
		t.Fatal(err)
	}
	var out []hit
	for _, f := range found {
		out = append(out, hit{f.Path, f.Rule, f.Line})
	}
	return out
}

// TestG9Rules checks each G9 rule against testdata/g9: every line marked
// "fires" matches, and the same text in a string, a plain comment or a file
// the rule doesn't cover does not (ADR 0006, #25).
func TestG9Rules(t *testing.T) {
	pack, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	g9 := pack.Select(func(trigger string) bool { return strings.HasPrefix(trigger, "G9.") })
	got := scanHits(t, g9, loadFixtures(t, "testdata/g9"))
	want := []hit{
		{".github/workflows/ci.yml", "ci-continue-on-error", 3},
		{".github/workflows/ci.yml", "ci-continue-on-error", 6},
		{".github/workflows/ci.yml", "ci-if-false", 8},
		{".github/workflows/ci.yml", "ci-run-hatch", 12},
		{".github/workflows/ci.yml", "ci-run-hatch", 15},
		{".github/workflows/ci.yml", "ci-run-hatch", 18},
		{".gitlab-ci.yml", "ci-continue-on-error", 3},
		{".gitlab-ci.yml", "ci-run-hatch", 6},
		{".gitlab-ci.yml", "ci-run-hatch", 8},
		{"release.sh", "shell-no-verify", 2},
		{"skip.test.js", "javascript-skip", 1},
		{"skip.test.js", "javascript-skip", 2},
		{"skip.test.js", "javascript-suppression", 3},
		{"skip.test.ts", "typescript-skip", 1},
		{"skip.test.ts", "typescript-skip", 2},
		{"skip.test.ts", "typescript-skip", 3},
		{"skip.test.tsx", "tsx-suppression", 1},
		{"skip.test.tsx", "tsx-skip", 2},
		{"skip_test.go", "go-skip", 6},
		{"skip_test.go", "go-skip", 7},
		{"skip_test.go", "go-skip", 8},
		{"suppress.go", "go-nolint", 4},
		{"suppress.go", "go-nolint", 5},
		{"suppress.py", "python-suppression", 1},
		{"suppress.py", "python-suppression", 2},
		{"suppress.py", "python-suppression", 3},
		{"suppress.py", "python-suppression", 4},
		{"suppress.ts", "typescript-suppression", 1},
		{"suppress.ts", "typescript-suppression", 3},
		{"suppress.ts", "typescript-suppression", 5},
		{"test_skip.py", "python-skip", 5},
		{"test_skip.py", "python-skip", 7},
		{"test_skip.py", "python-skip", 10},
		{"test_skip.py", "python-skip", 17},
		{"test_skip.py", "python-skip", 19},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("G9 matches:\n%v\nwant\n%v", got, want)
	}
	for _, r := range g9.Rules {
		covered := false
		for _, h := range want {
			covered = covered || h.rule == r.ID
		}
		if !covered {
			t.Errorf("rule %s has no positive case in testdata/g9", r.ID)
		}
	}
}
