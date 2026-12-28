package codeowners

import (
	"reflect"
	"slices"
	"testing"
)

// The cases follow the examples in GitHub's documentation of the format.
func TestPatterns(t *testing.T) {
	for pattern, tc := range map[string]struct{ in, out []string }{
		"*":             {in: []string{"a", "a/b.go", ".github/x"}},
		"*.js":          {in: []string{"a.js", "a/b/c.js", "x.js/readme"}, out: []string{"a.jsx", "a/js"}},
		"/build/logs/":  {in: []string{"build/logs/a", "build/logs/a/b"}, out: []string{"build/logs", "x/build/logs/a"}},
		"docs/*":        {in: []string{"docs/a.md"}, out: []string{"docs/a/b.md", "x/docs/a.md"}},
		"/*":            {in: []string{"a.md"}, out: []string{"docs/a.md"}},
		"apps/":         {in: []string{"apps/a", "x/apps/a/b"}, out: []string{"apps", "x/apps"}},
		"/apps/github":  {in: []string{"apps/github", "apps/github/a/b"}, out: []string{"apps/github2", "x/apps/github"}},
		"**/logs":       {in: []string{"logs/a", "build/logs/a", "deeply/nested/logs/a/b"}, out: []string{"blogs/a"}},
		"/docs/**/*.md": {in: []string{"docs/a.md", "docs/a/b/c.md"}, out: []string{"docs/a.txt"}},
		"file?.txt":     {in: []string{"file1.txt", "a/file2.txt"}, out: []string{"file.txt"}},
		`a\ b/c`:        {in: []string{"a b/c"}, out: []string{"a/c", "b/c"}},
		"[ab].go":       {in: []string{"[ab].go"}, out: []string{"a.go"}},
		"{a,b}.go":      {in: []string{"{a,b}.go"}, out: []string{"a.go"}},
		`x\y`:           {in: []string{`x\y`}, out: []string{"xy"}},
		`x\\y`:          {in: []string{`x\\y`}, out: []string{`x\y`}},
		"a#b":           {in: []string{"a#b"}, out: []string{"a"}},
		"Case":          {in: []string{"Case"}, out: []string{"case"}},
	} {
		f := Parse([]byte(pattern + " @o\n"))
		for _, p := range tc.in {
			if !slices.Equal(f.Owners(p), []string{"@o"}) {
				t.Errorf("%q does not match %q", pattern, p)
			}
		}
		for _, p := range tc.out {
			if f.Owners(p) != nil {
				t.Errorf("%q matches %q", pattern, p)
			}
		}
	}
}

func TestParse(t *testing.T) {
	f := Parse([]byte("# comment\r\n\r\n" +
		"*\t@all  dev@example.com # inline @not-me\r\n" +
		"  /src/ @o/core.team @a_b\n" +
		"/src/free\n" +
		"/src/bad @ok not-an-owner\n" +
		"/src/bad @\n/src/bad @o/..\n" +
		"/last @end"))
	for path, want := range map[string][]string{
		"readme":     {"@all", "dev@example.com"},
		"src/a":      {"@o/core.team", "@a_b"},
		"src/free/x": {},
		// GitHub skips the invalid lines, so the one for /src/ decides.
		"src/bad": {"@o/core.team", "@a_b"},
		"last":    {"@end"},
	} {
		if got := f.Owners(path); !slices.Equal(got, want) {
			t.Errorf("%s: owners %q, want %q", path, got, want)
		}
	}
}

func TestGroup(t *testing.T) {
	f := Parse([]byte("/a/ @x @y\n/b/ @z\n/c/ @x @y\n"))
	got := f.Group([]string{"a/1", "free", "b/1", "c/1"})
	want := []Owned{{Owners: []string{"@x", "@y"}, Paths: []string{"a/1", "c/1"}}, {Owners: []string{"@z"}, Paths: []string{"b/1"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Group = %+v, want %+v", got, want)
	}
	if got := File(nil).Group([]string{"a"}); got != nil {
		t.Errorf("no file: Group = %+v, want none", got)
	}
}
