package content

import (
	"context"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// change builds a Change whose Lines are the lines that differ between the
// two sides, as a diff would list them.
func change(path, base, head string) Change {
	b, h := strings.Split(base, "\n"), strings.Split(head, "\n")
	var lines []string
	for _, l := range h {
		if !slices.Contains(b, l) {
			lines = append(lines, l)
		}
	}
	for _, l := range b {
		if !slices.Contains(h, l) {
			lines = append(lines, l)
		}
	}
	return Change{Path: path, Base: []byte(base), Head: []byte(head), Lines: lines}
}

type commentCase struct {
	name string
	c    Change
	want bool
}

func checkCommentOnly(t *testing.T, cases []commentCase) {
	t.Helper()
	changes := make([]Change, len(cases))
	for i, tc := range cases {
		changes[i] = tc.c
	}
	got, err := CommentOnly(context.Background(), changes, Options{Binary: astGrep(t)})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		if got[tc.c.Path] != tc.want {
			t.Errorf("%s (%s): comment-only = %v, want %v", tc.name, tc.c.Path, got[tc.c.Path], tc.want)
		}
	}
	for p, only := range got {
		if !only {
			t.Errorf("result lists %s as not comment-only; it should list only comment-only paths", p)
		}
	}
}

const goBase = `// Package a does a.
package a

// F returns one.
func F() int {
	return 1 // one
}
`

func TestCommentOnlyGo(t *testing.T) {
	checkCommentOnly(t, []commentCase{
		{"comment edit", change("a/comment.go", goBase, strings.ReplaceAll(goBase, "returns one", "returns the number one")), true},
		{"comment added on its own line", change("a/added.go", goBase, strings.Replace(goBase, "func F", "// More words.\nfunc F", 1)), true},
		{"block comment added", change("a/block.go", goBase, strings.Replace(goBase, "return 1", "return /* x */ 1", 1)), true},
		{"build directive", change("a/directive.go", goBase, "//go:build linux\n\n"+goBase), false},
		{"nolint added", change("a/nolint.go", goBase, strings.Replace(goBase, "// one", "//nolint:all // one", 1)), false},
		{"example output", change("a/example_test.go", goBase, strings.Replace(goBase, "// one", "// Output: 1", 1)), false},
		{"code edit", change("a/code.go", goBase, strings.Replace(goBase, "return 1", "return 2", 1)), false},
		{"mixed edit", change("a/mixed.go", goBase, strings.Replace(strings.Replace(goBase, "return 1", "return 2", 1), "returns one", "returns two", 1)), false},
		{"code commented out", change("a/commented.go", goBase, strings.Replace(goBase, "return 1 // one", "// return 1\n\treturn 0", 1)), false},
		{"cgo preamble", change("a/cgo.go", "package a\n\n// int x;\nimport \"C\"\n", "package a\n\n// int y;\nimport \"C\"\n"), false},
		{"does not scan", change("a/broken.go", goBase, goBase+"\n// note\n\"unterminated\n"), false},
		{"neither side scans", change("a/both.go", goBase+"\"x\n", goBase+"// note\n\"x\n"), false},
		{"base comment never closed", change("a/open.go", goBase+"/* never closed", goBase), false},
	})
}

const yamlBase = `# Settings
defaults: &d
  retries: 3 # three
jobs:
  build:
    <<: *d
    steps: [a, b]
---
second: doc
`

func TestCommentOnlyYAML(t *testing.T) {
	checkCommentOnly(t, []commentCase{
		{"comment edit", change("c/comment.yaml", yamlBase, strings.Replace(yamlBase, "# three", "# three tries", 1)), true},
		{"comment line added", change("c/added.yml", yamlBase, "# Top\n"+yamlBase), true},
		{"anchor inlined", change("c/anchor.yaml", yamlBase, strings.Replace(yamlBase, "<<: *d", "retries: 3", 1)), true},
		{"value edit", change("c/value.yaml", yamlBase, strings.Replace(yamlBase, "retries: 3", "retries: 4", 1)), false},
		{"second document edit", change("c/doc.yaml", yamlBase, strings.Replace(yamlBase, "second: doc", "second: other", 1)), false},
		{"yamllint pragma", change("c/pragma.yaml", yamlBase, "# yamllint disable\n"+yamlBase), false},
		{"invalid head", change("c/invalid.yaml", yamlBase, yamlBase+"# x\nbad: [\n"), false},
		{"duplicate key", change("c/dup.yaml", "a: 1\n", "a: 1\na: 1 # again\n"), false},
		{"neither side parses", change("c/both.yaml", "bad: [\n", "# x\nbad: [\n"), false},
		{"base does not parse", change("c/base.yaml", "bad: [\n", "# only a comment\n"), false},
	})
}

const pyBase = `import os


def f():
    # Say hello.
    return os.sep  # sep
`

func TestCommentOnlyAstGrepLanguages(t *testing.T) {
	jsBase := "/* Header */\nconst a = 1; // one\nexport default a;\n"
	shBase := "#!/bin/sh\n# Greet\necho \"# not a comment\"\n"
	checkCommentOnly(t, []commentCase{
		{"python comment edit", change("p/edit.py", pyBase, strings.Replace(pyBase, "# Say hello.", "# Say hello to the world.", 1)), true},
		{"python comment line added", change("p/added.py", pyBase, strings.Replace(pyBase, "def f", "# A helper.\ndef f", 1)), true},
		{"python noqa", change("p/noqa.py", pyBase, strings.Replace(pyBase, "import os", "import os  # noqa: F401", 1)), false},
		{"python code edit", change("p/code.py", pyBase, strings.Replace(pyBase, "os.sep", "os.linesep", 1)), false},
		{"python mixed edit", change("p/mixed.py", pyBase, strings.Replace(strings.Replace(pyBase, "os.sep  # sep", "os.pathsep  # pathsep", 1), "hello", "bye", 1)), false},
		{"python blank line added", change("p/blank.py", pyBase, pyBase+"\n"), false},
		{"python docstring edit", change("p/doc.py", "def f():\n    \"\"\"Old.\"\"\"\n", "def f():\n    \"\"\"New.\"\"\"\n"), false},
		{"python parse error", change("p/broken.py", "x = (1,\n", "x = (1,  # note\n"), false},
		{"python parse error in the head only", change("p/head.py", "x = 1\n", "x = 1\n# )\ny = (\n"), false},
		{"javascript block comment", change("j/a.js", jsBase, strings.Replace(jsBase, "/* Header */", "/*\n * Header,\n * longer.\n */", 1)), true},
		{"javascript eslint", change("j/b.js", jsBase, strings.Replace(jsBase, "// one", "// eslint-disable-line", 1)), false},
		{"typescript comment", change("j/c.ts", "let a: number = 1; // one\n", "let a: number = 1; // uno\n"), true},
		{"typescript ts-ignore", change("j/d.ts", "let a: number = 1;\n", "// @ts-ignore\nlet a: number = 1;\n"), false},
		{"tsx comment", change("j/e.tsx", "const x = <div>{/* a */}</div>;\n", "const x = <div>{/* b */}</div>;\n"), true},
		{"shell comment", change("s/a.sh", shBase, strings.Replace(shBase, "# Greet", "# Greet the user", 1)), true},
		{"shell string with a hash", change("s/b.sh", shBase, strings.Replace(shBase, "# not a comment", "# still not", 1)), false},
		{"shell shebang", change("s/c.sh", shBase, strings.Replace(shBase, "#!/bin/sh", "#!/bin/bash", 1)), false},
	})
}

func TestCommentOnlySkipsWhatItCannotCheck(t *testing.T) {
	// None of these reach ast-grep, so a missing binary doesn't matter.
	got, err := CommentOnly(context.Background(), []Change{
		change("notes.txt", "# a\n", "# b\n"),
		change("Dockerfile", "# a\nFROM x\n", "# b\nFROM x\n"),
		change(".priskinator/prompts/review.yaml", "# a\nx: 1\n", "# b\nx: 1\n"),
		change("same.go", goBase, goBase),
		change("a.go", goBase, strings.ReplaceAll(goBase, "returns one", "gives one")),
	}, Options{Binary: "/nonexistent/ast-grep"})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"a.go": true}; !maps.Equal(got, want) {
		t.Fatalf("CommentOnly = %v, want %v", got, want)
	}
	for name, want := range map[string]bool{"a.go": true, "a.py": true, "a.yml": true, "a.tsx": true, "a.txt": false, "prompts/a.py": false, "Review.PROMPT.yaml": false} {
		if got := CommentAware(name); got != want {
			t.Errorf("CommentAware(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestCommentOnlyReportsAstGrepFailure(t *testing.T) {
	got, err := CommentOnly(context.Background(), []Change{
		change("p/a.py", pyBase, strings.Replace(pyBase, "hello", "bye", 1)),
		change("a.go", goBase, strings.ReplaceAll(goBase, "returns one", "gives one")),
	}, Options{Binary: "/nonexistent/ast-grep"})
	if err == nil || !strings.Contains(err.Error(), "find ast-grep") {
		t.Fatalf("error = %v, want the ast-grep failure", err)
	}
	if !maps.Equal(got, map[string]bool{"a.go": true}) {
		t.Fatalf("CommentOnly = %v, want only the Go file it could check", got)
	}
}

func TestCodeLines(t *testing.T) {
	src := "a # x\n# only\n\n  b\r\n/* one\ntwo */ c"
	comments := [][2]int{{2, 5}, {6, 12}, {19, 32}, {-3, 0}, {40, 99}}
	got := codeLines([]byte(src), comments)
	want := []string{"a", "", "  b", " c"}
	if !slices.Equal(got, want) {
		t.Fatalf("codeLines = %q, want %q", got, want)
	}
	if got := codeLines(nil, nil); !slices.Equal(got, []string{""}) {
		t.Fatalf("codeLines(empty) = %q", got)
	}
}

// TestCommentOnlyGoProperty is a property test (ADR 0027) over generated Go
// files: rewording or adding comments is comment-only, and turning any line
// of code into a comment never is.
func TestCommentOnlyGoProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	stmts := []string{"x := 1", "x++", "y = x * 2", "if x > y {\n\t\tx = y\n\t}", "_ = fmt.Sprint(x)", "return"}
	for i := range 300 {
		var body []string
		for range 1 + rng.IntN(6) {
			if rng.IntN(3) == 0 {
				body = append(body, "// note "+strconv.Itoa(rng.IntN(100)))
			}
			body = append(body, stmts[rng.IntN(len(stmts)-1)])
		}
		src := func(lines []string) string {
			return "package p\n\nimport \"fmt\"\n\nvar y int\n\nfunc f() {\n\tvar x int\n\t" + strings.Join(lines, "\n\t") + "\n\t_ = fmt.Sprint(x, y)\n}\n"
		}
		base := src(body)
		reworded := make([]string, len(body))
		for j, l := range body {
			reworded[j] = l
			if strings.HasPrefix(l, "// ") {
				reworded[j] = "// reworded " + strconv.Itoa(i)
			}
		}
		withComment := slices.Insert(slices.Clone(reworded), rng.IntN(len(reworded)+1), "/* added */")
		if !goCommentOnly([]byte(base), []byte(src(withComment))) {
			t.Fatalf("comment edits not comment-only:\n%s\n---\n%s", base, src(withComment))
		}
		j := rng.IntN(len(body))
		if strings.HasPrefix(body[j], "// ") {
			continue
		}
		commented := slices.Clone(body)
		commented[j] = "// " + strings.ReplaceAll(body[j], "\n", "\n// ")
		if goCommentOnly([]byte(base), []byte(src(commented))) {
			t.Fatalf("code turned into a comment counts as comment-only:\n%s\n---\n%s", base, src(commented))
		}
	}
}
