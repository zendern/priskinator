package content

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const nolintRule = `id: go-nolint
language: go
message: nolint suppression
metadata:
  trigger: G9.suppressions
rule:
  kind: comment
  regex: '^//\s*nolint'
`

const skipRule = `id: py-skip
language: Python
severity: warning
message: test skipped
metadata:
  trigger: G9.test-skips
rule:
  pattern: pytest.mark.skip
`

func mustPack(t *testing.T, data string) Pack {
	t.Helper()
	p, err := ParsePack([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParsePackReadsEveryDocument(t *testing.T) {
	p := mustPack(t, nolintRule+"---\n"+skipRule)
	if len(p.Rules) != 2 {
		t.Fatalf("got %d rules, want 2", len(p.Rules))
	}
	r := p.Rules[1]
	if r.ID != "py-skip" || r.Trigger != "G9.test-skips" || r.Language != "python" {
		t.Fatalf("rule = %+v", r)
	}
	if !strings.Contains(p.Rules[0].doc, "regex: '^//\\s*nolint'") || !strings.Contains(p.Rules[0].doc, "id: go-nolint") {
		t.Fatalf("doc = %q", p.Rules[0].doc)
	}
	if got := p.inline(); !strings.Contains(got, "---\n") || !strings.HasPrefix(got, p.Rules[0].doc) || !strings.HasSuffix(got, p.Rules[1].doc) {
		t.Fatalf("inline = %q", got)
	}
}

func TestParsePackRejectsInvalidRules(t *testing.T) {
	cases := map[string]struct {
		yaml, want string
	}{
		"not yaml":             {"id: [", "rule 0:"},
		"not a mapping":        {"- a\n", "rule 0:"},
		"no id":                {"language: go\nmetadata: {trigger: x}\n", "rule 0: id is required"},
		"unsupported language": {"id: r\nlanguage: cobol\nmetadata: {trigger: x}\n", `r: unsupported language "cobol"`},
		"no trigger":           {"id: r\nlanguage: go\n", "r: metadata.trigger is required"},
		"error severity":       {"id: r\nlanguage: go\nseverity: error\nmetadata: {trigger: x}\n", `r: severity "error" not allowed`},
		"duplicate id":         {nolintRule + "---\n" + nolintRule, `duplicate rule id "go-nolint"`},
		"second rule invalid":  {nolintRule + "---\nid: r\n", "rule 1: r: unsupported language"},
		"unknown fires_on":     {"id: r\nlanguage: go\nmetadata: {trigger: x, fires_on: addition}\n", `r: metadata.fires_on "addition" not allowed`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParsePack([]byte(tc.yaml))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ParsePack error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestParsePackAllowsEveryNonErrorSeverity(t *testing.T) {
	for _, sev := range []string{"hint", "info", "warning"} {
		if _, err := ParsePack([]byte("id: r\nlanguage: go\nseverity: " + sev + "\nmetadata: {trigger: x}\n")); err != nil {
			t.Errorf("severity %s: %v", sev, err)
		}
	}
	if p := mustPack(t, ""); len(p.Rules) != 0 {
		t.Fatalf("empty input gave %+v", p)
	}
}

func TestDefaultLoadsTheShippedPacks(t *testing.T) {
	p, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range p.Rules {
		if r.Trigger == "" || r.Language == "" {
			t.Errorf("shipped rule %+v lacks a trigger or language", r)
		}
	}
}

func TestLoadDirMergesPacksInNameOrder(t *testing.T) {
	fsys := fstest.MapFS{
		"rules/b.yml":       {Data: []byte(skipRule)},
		"rules/a.yml":       {Data: []byte(nolintRule)},
		"rules/README.md":   {Data: []byte("not a rule")},
		"rules/old.yaml":    {Data: []byte("not read")},
		"rules/sub/c.yml":   {Data: []byte("id: [")},
		"other/ignored.yml": {Data: []byte("id: [")},
	}
	p, err := loadDir(fsys, "rules")
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{p.Rules[0].ID, p.Rules[1].ID}; len(p.Rules) != 2 || !slices.Equal(got, []string{"go-nolint", "py-skip"}) {
		t.Fatalf("rules = %+v", p.Rules)
	}
}

func TestLoadDirErrors(t *testing.T) {
	cases := map[string]struct {
		fsys fstest.MapFS
		want string
	}{
		"missing dir":        {fstest.MapFS{}, "open rules"},
		"invalid pack":       {fstest.MapFS{"rules/a.yml": {Data: []byte("id: r\n")}}, "a.yml: rule 0: r: unsupported language"},
		"duplicate in packs": {fstest.MapFS{"rules/a.yml": {Data: []byte(nolintRule)}, "rules/b.yml": {Data: []byte(nolintRule)}}, `b.yml: duplicate rule id "go-nolint"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := loadDir(tc.fsys, "rules")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("loadDir error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestSelectTriggersAndWants(t *testing.T) {
	p := mustPack(t, nolintRule+"---\n"+skipRule+"---\nid: go-other\nlanguage: go\nmetadata: {trigger: G9.suppressions}\n")
	if got := p.Triggers(); !slices.Equal(got, []string{"G9.suppressions", "G9.test-skips"}) {
		t.Fatalf("Triggers = %v", got)
	}
	py := p.Select(func(trigger string) bool { return trigger == "G9.test-skips" })
	if len(py.Rules) != 1 || py.Rules[0].ID != "py-skip" {
		t.Fatalf("Select = %+v", py.Rules)
	}
	for name, want := range map[string]bool{"a/b.go": true, "x.py": true, "x.pyi": true, "x.ts": false, "go": false, "x.GO": false} {
		if got := p.Wants(name); got != want {
			t.Errorf("Wants(%q) = %v, want %v", name, got, want)
		}
	}
	if py.Wants("a.go") {
		t.Error("a pack with only Python rules wants a Go file")
	}
	if (Pack{}).Triggers() != nil {
		t.Error("an empty pack has triggers")
	}
}

func TestRemovalRulesAreKeptApart(t *testing.T) {
	p := mustPack(t, nolintRule+"---\nid: guard\nlanguage: go\nmetadata: {trigger: G7.security-content, fires_on: removal}\nrule: {kind: comment}\n")
	if p.Rules[0].OnRemoval || !p.Rules[1].OnRemoval {
		t.Fatalf("rules = %+v, want only the second to fire on removal", p.Rules)
	}
	if a, r := p.Additions(), p.Removals(); len(a.Rules) != 1 || a.Rules[0].ID != "go-nolint" || len(r.Rules) != 1 || r.Rules[0].ID != "guard" {
		t.Fatalf("Additions = %+v, Removals = %+v", a, r)
	}
}
