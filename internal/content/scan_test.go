package content

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// astGrep returns the pinned ast-grep on PATH. The content tests run the real
// binary, so they fail rather than skip without it: mise installs it.
func astGrep(t *testing.T) string {
	t.Helper()
	bin, err := locate("")
	if err != nil {
		t.Fatalf("these tests need ast-grep %s on PATH (mise install): %v", Version, err)
	}
	return bin
}

const goSource = `package a

func f() error {
	x := 1 //nolint:errcheck // old
	y := "//nolint in a string"
	z := 2 //nolint:unused // new
	_, _, _ = x, y, z
	return nil
}
`

func TestScanKeepsOnlyMatchesOnAddedLines(t *testing.T) {
	bin := astGrep(t)
	pack := mustPack(t, nolintRule)
	files := []File{
		// Line 4's suppression is unchanged and line 5's is inside a string,
		// so only line 6 counts.
		{Path: "pkg/a.go", Content: []byte(goSource), Added: []int{5, 6}},
		// Hidden directories, names starting with "-" and files a
		// .gitignore would skip are scanned too.
		{Path: ".hidden/-b.go", Content: []byte(goSource), Added: []int{4}},
		{Path: ".gitignore", Content: []byte("*.go\n"), Added: []int{1}},
		// A file with nothing added in a match's range finds nothing.
		{Path: "c.go", Content: []byte(goSource), Added: []int{1}},
	}
	got, err := Scan(context.Background(), pack, files, Options{Binary: bin})
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{
		{Trigger: "G9.suppressions", Rule: "go-nolint", Path: ".hidden/-b.go", Line: 4, Message: "nolint suppression"},
		{Trigger: "G9.suppressions", Rule: "go-nolint", Path: "pkg/a.go", Line: 6, Message: "nolint suppression"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Scan =\n%+v\nwant\n%+v", got, want)
	}
}

func TestScanCountsAMultiLineMatchOnceAtItsFirstAddedLine(t *testing.T) {
	bin := astGrep(t)
	pack := mustPack(t, `id: py-skip-call
language: python
message: skip
metadata: {trigger: G9.test-skips}
rule:
  pattern: pytest.skip($$$)
`)
	src := "import pytest\n\n\ndef test_a():\n    pytest.skip(\n        \"flaky\",\n    )\n"
	got, err := Scan(context.Background(), pack, []File{{Path: "t.py", Content: []byte(src), Added: []int{6, 7}}}, Options{Binary: bin})
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{{Trigger: "G9.test-skips", Rule: "py-skip-call", Path: "t.py", Line: 6, Message: "skip"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Scan = %+v, want %+v", got, want)
	}
}

func TestScanRunsNothingWithoutRulesOrFiles(t *testing.T) {
	opts := Options{Binary: filepath.Join(t.TempDir(), "missing")}
	for name, tc := range map[string]struct {
		pack  Pack
		files []File
	}{
		"no rules": {Pack{}, []File{{Path: "a.go"}}},
		"no files": {mustPack(t, nolintRule), nil},
	} {
		got, err := Scan(context.Background(), tc.pack, tc.files, opts)
		if err != nil || got != nil {
			t.Errorf("%s: Scan = %v, %v; want nothing run", name, got, err)
		}
	}
}

// fake writes a shell script standing in for ast-grep: it prints version for
// --version and runs scan for anything else.
func fake(t *testing.T, version, scan string) string {
	t.Helper()
	return writeScript(t, "#!/bin/sh\nif [ \"$1\" = --version ]; then\n  echo '"+version+"'\n  exit 0\nfi\n"+scan+"\n")
}

const okVersion = "ast-grep " + Version

func scanErr(t *testing.T, opts Options, files ...File) error {
	t.Helper()
	if len(files) == 0 {
		files = []File{{Path: "a.go", Content: []byte(goSource), Added: []int{6}}}
	}
	_, err := Scan(context.Background(), mustPack(t, nolintRule), files, opts)
	if err == nil {
		t.Fatal("Scan succeeded, want an error")
	}
	return err
}

func TestScanFailsClosed(t *testing.T) {
	match := func(rule, file string) string {
		return `echo '{"ruleId":"` + rule + `","file":"` + file + `","message":"m","range":{"start":{"line":5},"end":{"line":5}}}'`
	}
	cases := map[string]struct {
		opts Options
		want string
	}{
		"missing binary":  {Options{Binary: filepath.Join(t.TempDir(), "nope")}, "find ast-grep"},
		"other version":   {Options{Binary: fake(t, "ast-grep 0.40.0", "")}, `reports "ast-grep 0.40.0", want "ast-grep ` + Version + `"`},
		"version fails":   {Options{Binary: writeScript(t, "#!/bin/sh\necho broken >&2\nexit 3\n")}, "ast-grep --version: exit status 3: broken"},
		"scan fails":      {Options{Binary: fake(t, okVersion, "echo 'Error: bad rule' >&2\nexit 8")}, "ast-grep scan: exit status 8: Error: bad rule"},
		"timeout":         {Options{Binary: fake(t, okVersion, "exec /bin/sleep 5"), Timeout: 200 * time.Millisecond}, "ast-grep scan: timed out after 200ms"},
		"too much output": {Options{Binary: fake(t, okVersion, match("go-nolint", "a.go")), MaxOutputBytes: 10}, "ast-grep scan: output over 10 bytes"},
		"not json":        {Options{Binary: fake(t, okVersion, "echo '{oops'")}, "read ast-grep output"},
		"unknown rule":    {Options{Binary: fake(t, okVersion, match("other", "a.go"))}, `unknown rule "other"`},
		"unknown file":    {Options{Binary: fake(t, okVersion, match("go-nolint", "b.go"))}, `unknown file "b.go"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := scanErr(t, tc.opts)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func writeScript(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ast-grep")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestScanVersionMismatchIsErrVersion(t *testing.T) {
	err := scanErr(t, Options{Binary: fake(t, "ast-grep "+Version+"-dev", "")})
	if !errors.Is(err, ErrVersion) {
		t.Fatalf("error = %v, want ErrVersion", err)
	}
}

func TestScanRejectsUnsafeFiles(t *testing.T) {
	bin := fake(t, okVersion, "")
	cases := map[string]struct {
		files []File
		want  string
	}{
		"parent path":   {[]File{{Path: "../x.go"}}, `scan "../x.go": not a relative path`},
		"absolute path": {[]File{{Path: "/etc/x.go"}}, `scan "/etc/x.go": not a relative path`},
		"listed twice":  {[]File{{Path: "a.go"}, {Path: "a.go"}}, `scan "a.go": listed twice`},
		"oversize":      {[]File{{Path: "a.go", Content: make([]byte, MaxFileBytes+1)}}, "over the 1048576-byte limit"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := scanErr(t, Options{Binary: bin}, tc.files...)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
	// Exactly at the limit is scanned.
	if _, err := Scan(context.Background(), mustPack(t, nolintRule), []File{{Path: "a.go", Content: make([]byte, MaxFileBytes)}}, Options{Binary: bin}); err != nil {
		t.Fatalf("a file at the limit: %v", err)
	}
}

func TestScanRunsInAnEmptyEnvironmentWithItsOwnConfig(t *testing.T) {
	t.Setenv("PRISKINATOR_LEAK", "secret")
	log := filepath.Join(t.TempDir(), "log")
	bin := fake(t, okVersion, `env > `+log+`.env; pwd > `+log+`.pwd; for a in "$@"; do echo "$a"; done > `+log+`.args`)
	if _, err := Scan(context.Background(), mustPack(t, nolintRule), []File{{Path: "d/a.go", Content: []byte("x")}}, Options{Binary: bin}); err != nil {
		t.Fatal(err)
	}
	env, _ := os.ReadFile(log + ".env")
	if strings.Contains(string(env), "PRISKINATOR_LEAK") {
		t.Fatalf("ast-grep saw the caller's environment:\n%s", env)
	}
	pwd, _ := os.ReadFile(log + ".pwd")
	if filepath.Base(strings.TrimSpace(string(pwd))) != "src" {
		t.Fatalf("ast-grep ran in %q, want the temporary src directory", pwd)
	}
	args, _ := os.ReadFile(log + ".args")
	want := regexp.MustCompile(`(?s)^scan\n--config\n.*sgconfig\.yml\n--inline-rules\nid: go-nolint\n.*--json=stream\n` +
		`--no-ignore\nhidden\n--no-ignore\ndot\n--no-ignore\nexclude\n--no-ignore\nglobal\n--no-ignore\nparent\n--no-ignore\nvcs\n--\nd/a\.go\n$`)
	if !want.Match(args) {
		t.Fatalf("args =\n%s", args)
	}
	if _, err := os.Stat(filepath.Dir(strings.TrimSpace(string(pwd)))); !os.IsNotExist(err) {
		t.Fatalf("temporary directory left behind: %v", err)
	}
}

func TestCappedBuffer(t *testing.T) {
	c := &cappedBuffer{limit: 4}
	if n, err := c.Write([]byte("abc")); n != 3 || err != nil {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if n, err := c.Write([]byte("def")); n != 3 || err != nil || !c.over || c.buf.String() != "abcd" {
		t.Fatalf("Write = %d, %v; over %v, kept %q", n, err, c.over, c.buf.String())
	}
	if n, _ := c.Write([]byte("g")); n != 1 || c.buf.String() != "abcd" {
		t.Fatalf("Write past the cap = %d, kept %q", n, c.buf.String())
	}
	exact := &cappedBuffer{limit: 3}
	if _, _ = exact.Write([]byte("abc")); exact.over {
		t.Fatal("output exactly at the cap counts as over")
	}
}

func TestVersionMatchesTheMisePin(t *testing.T) {
	data, err := os.ReadFile("../../mise.toml")
	if err != nil {
		t.Fatal(err)
	}
	want := `"aqua:ast-grep/ast-grep" = "` + Version + `"`
	if !strings.Contains(string(data), want) {
		t.Fatalf("mise.toml does not pin %s; content.Version and the pin must match", want)
	}
}

func TestScanReportsWriteFailures(t *testing.T) {
	bin := fake(t, okVersion, "")
	cases := map[string]struct {
		files []File
		want  string
	}{
		"file where a directory goes": {[]File{{Path: "a"}, {Path: "a/b.go"}}, "not a directory"},
		"directory where a file goes": {[]File{{Path: "d/x.go"}, {Path: "d"}}, "is a directory"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if err := scanErr(t, Options{Binary: bin}, tc.files...); !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	if err := scanErr(t, Options{Binary: bin}); !strings.Contains(err.Error(), "missing") {
		t.Fatalf("error = %q, want the temporary directory failure", err)
	}
}

func TestFindingsAreSortedAndDeduplicated(t *testing.T) {
	pack := mustPack(t, nolintRule+"---\nid: a-rule\nlanguage: go\nmetadata: {trigger: G9.other}\n")
	files := map[string]File{
		"a.go": {Path: "a.go", Added: []int{1, 2, 3}},
		"b.go": {Path: "b.go", Added: []int{1}},
	}
	line := func(rule, file string, start, end int) string {
		return `{"ruleId":"` + rule + `","file":"` + file + `","message":"` + rule + `","range":{"start":{"line":` +
			strconv.Itoa(start) + `},"end":{"line":` + strconv.Itoa(end) + `}}}`
	}
	out := strings.Join([]string{
		line("go-nolint", "b.go", 0, 0),
		line("go-nolint", "a.go", 2, 2),
		"",
		line("go-nolint", "./a.go", 1, 1),
		line("a-rule", "a.go", 1, 1),
		line("go-nolint", "a.go", 1, 4),
	}, "\n")
	matches, err := decode([]byte(out), pack, files)
	if err != nil {
		t.Fatal(err)
	}
	got := findings(matches, files)
	want := []Finding{
		{Trigger: "G9.other", Rule: "a-rule", Path: "a.go", Line: 2, Message: "a-rule"},
		{Trigger: "G9.suppressions", Rule: "go-nolint", Path: "a.go", Line: 2, Message: "go-nolint"},
		{Trigger: "G9.suppressions", Rule: "go-nolint", Path: "a.go", Line: 3, Message: "go-nolint"},
		{Trigger: "G9.suppressions", Rule: "go-nolint", Path: "b.go", Line: 1, Message: "go-nolint"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parse =\n%+v\nwant\n%+v", got, want)
	}
}
