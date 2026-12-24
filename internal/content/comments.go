package content

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/scanner"
	"go/token"
	"io"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Change is one file a change modified in place: both sides' content and the
// text of every line it added or removed.
type Change struct {
	// Path is the file's path in the repository, slash-separated.
	Path       string
	Base, Head []byte
	// Lines are the added and removed lines' text.
	Lines []string
}

// commentLanguage is how a file's comments are told apart from its code.
type commentLanguage int

const (
	noComments commentLanguage = iota
	goTokens
	yamlData
	astGrepComments
)

// astGrepComment maps the extensions whose comments ast-grep finds to its
// language name. Each of these grammars calls a comment node "comment".
var astGrepComment = map[string]string{
	".bash": "bash", ".sh": "bash",
	".py": "python", ".pyi": "python",
	".cjs": "javascript", ".js": "javascript", ".jsx": "javascript", ".mjs": "javascript",
	".cts": "typescript", ".mts": "typescript", ".ts": "typescript",
	".tsx": "tsx",
}

func languageOf(name string) commentLanguage {
	ext := path.Ext(name)
	if ext == ".go" {
		return goTokens
	}
	if ext == ".yaml" || ext == ".yml" {
		return yamlData
	}
	if _, ok := astGrepComment[ext]; ok {
		return astGrepComments
	}
	return noComments
}

// CommentAware reports whether CommentOnly can tell comments from code in the
// file at name: Go, YAML, Python, shell, JavaScript or TypeScript, and not a
// file a model may read as text.
func CommentAware(name string) bool {
	return languageOf(name) != noComments && !promptLike(name)
}

// promptLike reports whether name looks like a prompt or other text a model
// reads, where a "comment" can carry instructions (ADR 0002, T8).
func promptLike(name string) bool {
	return strings.Contains(strings.ToLower(name), "prompt")
}

// codeMarkers are text that, in a comment, changes what a tool does:
// compiler directives, suppressions and pragmas, shebangs, encoding lines,
// modelines, and tool configuration. A changed line holding one, anywhere,
// keeps its file from counting as comment-only (ADR 0027). Matching is
// case-insensitive and errs toward finding a marker.
var codeMarkers = []string{
	// Go: directives, build constraints, generator tags, examples' output.
	"//go:", "//line ", "/*line ", "+build", "// +", "//+", "//export", "//sys", "go:generate",
	"output:", "code generated",
	// Suppressions, pragmas and checker settings.
	"nolint", "noqa", "nosec", "nosonar", "type:", "pragma", "pylint:", "mypy:", "pyright:",
	"isort:", "fmt:", "ruff:", "eslint", "@ts-", "tslint:", "jshint", "prettier-ignore",
	"istanbul ignore", "c8 ignore", "v8 ignore", "@flow", "@jsx", "/// <reference",
	"shellcheck", "yamllint", "zizmor:", "actionlint", "renovate:", "gitleaks:allow",
	"checkov:skip", "codeql", "lgtm[", "cspell:", "codespell:", "hadolint",
	"webpack", "__pure__", "@vite-ignore",
	// Shebangs, encodings, modelines, schema and parser directives.
	"#!", "coding:", "coding=", "-*-", "vim:", "vi:", "ex:", "syntax=", "escape=",
	"$schema", "yaml-language-server", "cloud-config", "sourcemappingurl",
}

func hasCodeMarker(lines []string) bool {
	for _, l := range lines {
		l = strings.ToLower(l)
		if slices.ContainsFunc(codeMarkers, func(m string) bool { return strings.Contains(l, m) }) {
			return true
		}
	}
	return false
}

// CommentOnly returns the paths of the changes that edit nothing but inert
// comments, and an error for what it could not check. A change counts only
// when CommentOnly can show it; anything it can't parse, a language it
// doesn't know, a prompt-like path, a changed line with a code marker, or a
// failed ast-grep run leaves the file at full risk (ADR 0003, ADR 0027).
//
// Go is compared token by token with go/scanner, and a file with a cgo
// preamble never counts. YAML is compared as data, every document, with
// anchors and aliases resolved. Python, shell, JavaScript and TypeScript are
// compared line by line with ast-grep's comment nodes removed, and a file
// ast-grep can't parse without errors never counts.
func CommentOnly(ctx context.Context, changes []Change, opts Options) (map[string]bool, error) {
	out := map[string]bool{}
	var viaAstGrep []Change
	for _, c := range changes {
		if !CommentAware(c.Path) || bytes.Equal(c.Base, c.Head) || hasCodeMarker(c.Lines) {
			continue
		}
		switch languageOf(c.Path) {
		case goTokens:
			out[c.Path] = goCommentOnly(c.Base, c.Head)
		case yamlData:
			out[c.Path] = yamlCommentOnly(c.Base, c.Head)
		default:
			viaAstGrep = append(viaAstGrep, c)
		}
	}
	found, err := astGrepCommentOnly(ctx, viaAstGrep, opts)
	for p := range found {
		out[p] = true
	}
	maps.DeleteFunc(out, func(_ string, only bool) bool { return !only })
	return out, err
}

// goCommentOnly reports whether two Go sources have the same tokens, comments
// left out. A cgo preamble is a comment the compiler reads, so a file that
// imports "C" never counts.
func goCommentOnly(base, head []byte) bool {
	a, okA := goTokenList(base)
	b, okB := goTokenList(head)
	return okA && okB && slices.Equal(a, b)
}

type goToken struct {
	tok token.Token
	lit string
}

func goTokenList(src []byte) ([]goToken, bool) {
	var s scanner.Scanner
	fset := token.NewFileSet()
	failed := false
	s.Init(fset.AddFile("", fset.Base(), len(src)), src, func(token.Position, string) { failed = true }, 0)
	var out []goToken
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		// Any "C" string, not only import "C", errs toward full risk.
		if tok == token.STRING && lit == `"C"` {
			return nil, false
		}
		out = append(out, goToken{tok, lit})
	}
	return out, !failed
}

// yamlCommentOnly reports whether two YAML files hold the same data in every
// document. A file that doesn't parse never counts.
func yamlCommentOnly(base, head []byte) bool {
	a, okA := yamlDocs(base)
	b, okB := yamlDocs(head)
	return okA && okB && reflect.DeepEqual(a, b)
}

func yamlDocs(src []byte) ([]any, bool) {
	dec := yaml.NewDecoder(bytes.NewReader(src))
	var docs []any
	for {
		var v any
		err := dec.Decode(&v)
		if errors.Is(err, io.EOF) {
			return docs, true
		}
		if err != nil {
			return nil, false
		}
		docs = append(docs, v)
	}
}

// astGrepCommentOnly runs ast-grep once over both sides of every change and
// returns the paths whose code lines match once comment nodes are removed.
// A side with a parse error never counts.
func astGrepCommentOnly(ctx context.Context, changes []Change, opts Options) (map[string]bool, error) {
	if len(changes) == 0 {
		return nil, nil
	}
	var langs []string
	var files []File
	for _, c := range changes {
		if l := astGrepComment[path.Ext(c.Path)]; !slices.Contains(langs, l) {
			langs = append(langs, l)
		}
		files = append(files, File{Path: "base/" + c.Path, Content: c.Base}, File{Path: "head/" + c.Path, Content: c.Head})
	}
	slices.Sort(langs)
	var rules []string
	for _, l := range langs {
		rules = append(rules,
			fmt.Sprintf("id: comment-%s\nlanguage: %s\nmetadata: {trigger: comment}\nrule: {kind: comment}\n", l, l),
			fmt.Sprintf("id: error-%s\nlanguage: %s\nmetadata: {trigger: error}\nrule: {kind: ERROR}\n", l, l))
	}
	pack, err := ParsePack([]byte(strings.Join(rules, "---\n")))
	if err != nil {
		return nil, err
	}
	matches, _, err := runRules(ctx, pack, files, opts)
	if err != nil {
		return nil, err
	}
	comments := map[string][][2]int{}
	// broken holds the changes with a parse error on either side.
	broken := map[string]bool{}
	for _, m := range matches {
		if m.trigger == "error" {
			_, p, _ := strings.Cut(m.path, "/")
			broken[p] = true
			continue
		}
		comments[m.path] = append(comments[m.path], [2]int{m.Range.ByteOffset.Start, m.Range.ByteOffset.End})
	}
	out := map[string]bool{}
	for _, c := range changes {
		if broken[c.Path] {
			continue
		}
		b, h := "base/"+c.Path, "head/"+c.Path
		if slices.Equal(codeLines(c.Base, comments[b]), codeLines(c.Head, comments[h])) {
			out[c.Path] = true
		}
	}
	return out, nil
}

// codeLines returns src's lines with the comment byte ranges removed and
// trailing space trimmed. A line that held only a comment is dropped; a line
// that was already blank is kept, so adding or removing blank lines is not a
// comment edit.
func codeLines(src []byte, comments [][2]int) []string {
	inComment := make([]bool, len(src))
	for _, r := range comments {
		for i := max(r[0], 0); i < min(r[1], len(src)); i++ {
			inComment[i] = true
		}
	}
	var out []string
	for start := 0; ; {
		end := bytes.IndexByte(src[start:], '\n')
		if end < 0 {
			end = len(src)
		} else {
			end += start
		}
		var code strings.Builder
		hadComment := false
		for i := start; i < end; i++ {
			if inComment[i] {
				hadComment = true
				continue
			}
			code.WriteByte(src[i])
		}
		line := strings.TrimRight(code.String(), " \t\r")
		if line != "" || !hadComment {
			out = append(out, line)
		}
		if end == len(src) {
			return out
		}
		start = end + 1
	}
}
