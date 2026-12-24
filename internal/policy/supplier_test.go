package policy

import (
	"maps"
	"strings"
	"testing"
)

// org approves cheap and mid models on bedrock (the default), cheap and big
// on anthropic, and one model at one endpoint on openai-compatible.
const supplierOrg = `version: 1
ai:
  provider: bedrock
  model: cheap
  allowed:
    - {provider: bedrock, models: [cheap, mid]}
    - {provider: anthropic, models: [cheap, big]}
    - {provider: openai-compatible, models: [local], endpoints: ["https://llm.corp.example"]}
`

// TestAIWithoutOrgBaseline checks the ADR 0025 fail-closed case end to end:
// with no org baseline, a repo can't turn the AI on or say where code goes,
// and each refusal says how to allow it.
func TestAIWithoutOrgBaseline(t *testing.T) {
	repo := "version: 1\nai: {enabled: true, provider: anthropic, model: m, endpoint: \"https://llm.example\", allowed: [{provider: vertex, models: [m]}]}\n"
	res, err := Resolve(nil, []byte(repo))
	if err != nil {
		t.Fatal(err)
	}
	ai := res.Policy.AI
	if ai.IsEnabled() || ai.Provider != "" || ai.Model != "" || ai.Endpoint != "" || ai.Allowed != nil {
		t.Errorf("ai = %+v, want the defaults", ai)
	}
	if len(res.Triggers) != 1 || res.Triggers[0] != TriggerPolicyWeakeningAttempt {
		t.Errorf("triggers = %v", res.Triggers)
	}
	chose := `chooses provider "anthropic" with model "m" at "https://llm.example", but ` + noSupplier
	want := map[string]string{
		"/ai/enabled":  "turns the AI on, but " + noSupplier,
		"/ai/provider": chose,
		"/ai/model":    chose,
		"/ai/endpoint": chose,
		"/ai/allowed":  `adds provider "vertex"; only the org baseline can approve a supplier`,
	}
	got := map[string]string{}
	for _, w := range res.Weakenings {
		got[w.Path] = w.Message
		if w.Applied || w.Rule != "" {
			t.Errorf("%s: %+v, want refused and outside any rule", w.Path, w)
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("weakenings = %v\nwant %v", got, want)
	}
}

func TestAISupplierMessages(t *testing.T) {
	allowed := "(allowed: bedrock: cheap, mid; anthropic: cheap, big; openai-compatible: local)"
	tests := []struct {
		name, org, repo, want string
	}{
		{
			"unlisted provider", supplierOrg, "version: 1\nai: {provider: vertex, model: big}\n",
			`chooses provider "vertex" with model "big", which the org baseline's ai.allowed does not list ` + allowed,
		},
		{
			"model of another provider", supplierOrg, "version: 1\nai: {model: big}\n",
			`chooses provider "bedrock" with model "big", which the org baseline's ai.allowed does not list ` + allowed,
		},
		{
			"new provider needs a model", supplierOrg, "version: 1\nai: {provider: anthropic}\n",
			`chooses provider "anthropic" with model "", which the org baseline's ai.allowed does not list ` + allowed,
		},
		{
			"no allow list", "version: 1\nai: {provider: anthropic, model: big}\n", "version: 1\nai: {model: small}\n",
			`chooses provider "anthropic" with model "small", which the org baseline's ai.allowed does not list (it allows nothing else)`,
		},
		{
			"model with no provider", "version: 1\nai: {enabled: true}\n", "version: 1\nai: {model: m}\n",
			`chooses model "m" with no provider, but ` + noSupplier,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ws := layered(t, tt.org, tt.repo)
			if len(ws) == 0 {
				t.Fatal("nothing refused")
			}
			for _, w := range ws {
				if w.Message != tt.want {
					t.Errorf("%s: %q\nwant %q", w.Path, w.Message, tt.want)
				}
			}
		})
	}
}

func TestAIAllowListNarrowing(t *testing.T) {
	_, ws := layered(t, supplierOrg, "version: 1\nai: {allowed: [{provider: bedrock, models: [cheap, big]}, {provider: openai-compatible, models: [local], endpoints: [\"https://other.example\"]}]}\n")
	want := `adds models [big] for "bedrock"; adds endpoints [https://other.example] for "openai-compatible"; only the org baseline can approve a supplier`
	if len(ws) != 1 || ws[0].Path != "/ai/allowed" || ws[0].Message != want {
		t.Errorf("weakenings = %+v\nwant one at /ai/allowed: %q", ws, want)
	}
	// Every problem is named, not just the first.
	_, ws = layered(t, supplierOrg, "version: 1\nai: {allowed: [{provider: vertex, models: [m]}, {provider: bedrock, models: [big]}]}\n")
	want = `adds provider "vertex"; adds models [big] for "bedrock"; only the org baseline can approve a supplier`
	if len(ws) != 1 || ws[0].Message != want {
		t.Errorf("weakenings = %+v\nwant %q", ws, want)
	}
	// A narrowed list still lets the repo pick from it in the same policy,
	// checked against the org's list.
	got, ws := layered(t, supplierOrg, "version: 1\nai: {provider: anthropic, model: big, allowed: [{provider: anthropic, models: [big]}]}\n")
	if len(ws) != 0 {
		t.Errorf("weakenings = %+v", ws)
	}
	wantChoice(t, got, "anthropic", "big", "")
}

func TestAIRepoKeepsOrgChoice(t *testing.T) {
	// Repeating the org's values, or tuning another AI field, changes nothing.
	for _, repo := range []string{
		"version: 1\nai: {timeout_seconds: 10}\n",
		"version: 1\nai: {provider: bedrock, model: cheap}\n",
		"version: 1\nai: {provider: bedrock}\n",
	} {
		got, ws := layered(t, supplierOrg, repo)
		if len(ws) != 0 {
			t.Errorf("%q: weakenings %+v", repo, ws)
		}
		wantChoice(t, got, "bedrock", "cheap", "")
	}
	// A model or endpoint doesn't carry over to another provider.
	org := "version: 1\nai: {provider: openai-compatible, model: local, endpoint: \"https://llm.corp.example\", allowed: [{provider: anthropic, models: [big]}]}\n"
	got, ws := layered(t, org, "version: 1\nai: {provider: anthropic, model: big}\n")
	if len(ws) != 0 {
		t.Errorf("weakenings = %+v", ws)
	}
	wantChoice(t, got, "anthropic", "big", "")
}

func TestAIEnableAlreadyOn(t *testing.T) {
	// The org turned the AI on without naming a provider: repeating it is no
	// change, so nothing is refused.
	got, ws := layered(t, "version: 1\nai: {enabled: true}\n", "version: 1\nai: {enabled: true}\n")
	if len(ws) != 0 || !got.AI.IsEnabled() {
		t.Errorf("ai = %+v, weakenings %+v", got.AI, ws)
	}
	// An allow list alone approves a supplier.
	got, ws = layered(t, "version: 1\nai: {allowed: [{provider: vertex, models: [m]}]}\n", "version: 1\nai: {enabled: true}\n")
	if len(ws) != 0 || !got.AI.IsEnabled() {
		t.Errorf("ai = %+v, weakenings %+v", got.AI, ws)
	}
	// Turning it off is always allowed when it isn't required.
	got, ws = layered(t, "", "version: 1\nai: {enabled: false}\n")
	if len(ws) != 0 || got.AI.IsEnabled() || got.AI.Enabled == nil {
		t.Errorf("ai = %+v, weakenings %+v", got.AI, ws)
	}
}

func TestAIAllowListIsCopied(t *testing.T) {
	org := mustParse(t, supplierOrg)
	check := func(what string) {
		t.Helper()
		if org.AI.Allowed[0].Models[0] != "cheap" || org.AI.Allowed[2].Endpoints[0] != "https://llm.corp.example" {
			t.Errorf("%s shares the org's allow list", what)
		}
	}
	mutate := func(p *Policy) {
		p.AI.Allowed[0].Models[0] = "changed"
		p.AI.Allowed[2].Endpoints[0] = "changed"
	}
	mutate(Overlay(Defaults(), org))
	check("Overlay")
	mutate(clone(org))
	check("clone")
	repo := mustParse(t, "version: 1\nai: {allowed: [{provider: bedrock, models: [cheap]}]}\n")
	merged, _ := Merge(org, repo)
	merged.AI.Allowed[0].Models[0] = "changed"
	if repo.AI.Allowed[0].Models[0] != "cheap" {
		t.Error("Merge shares the repo's allow list")
	}
	if cloneSuppliers(nil) != nil {
		t.Error("cloneSuppliers(nil) is not nil")
	}
}

func TestAIAllowListSchema(t *testing.T) {
	if _, err := Parse([]byte(supplierOrg)); err != nil {
		t.Fatalf("valid allow list rejected: %v", err)
	}
	for name, doc := range map[string]string{
		"unknown provider": "version: 1\nai: {allowed: [{provider: acme, models: [m]}]}\n",
		"no models":        "version: 1\nai: {allowed: [{provider: vertex}]}\n",
		"empty models":     "version: 1\nai: {allowed: [{provider: vertex, models: []}]}\n",
		"duplicate model":  "version: 1\nai: {allowed: [{provider: vertex, models: [m, m]}]}\n",
		"plain http":       "version: 1\nai: {allowed: [{provider: vertex, models: [m], endpoints: [\"http://a.example\"]}]}\n",
		"unknown key":      "version: 1\nai: {allowed: [{provider: vertex, models: [m], region: us}]}\n",
		"old list key":     "version: 1\nai: {allowed_models: [m]}\n",
	} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	_, err := Parse([]byte("version: 1\nai: {allowed: [{provider: vertex, models: [a]}, {provider: vertex, models: [b]}]}\n"))
	if err == nil || !strings.Contains(err.Error(), `provider "vertex" is listed twice`) || !strings.Contains(err.Error(), "/ai/allowed/1/provider") {
		t.Errorf("duplicate provider = %v", err)
	}
}
