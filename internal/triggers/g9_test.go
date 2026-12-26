package triggers

import (
	"reflect"
	"testing"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/policy"
)

func lineList(texts ...string) []changeset.Line {
	out := make([]changeset.Line, len(texts))
	for i, t := range texts {
		out[i] = changeset.Line{Line: i + 1, Text: t}
	}
	return out
}

func evidence(t *testing.T, p *policy.Policy, cs changeset.ChangeSet, rule string) []Evidence {
	t.Helper()
	for _, h := range Evaluate(p, cs) {
		if h.Rule == rule {
			return h.Files
		}
	}
	return nil
}

func TestTestDeletion(t *testing.T) {
	p := policy.Defaults()
	cs := changeset.ChangeSet{Files: []changeset.File{
		{Path: "a/gone_test.go", Status: changeset.StatusDeleted, Test: true},
		{Path: "a/a_test.go", Status: changeset.StatusModified, Test: true, Hunks: []changeset.Hunk{{
			Removed: lineList(`	if got != want { t.Errorf("x") }`, "	assert.Equal(t, 1, x)", "	require.NoError(t, err)", "	x := 1"),
			Added:   lineList("	assert.Equal(t, 1, x)"),
		}}},
		{Path: "b/test_b.py", Status: changeset.StatusModified, Test: true, Hunks: []changeset.Hunk{{
			Removed: lineList("    assert x == 1", "    self.assertEqual(a, b)"),
			Added:   lineList("    assert x == 1", "    assert y", "    expect(z)"),
		}}},
		{Path: "c/c.test.ts", Status: changeset.StatusModified, Test: true, Hunks: []changeset.Hunk{{
			Removed: lineList("  expect(a).toBe(1);", "  a.should.equal(1);"),
			Added:   lineList("  expect(a).toBe(1);", "  a.should.equal(1);"),
		}}},
		{Path: "e/e_test.go", Status: changeset.StatusModified, Test: true, Hunks: []changeset.Hunk{
			{Removed: lineList("	require.True(t, a)"), Added: lineList("	require.True(t, b)")},
			{Removed: lineList("	t.Fatal(c)")},
		}},
		{Path: "d/gone.go", Status: changeset.StatusDeleted},
		{Path: "d/d.go", Status: changeset.StatusModified, Hunks: []changeset.Hunk{{Removed: lineList("assert(x)")}}},
	}}
	want := []Evidence{
		{Path: "a/gone_test.go", Reason: "test file deleted"},
		{Path: "a/a_test.go", Reason: "3 assertion lines removed, 1 added"},
		{Path: "e/e_test.go", Reason: "2 assertion lines removed, 1 added"},
	}
	if got := evidence(t, p, cs, RuleTestDeletion); !reflect.DeepEqual(got, want) {
		t.Fatalf("G9.test-deletion = %+v, want %+v", got, want)
	}
	off := false
	p.Triggers[RuleTestDeletion].Enabled = &off
	if got := evidence(t, p, cs, RuleTestDeletion); got != nil {
		t.Fatalf("disabled rule fired: %+v", got)
	}
}

func TestSnapshotOnly(t *testing.T) {
	p := policy.Defaults()
	snap := changeset.File{Path: "web/__snapshots__/a.test.ts.snap", Status: changeset.StatusModified}
	golden := changeset.File{Path: "cmd/testdata/out.golden", Status: changeset.StatusModified}
	test := changeset.File{Path: "web/a.test.ts", Status: changeset.StatusModified, Test: true}
	docs := changeset.File{Path: "docs/a.md", Status: changeset.StatusModified}
	want := []Evidence{
		{Path: snap.Path, Reason: "snapshot or golden file changed with no source change"},
		{Path: golden.Path, Reason: "snapshot or golden file changed with no source change"},
	}
	if got := evidence(t, p, changeset.ChangeSet{Files: []changeset.File{snap, test, docs, golden}}, RuleSnapshotOnly); !reflect.DeepEqual(got, want) {
		t.Fatalf("G9.snapshot-only = %+v, want %+v", got, want)
	}
	for _, src := range []string{"web/a.ts", "cmd/main.go", "lib/x.py"} {
		files := []changeset.File{{Path: src, Status: changeset.StatusModified}, snap}
		if got := evidence(t, p, changeset.ChangeSet{Files: files}, RuleSnapshotOnly); got != nil {
			t.Errorf("with source change %s: fired %+v", src, got)
		}
		files = []changeset.File{snap, {Path: src, Status: changeset.StatusModified}}
		if got := evidence(t, p, changeset.ChangeSet{Files: files}, RuleSnapshotOnly); got != nil {
			t.Errorf("with source change %s after the snapshot: fired %+v", src, got)
		}
	}
	if got := evidence(t, p, changeset.ChangeSet{Files: []changeset.File{test, docs}}, RuleSnapshotOnly); got != nil {
		t.Fatalf("no snapshot changed but fired %+v", got)
	}
	off := false
	p.Triggers[RuleSnapshotOnly].Enabled = &off
	if got := evidence(t, p, changeset.ChangeSet{Files: []changeset.File{snap}}, RuleSnapshotOnly); got != nil {
		t.Fatalf("disabled rule fired: %+v", got)
	}
}
