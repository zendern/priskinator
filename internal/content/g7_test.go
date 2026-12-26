package content

import (
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestG7Rules checks each G7 rule against testdata/g7: the lines that
// should fire do, and the same text in a comment or an unrelated string, and
// a safe setting next to the unsafe one, do not (ADR 0006, #26).
func TestG7Rules(t *testing.T) {
	pack, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	g7 := pack.Select(func(trigger string) bool { return strings.HasPrefix(trigger, "G7.") })
	got := scanHits(t, g7, loadFixtures(t, "testdata/g7"))
	want := []hit{
		{"app.go", "go-tls-verify-off", 14},
		{"app.go", "go-tls-verify-off", 16},
		{"app.go", "go-jwt-no-algorithms", 18},
		{"app.go", "go-jwt-no-algorithms", 20},
		{"app.go", "go-cors-any-origin", 21},
		{"app.go", "go-cookie-flag-off", 23},
		{"app.go", "go-cookie-flag-off", 25},
		{"app.go", "go-sql-from-strings", 26},
		{"app.go", "go-sql-from-strings", 27},
		{"app.go", "go-cors-any-origin", 33},
		{"app.js", "javascript-jwt-no-algorithms", 1},
		{"app.js", "javascript-cors-any-origin", 2},
		{"app.js", "javascript-tls-verify-off", 3},
		{"app.js", "javascript-cookie-flag-off", 4},
		{"app.js", "javascript-sql-from-strings", 5},
		{"app.py", "python-tls-verify-off", 5},
		{"app.py", "python-tls-verify-off", 7},
		{"app.py", "python-tls-verify-off", 8},
		{"app.py", "python-tls-verify-off", 9},
		{"app.py", "python-jwt-no-algorithms", 10},
		{"app.py", "python-jwt-no-algorithms", 12},
		{"app.py", "python-cors-any-origin", 13},
		{"app.py", "python-cors-any-origin", 15},
		{"app.py", "python-cookie-flag-off", 17},
		{"app.py", "python-cookie-flag-off", 18},
		{"app.py", "python-cookie-flag-off", 19},
		{"app.py", "python-sql-from-strings", 20},
		{"app.py", "python-sql-from-strings", 21},
		{"app.py", "python-sql-from-strings", 22},
		{"app.py", "python-sql-from-strings", 23},
		{"app.ts", "typescript-tls-verify-off", 2},
		{"app.ts", "typescript-tls-verify-off", 4},
		{"app.ts", "typescript-jwt-no-algorithms", 5},
		{"app.ts", "typescript-jwt-no-algorithms", 7},
		{"app.ts", "typescript-cors-any-origin", 8},
		{"app.ts", "typescript-cors-any-origin", 9},
		{"app.ts", "typescript-cookie-flag-off", 11},
		{"app.ts", "typescript-cookie-flag-off", 12},
		{"app.ts", "typescript-sql-from-strings", 14},
		{"app.ts", "typescript-sql-from-strings", 15},
		{"app.tsx", "tsx-sql-from-strings", 1},
		{"app.tsx", "tsx-jwt-no-algorithms", 3},
		{"app.tsx", "tsx-tls-verify-off", 4},
		{"app.tsx", "tsx-cors-any-origin", 5},
		{"app.tsx", "tsx-cookie-flag-off", 6},
		{"settings.py", "python-cors-any-origin", 1},
		{"settings.py", "python-cookie-flag-off", 3},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("G7 matches:\n%v\nwant\n%v", got, want)
	}
	for _, r := range g7.Rules {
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
