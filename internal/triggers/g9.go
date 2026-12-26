package triggers

import (
	"path"
	"regexp"
	"slices"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/zendern/priskinator/internal/changeset"
)

// G9 rules this package evaluates from the shape and lines of a change. The
// rest of G9 (suppressions, skipped tests, CI escape hatches) are content
// rules (internal/content, ADR 0026).
const (
	RuleTestDeletion = "G9.test-deletion"
	RuleSnapshotOnly = "G9.snapshot-only"
)

// assertion matches a line that holds a test assertion in Go, Python,
// JavaScript or TypeScript.
var assertion = regexp.MustCompile(`\b(assert\w*|expect)\s*\(|\bassert\s|\bt\.(Error|Errorf|Fatal|Fatalf)\(|\b(assert|require)\.\w+\(|\.should\b`)

// snapshotFiles are snapshot and golden files.
var snapshotFiles = []string{"**/__snapshots__/**", "**/*.snap", "**/*.golden", "**/golden/**", "**/goldens/**", "**/snapshots/**"}

// sourceExts are the extensions a source change has, for G9.snapshot-only.
var sourceExts = []string{
	".c", ".cc", ".cjs", ".cpp", ".cs", ".cts", ".go", ".h", ".java", ".js", ".jsx", ".kt", ".mjs",
	".mts", ".php", ".py", ".rb", ".rs", ".scala", ".sh", ".swift", ".ts", ".tsx",
}

func matchesAny(globs []string, name string) bool {
	return slices.ContainsFunc(globs, func(g string) bool {
		ok, _ := doublestar.Match(g, name)
		return ok
	})
}

// matchTests fires G9.test-deletion for a deleted test file, or a test file
// whose change removes more assertion lines than it adds. Test files are the
// ones the engine marked (changeset.File.Test).
func (e *evaluator) matchTests(f changeset.File) {
	if !e.enabled(RuleTestDeletion) || !f.Test {
		return
	}
	if f.Status == changeset.StatusDeleted {
		e.fire(RuleTestDeletion, f, "test file deleted")
		return
	}
	removed, added := 0, 0
	for _, h := range f.Hunks {
		removed += countAssertions(h.Removed)
		added += countAssertions(h.Added)
	}
	if removed > added {
		e.fire(RuleTestDeletion, f, "%d assertion lines removed, %d added", removed, added)
	}
}

func countAssertions(lines []changeset.Line) int {
	n := 0
	for _, l := range lines {
		if assertion.MatchString(l.Text) {
			n++
		}
	}
	return n
}

// matchSnapshots fires G9.snapshot-only for each changed snapshot or golden
// file when the change touches no source file: expected output updated with
// nothing to explain it (ADR 0006).
func (e *evaluator) matchSnapshots(files []changeset.File) {
	if !e.enabled(RuleSnapshotOnly) {
		return
	}
	var snaps []changeset.File
	for _, f := range files {
		if matchesAny(snapshotFiles, f.Path) {
			snaps = append(snaps, f)
			continue
		}
		if !f.Test && slices.Contains(sourceExts, path.Ext(f.Path)) {
			return
		}
	}
	for _, f := range snaps {
		e.fire(RuleSnapshotOnly, f, "snapshot or golden file changed with no source change")
	}
}
