package changeset

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The parsers read git's output for an untrusted head commit (ADR 0005). Git
// writes that output, not the attacker, but paths, file contents and commit
// shapes are the attacker's, so the parsers must never panic, hang or accept
// output that breaks what the rest of the engine assumes about a File.
// `mise run fuzz` runs each target for a fixed time; plain `go test` replays
// the readable seeds in testdata/fuzz-seeds (see its README) and any crasher
// still saved in testdata/fuzz.

// seeds returns the contents of every seed file in testdata/fuzz-seeds/dir,
// in file-name order, so seed#N names the same file on every run.
func seeds(f *testing.F, dir string) [][]byte {
	f.Helper()
	path := filepath.Join("testdata", "fuzz-seeds", dir)
	entries, err := os.ReadDir(path) // sorted by name
	if err != nil {
		f.Fatal(err)
	}
	var out [][]byte
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(path, e.Name()))
		if err != nil {
			f.Fatal(err)
		}
		out = append(out, data)
	}
	if len(out) == 0 {
		f.Fatalf("no seeds in %s", path)
	}
	return out
}

// rawSeeds returns the raw seeds as git writes them: each line of a seed file
// is one field, and each newline stands for the NUL git ends a field with.
func rawSeeds(f *testing.F) [][]byte {
	f.Helper()
	var out [][]byte
	for _, data := range seeds(f, "raw") {
		out = append(out, bytes.ReplaceAll(data, []byte("\n"), []byte{0}))
	}
	return out
}

func patchSeeds(f *testing.F) [][]byte {
	f.Helper()
	return seeds(f, "patch")
}

func FuzzParseRaw(f *testing.F) {
	for _, s := range rawSeeds(f) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		files, err := parseRaw(raw)
		if err != nil {
			if files != nil {
				t.Fatalf("parseRaw returned files with an error: %+v", files)
			}
			return
		}
		statuses := []Status{StatusAdded, StatusModified, StatusDeleted, StatusTypeChanged, StatusRenamed, StatusCopied}
		for _, file := range files {
			checkFile(t, file, statuses)
		}
	})
}

// checkFile fails unless file is one parseRaw can produce.
func checkFile(t *testing.T, file File, statuses []Status) {
	t.Helper()
	if !slices.Contains(statuses, file.Status) {
		t.Fatalf("unknown status in %+v", file)
	}
	two := file.Status == StatusRenamed || file.Status == StatusCopied
	if !two && file.OldPath != "" {
		t.Fatalf("old path on a %s: %+v", file.Status, file)
	}
	if (file.OldMode == "") != (file.OldOID == "") || (file.NewMode == "") != (file.NewOID == "") {
		t.Fatalf("mode and object ID out of step: %+v", file)
	}
	if strings.ContainsRune(file.Path, 0) || strings.ContainsRune(file.OldPath, 0) {
		t.Fatalf("NUL in a path: %+v", file)
	}
}

func FuzzAttachPatches(f *testing.F) {
	for _, r := range rawSeeds(f) {
		for _, p := range patchSeeds(f) {
			f.Add(r, p)
		}
	}
	f.Fuzz(func(t *testing.T, raw, patch []byte) {
		files, err := parseRaw(raw)
		if err != nil {
			return
		}
		before := slices.Clone(files)
		if err := attachPatches(files, patch); err != nil {
			return
		}
		for i, file := range files {
			if file.Path != before[i].Path || file.OldPath != before[i].OldPath || file.Status != before[i].Status {
				t.Fatalf("attachPatches changed file %d: %+v, was %+v", i, file, before[i])
			}
			for _, h := range file.Hunks {
				checkLines(t, h.Removed)
				checkLines(t, h.Added)
			}
		}
	})
}

func FuzzSplitBlocks(f *testing.F) {
	for _, p := range patchSeeds(f) {
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, patch []byte) {
		blocks, err := splitBlocks(patch)
		if err != nil {
			return
		}
		for _, b := range blocks {
			if !strings.HasPrefix(b.header, "diff --git ") {
				t.Fatalf("block header %q", b.header)
			}
			for _, h := range b.hunks {
				checkLines(t, h.Removed)
				checkLines(t, h.Added)
			}
		}
	})
}

// checkLines fails unless every line number is 1-based and strictly
// increasing, which is what reports and content rules rely on.
func checkLines(t *testing.T, lines []Line) {
	t.Helper()
	for i, l := range lines {
		if l.Line < 1 {
			t.Fatalf("line number %d in %+v", l.Line, lines)
		}
		if i > 0 && l.Line <= lines[i-1].Line {
			t.Fatalf("line numbers not increasing in %+v", lines)
		}
	}
}
