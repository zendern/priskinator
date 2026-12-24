package content

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestG7Rules checks each G7 rule against testdata/g7: the lines that
// should fire do, and the same text in a comment or an unrelated string, a
// safe setting next to the unsafe one, and a credential name in a test file
// do not (ADR 0006, #26).
func TestG7Rules(t *testing.T) {
	pack, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	g7 := pack.Select(func(trigger string) bool { return strings.HasPrefix(trigger, "G7.") })
	got := scanHits(t, g7, loadFixtures(t, "testdata/g7"))
	want := []hit{
		{"app.go", "go-credential-token", 13},
		{"app.go", "go-hardcoded-credential", 14},
		{"app.go", "go-tls-verify-off", 18},
		{"app.go", "go-tls-verify-off", 20},
		{"app.go", "go-jwt-no-algorithms", 22},
		{"app.go", "go-jwt-no-algorithms", 24},
		{"app.go", "go-cors-any-origin", 25},
		{"app.go", "go-cookie-flag-off", 27},
		{"app.go", "go-cookie-flag-off", 29},
		{"app.go", "go-sql-from-strings", 30},
		{"app.go", "go-sql-from-strings", 31},
		{"app.go", "go-credential-token", 34},
		{"app.go", "go-hardcoded-credential", 35},
		{"app.go", "go-hardcoded-credential", 38},
		{"app.go", "go-cors-any-origin", 41},
		{"app.js", "javascript-credential-token", 1},
		{"app.js", "javascript-jwt-no-algorithms", 2},
		{"app.js", "javascript-cors-any-origin", 3},
		{"app.js", "javascript-tls-verify-off", 4},
		{"app.js", "javascript-cookie-flag-off", 5},
		{"app.js", "javascript-sql-from-strings", 6},
		{"app.js", "javascript-hardcoded-credential", 7},
		{"app.py", "python-credential-token", 5},
		{"app.py", "python-hardcoded-credential", 6},
		{"app.py", "python-tls-verify-off", 9},
		{"app.py", "python-tls-verify-off", 11},
		{"app.py", "python-tls-verify-off", 12},
		{"app.py", "python-tls-verify-off", 13},
		{"app.py", "python-jwt-no-algorithms", 14},
		{"app.py", "python-jwt-no-algorithms", 16},
		{"app.py", "python-cors-any-origin", 17},
		{"app.py", "python-cors-any-origin", 19},
		{"app.py", "python-cookie-flag-off", 21},
		{"app.py", "python-cookie-flag-off", 22},
		{"app.py", "python-cookie-flag-off", 23},
		{"app.py", "python-sql-from-strings", 24},
		{"app.py", "python-sql-from-strings", 25},
		{"app.py", "python-sql-from-strings", 26},
		{"app.py", "python-sql-from-strings", 27},
		{"app.py", "python-hardcoded-credential", 31},
		{"app.ts", "typescript-credential-token", 2},
		{"app.ts", "typescript-hardcoded-credential", 3},
		{"app.ts", "typescript-hardcoded-credential", 5},
		{"app.ts", "typescript-tls-verify-off", 6},
		{"app.ts", "typescript-tls-verify-off", 8},
		{"app.ts", "typescript-jwt-no-algorithms", 9},
		{"app.ts", "typescript-jwt-no-algorithms", 11},
		{"app.ts", "typescript-cors-any-origin", 12},
		{"app.ts", "typescript-cors-any-origin", 13},
		{"app.ts", "typescript-cookie-flag-off", 15},
		{"app.ts", "typescript-cookie-flag-off", 16},
		{"app.ts", "typescript-sql-from-strings", 18},
		{"app.ts", "typescript-sql-from-strings", 19},
		{"app.tsx", "tsx-hardcoded-credential", 1},
		{"app.tsx", "tsx-sql-from-strings", 2},
		{"app.tsx", "tsx-jwt-no-algorithms", 4},
		{"app.tsx", "tsx-tls-verify-off", 5},
		{"app.tsx", "tsx-cors-any-origin", 6},
		{"app.tsx", "tsx-cookie-flag-off", 7},
		{"app.tsx", "tsx-credential-token", 8},
		{"app_test.go", "go-credential-token", 4},
		{"settings.py", "python-cors-any-origin", 1},
		{"settings.py", "python-cookie-flag-off", 3},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("G7 matches:\n%v\nwant\n%v", got, want)
	}
	for _, r := range g7.Additions().Rules {
		covered := false
		for _, h := range want {
			covered = covered || h.rule == r.ID
		}
		if !covered {
			t.Errorf("rule %s has no positive case in testdata/g7", r.ID)
		}
	}
}

// TestG7RulesMatchAcrossGrammars keeps the javascript, typescript and tsx
// copies of each G7 rule the same, since one rule is written per grammar.
func TestG7RulesMatchAcrossGrammars(t *testing.T) {
	pack, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	bodies := map[string]map[string]any{}
	for _, r := range pack.Rules {
		if r.Trigger != "G7.security-content" {
			continue
		}
		lang, name, ok := strings.Cut(r.ID, "-")
		if !ok || (lang != "javascript" && lang != "typescript" && lang != "tsx") {
			continue
		}
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(r.doc), &doc); err != nil {
			t.Fatal(err)
		}
		delete(doc, "id")
		delete(doc, "language")
		if bodies[name] == nil {
			bodies[name] = map[string]any{}
		}
		bodies[name][lang] = doc
	}
	if len(bodies) == 0 {
		t.Fatal("no javascript, typescript or tsx G7 rules")
	}
	for name, byLang := range bodies {
		if len(byLang) != 3 || !reflect.DeepEqual(byLang["javascript"], byLang["typescript"]) || !reflect.DeepEqual(byLang["javascript"], byLang["tsx"]) {
			t.Errorf("rule %s differs across javascript, typescript and tsx: %v", name, byLang)
		}
	}
}

// lineDiff returns the lines removed from base and added in head, 1-based,
// by a longest common subsequence of whole lines.
func lineDiff(base, head []string) (removed, added []int) {
	n, m := len(base), len(head)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if base[i] == head[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && base[i] == head[j]:
			i, j = i+1, j+1
		case j < m && (i == n || lcs[i][j+1] >= lcs[i+1][j]):
			added = append(added, j+1)
			j++
		default:
			removed = append(removed, i+1)
			i++
		}
	}
	return removed, added
}

// TestG7GuardRemovals checks the removal rules against testdata/g7-removed:
// each guard a change takes away fires on its removed line, and a guard that
// is only moved or edited, or that a change leaves alone, does not (#26).
func TestG7GuardRemovals(t *testing.T) {
	pack, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	g7 := pack.Select(func(trigger string) bool { return strings.HasPrefix(trigger, "G7.") })
	before := loadFixtures(t, "testdata/g7-removed/base")
	after := loadFixtures(t, "testdata/g7-removed/head")
	var base, head []File
	for i, b := range before {
		h := after[i]
		if b.Path != h.Path {
			t.Fatalf("fixtures out of step: %s and %s", b.Path, h.Path)
		}
		b.Added, h.Added = lineDiff(strings.Split(string(b.Content), "\n"), strings.Split(string(h.Content), "\n"))
		base, head = append(base, b), append(head, h)
	}
	found, err := ScanRemovals(context.Background(), g7, base, head, Options{Binary: astGrep(t)})
	if err != nil {
		t.Fatal(err)
	}
	var got []hit
	for _, f := range found {
		if !f.Removed || f.Message != "auth guard removed" {
			t.Errorf("finding %+v, want a removed auth guard", f)
		}
		got = append(got, hit{f.Path, f.Rule, f.Line})
	}
	want := []hit{
		{"app.js", "javascript-auth-guard-removed", 1},
		{"app.ts", "typescript-auth-guard-removed", 1},
		{"app.ts", "typescript-auth-guard-removed", 3},
		{"app.tsx", "tsx-auth-guard-removed", 1},
		{"routes.go", "go-auth-guard-removed", 4},
		{"views.py", "python-auth-guard-removed", 4},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("removed guards:\n%v\nwant\n%v", got, want)
	}
	for _, r := range g7.Removals().Rules {
		covered := false
		for _, h := range want {
			covered = covered || h.rule == r.ID
		}
		if !covered {
			t.Errorf("rule %s has no positive case in testdata/g7-removed", r.ID)
		}
	}
	// Scan leaves removal rules out, so adding a guard never fires.
	if added, err := Scan(context.Background(), g7.Removals(), head, Options{Binary: astGrep(t)}); err != nil || added != nil {
		t.Errorf("Scan with removal rules = %v, %v; want nothing", added, err)
	}
}
