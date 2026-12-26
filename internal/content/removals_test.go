package content

import (
	"context"
	"reflect"
	"testing"
)

func TestNetRemovals(t *testing.T) {
	f := func(path, rule string, line int, text string) Finding {
		return Finding{Path: path, Rule: rule, Line: line, text: text}
	}
	removed := []Finding{
		f("a.go", "guard", 3, "r.Use(auth)"),
		f("a.go", "guard", 5, "r.With(Login)"),
		f("a.go", "guard", 7, "r.Use(admin)"),
		f("a.go", "other", 8, "r.Use(auth)"),
		f("b.go", "guard", 2, "r.Use(auth)"),
	}
	added := []Finding{
		// Moved: pairs with line 5 by text, though line 3 comes first.
		f("a.go", "guard", 9, "r.With(Login)"),
		// Reworded: pairs by count with the first unpaired removal, line 3.
		f("a.go", "guard", 10, "r.Use(authV2)"),
		// Another file and another rule never pair.
		f("c.go", "guard", 1, "r.Use(auth)"),
		f("a.go", "third", 1, "r.Use(admin)"),
	}
	got := netRemovals(removed, added)
	want := []Finding{
		{Path: "a.go", Rule: "guard", Line: 7, Removed: true, text: "r.Use(admin)"},
		{Path: "a.go", Rule: "other", Line: 8, Removed: true, text: "r.Use(auth)"},
		{Path: "b.go", Rule: "guard", Line: 2, Removed: true, text: "r.Use(auth)"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("netRemovals =\n%+v\nwant\n%+v", got, want)
	}
	// Two different rewordings cancel two removals.
	got = netRemovals([]Finding{f("a.go", "guard", 1, "a"), f("a.go", "guard", 2, "b"), f("a.go", "guard", 3, "c")}, []Finding{f("a.go", "guard", 5, "a2"), f("a.go", "guard", 6, "b2")})
	if len(got) != 1 || got[0].Line != 3 {
		t.Fatalf("netRemovals = %+v, want line 3 left", got)
	}
	// Two copies of one guard, one kept: one removal is left.
	got = netRemovals([]Finding{f("a.go", "guard", 1, "x"), f("a.go", "guard", 2, "x")}, []Finding{f("a.go", "guard", 4, "x")})
	if len(got) != 1 || got[0].Line != 2 {
		t.Fatalf("netRemovals = %+v, want line 2 left", got)
	}
}

func TestScanRemovalsRunsNothingWithoutWork(t *testing.T) {
	missing := Options{Binary: "/nonexistent/ast-grep"}
	guard := mustPack(t, "id: guard\nlanguage: go\nmetadata: {trigger: G7.security-content, fires_on: removal}\nrule: {kind: comment}\n")
	file := []File{{Path: "a.go", Content: []byte("package a // x\n"), Added: []int{1}}}
	if got, err := ScanRemovals(context.Background(), mustPack(t, nolintRule), file, file, missing); got != nil || err != nil {
		t.Fatalf("no removal rules: %v, %v", got, err)
	}
	if got, err := ScanRemovals(context.Background(), guard, nil, file, missing); got != nil || err != nil {
		t.Fatalf("no base files: %v, %v", got, err)
	}
	if _, err := ScanRemovals(context.Background(), guard, file, nil, missing); err == nil {
		t.Fatal("a missing ast-grep must fail the base scan")
	}
}

func TestScanRemovalsFailsWhenTheHeadScanFails(t *testing.T) {
	guard := mustPack(t, "id: guard\nlanguage: go\nmetadata: {trigger: G7.security-content, fires_on: removal}\nrule: {kind: comment, regex: guard}\n")
	base := []File{{Path: "a.go", Content: []byte("package a\n\n// guard\n"), Added: []int{3}}}
	head := []File{{Path: "../a.go", Content: []byte("package a\n"), Added: []int{1}}}
	if _, err := ScanRemovals(context.Background(), guard, base, head, Options{Binary: astGrep(t)}); err == nil {
		t.Fatal("a failed head scan must fail ScanRemovals")
	}
	found, err := ScanRemovals(context.Background(), guard, base, nil, Options{Binary: astGrep(t)})
	if err != nil || len(found) != 1 || !found[0].Removed || found[0].Line != 3 || found[0].text != "" {
		t.Fatalf("ScanRemovals = %+v, %v; want the removed guard on line 3", found, err)
	}
}
