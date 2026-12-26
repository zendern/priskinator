package scoring

import (
	"bytes"
	"path"
	"slices"
	"strings"

	"github.com/zendern/priskinator/internal/changeset"
)

// testSuffixes are the file-name endings that make a file a test in the
// languages TestFile knows. They are fixed in code, never taken from policy,
// so a floor's skip_tests can leave out tests and nothing else (ADR 0028).
var testSuffixes = []string{
	"_test.go",
	"_test.py",
}

// jsExts are the JavaScript and TypeScript extensions whose *.test.* and
// *.spec.* files, and files under __tests__/, are tests.
var jsExts = []string{".cjs", ".cts", ".js", ".jsx", ".mjs", ".mts", ".ts", ".tsx"}

// TestFile reports whether f is a test file by fixed per-language conventions
// (ADR 0028): *_test.go; test_*.py and *_test.py; *.test.* and *.spec.*
// JavaScript or TypeScript, or any such file under __tests__/. Every path of
// a rename must qualify. head is the file's head-side content, nil for a
// deletion. Anything else is not a test, including fixtures and testdata
// that code reads, shared helpers, conftest.py and unknown languages. A Go
// test file with a build constraint, or a change that touches TestMain or an
// init function, counts as code, because it can change what other tests or
// builds do.
func TestFile(f changeset.File, head []byte) bool {
	for _, p := range f.Paths() {
		if !testName(p) {
			return false
		}
	}
	if path.Ext(f.Path) != ".go" {
		return true
	}
	if hasBuildConstraint(head) {
		return false
	}
	for _, h := range f.Hunks {
		for _, l := range slices.Concat(h.Added, h.Removed) {
			if strings.Contains(l.Text, "func TestMain(") || strings.Contains(l.Text, "func init(") {
				return false
			}
		}
	}
	return true
}

func testName(p string) bool {
	base := path.Base(p)
	if slices.ContainsFunc(testSuffixes, func(s string) bool { return strings.HasSuffix(base, s) && len(base) > len(s) }) {
		return true
	}
	if strings.HasPrefix(base, "test_") && path.Ext(base) == ".py" {
		return true
	}
	ext := path.Ext(base)
	if !slices.Contains(jsExts, ext) {
		return false
	}
	stem := strings.TrimSuffix(base, ext)
	if strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") {
		return true
	}
	return slices.Contains(strings.Split(path.Dir(p), "/"), "__tests__")
}

// hasBuildConstraint reports whether Go source has a //go:build or
// // +build line.
func hasBuildConstraint(src []byte) bool {
	for line := range bytes.Lines(src) {
		line = bytes.TrimSpace(line)
		if bytes.HasPrefix(line, []byte("//go:build")) || bytes.HasPrefix(line, []byte("// +build")) {
			return true
		}
	}
	return false
}
