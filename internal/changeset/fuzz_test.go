package changeset

import (
	"slices"
	"strings"
	"testing"
)

// The parsers read git's output for an untrusted head commit (ADR 0005). Git
// writes that output, not the attacker, but paths, file contents and commit
// shapes are the attacker's, so the parsers must never panic, hang or accept
// output that breaks what the rest of the engine assumes about a File.
// `mise run fuzz` runs each target for a fixed time; plain `go test` runs the
// seeds below and any saved crashers in testdata/fuzz.

func rawSeeds() []string {
	return []string{
		"",
		rawEntry(":100644 100755 "+oidA+" "+oidB+" M", "run.sh"),
		rawEntry(":000000 100644 "+oidZ+" "+oidB+" A", "new.go") + rawEntry(":100644 000000 "+oidA+" "+oidZ+" D", "old.go"),
		rawEntry(":100644 120000 "+oidA+" "+oidB+" T", "link"),
		rawEntry(":100644 100644 "+oidA+" "+oidB+" R087", "from.go", "to.go"),
		rawEntry(":100644 100644 "+oidA+" "+oidB+" C100", "src.go", "dst.go"),
		rawEntry(":160000 160000 "+oidA+" "+oidB+" M", "vendor/lib"),
		":100644 100644 " + oidA + " " + oidB + " R090\x00a\x00",
		rawEntry(":100644 100644 "+oidA+" "+oidB+" X", "a"),
	}
}

func patchSeeds() []string {
	return []string{
		"",
		"diff --git a/x b/x\nindex 1..2 100644\n@@ -1,3 +1,3 @@\n keep\n-old\n+new\n keep\n\\ No newline at end of file\n",
		"diff --git a/x b/x\n@@ -0,0 +1,2 @@\n+a\n+b\n",
		"diff --git a/x b/x\n@@ -3 +2,0 @@\n-gone\n",
		"diff --git a/from.go b/to.go\nsimilarity index 87%\n@@ -1 +1 @@\n-a\n+b\n",
		"diff --git \"a/q\\\"x\" \"b/q\\\"x\"\n@@ -1 +1 @@\n-a\n+b\n",
		"diff --git a/link b/link\ndeleted file mode 100644\n@@ -1 +0,0 @@\n-x\ndiff --git a/link b/link\nnew file mode 120000\n@@ -0,0 +1 @@\n+target\n",
		"diff --git a/x b/x\n@@ -1,2 +1,2 @@\n-a\n",
		"diff --git a/x b/x\n@@ -9223372036854775807,1 +1,1 @@\n-a\n+b\n",
	}
}

func FuzzParseRaw(f *testing.F) {
	for _, s := range rawSeeds() {
		f.Add([]byte(s))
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
	for _, r := range rawSeeds() {
		for _, p := range patchSeeds() {
			f.Add([]byte(r), []byte(p))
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
	for _, p := range patchSeeds() {
		f.Add([]byte(p))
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
