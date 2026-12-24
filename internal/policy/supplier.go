package policy

import (
	"fmt"
	"slices"
	"strings"
)

// noSupplier ends a refusal message where the baseline approves no provider.
const noSupplier = "no org baseline approves a provider; set ai.provider or ai.allowed in the org baseline"

// choice is where an AI assessment would send code and what would run there.
type choice struct {
	provider, model, endpoint string
}

func (c choice) String() string {
	s := fmt.Sprintf("provider %q with model %q", c.provider, c.model)
	if c.provider == "" {
		s = fmt.Sprintf("model %q with no provider", c.model)
	}
	if c.endpoint != "" {
		s += fmt.Sprintf(" at %q", c.endpoint)
	}
	return s
}

// mergeSupplier applies a repo's provider, model, endpoint and allow list
// over base (ADR 0025). The repo may pick the baseline's defaults or anything
// the baseline's allow list permits, and may narrow the allow list; anything
// else is refused, whichever layer set the baseline, because where code goes
// is the org's decision.
func mergeSupplier(out *AI, base, repo AI, refuse refuseFn) {
	if repo.Allowed != nil {
		if wider := widens(repo.Allowed, base.Allowed); len(wider) > 0 {
			refuse("/ai/allowed", "%s; only the org baseline can approve a supplier", strings.Join(wider, "; "))
		} else {
			out.Allowed = cloneSuppliers(repo.Allowed)
		}
	}

	def := choice{base.Provider, base.Model, base.Endpoint}
	want := def
	if repo.Provider != "" && repo.Provider != base.Provider {
		// A model or endpoint belongs to its provider, so neither carries
		// over to another one.
		want = choice{provider: repo.Provider}
	}
	if repo.Model != "" {
		want.model = repo.Model
	}
	if repo.Endpoint != "" {
		want.endpoint = repo.Endpoint
	}
	if want == def {
		return
	}
	if permitted(want, base.Allowed) {
		out.Provider, out.Model, out.Endpoint = want.provider, want.model, want.endpoint
		return
	}
	why := "which the org baseline's ai.allowed does not list (" + describe(base.Allowed) + ")"
	if !base.HasSupplier() {
		why = "but " + noSupplier
	}
	for _, f := range []struct{ path, repo, base string }{
		{"/ai/provider", repo.Provider, base.Provider},
		{"/ai/model", repo.Model, base.Model},
		{"/ai/endpoint", repo.Endpoint, base.Endpoint},
	} {
		if f.repo != "" && f.repo != f.base {
			refuse(f.path, "chooses %s, %s", want, why)
		}
	}
}

// permitted reports whether the allow list has c's provider with c's model,
// and c's endpoint when it names one.
func permitted(c choice, allowed []Supplier) bool {
	return slices.ContainsFunc(allowed, func(s Supplier) bool {
		return s.Provider == c.provider && slices.Contains(s.Models, c.model) &&
			(c.endpoint == "" || slices.Contains(s.Endpoints, c.endpoint))
	})
}

// widens describes each provider, model or endpoint repo lists that base
// does not.
func widens(repo, base []Supplier) []string {
	var out []string
	for _, r := range repo {
		i := slices.IndexFunc(base, func(b Supplier) bool { return b.Provider == r.Provider })
		if i < 0 {
			out = append(out, fmt.Sprintf("adds provider %q", r.Provider))
			continue
		}
		if extra := difference(r.Models, base[i].Models); len(extra) > 0 {
			out = append(out, fmt.Sprintf("adds models %v for %q", extra, r.Provider))
		}
		if extra := difference(r.Endpoints, base[i].Endpoints); len(extra) > 0 {
			out = append(out, fmt.Sprintf("adds endpoints %v for %q", extra, r.Provider))
		}
	}
	return out
}

// describe lists an allow list for a message: each provider and its models.
func describe(allowed []Supplier) string {
	if len(allowed) == 0 {
		return "it allows nothing else"
	}
	parts := make([]string, 0, len(allowed))
	for _, s := range allowed {
		parts = append(parts, s.Provider+": "+strings.Join(s.Models, ", "))
	}
	return "allowed: " + strings.Join(parts, "; ")
}

func cloneSuppliers(in []Supplier) []Supplier {
	if in == nil {
		return nil
	}
	out := make([]Supplier, 0, len(in))
	for _, s := range in {
		out = append(out, Supplier{Provider: s.Provider, Models: slices.Clone(s.Models), Endpoints: slices.Clone(s.Endpoints)})
	}
	return out
}
