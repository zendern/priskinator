package triggers

import (
	"slices"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/zendern/priskinator/internal/policy"
)

// Waived is a waiver that names a file that fired its rule.
type Waived struct {
	Waiver policy.Waiver
	Path   string
	// Active is false for a waiver that has expired or expires too far ahead:
	// the rule still fired for the file.
	Active bool
}

// Waive takes the files out of hits that one of p's waivers covers at now, and
// drops a hit with no file left (ADR 0045). It returns what it did, along with
// the waivers that would have covered a file but don't apply. A hit for a rule
// p doesn't define can't be waived.
func Waive(p *policy.Policy, hits []Hit, now time.Time) (kept []Hit, waived []Waived) {
	for _, h := range hits {
		t := p.Triggers[h.Rule]
		if t == nil {
			kept = append(kept, h)
			continue
		}
		var files []Evidence
		for _, f := range h.Files {
			w, ok := waiver(p, h.Rule, f, now)
			if ok {
				waived = append(waived, w)
			}
			if !w.Active {
				files = append(files, f)
			}
		}
		if len(files) == 0 {
			continue
		}
		// Without the waived files, the rest can all be comment-only.
		h.Files, h.Risk = files, risk(p, t, files)
		kept = append(kept, h)
	}
	return kept, waived
}

// waiver returns the waiver for f under rule, an active one if there is any.
func waiver(p *policy.Policy, rule string, f Evidence, now time.Time) (Waived, bool) {
	var found Waived
	ok := false
	for _, w := range p.Waivers {
		if w.Rule != rule || !covers(p, w, f) {
			continue
		}
		if w.Active(now) {
			return Waived{Waiver: w, Path: f.Path, Active: true}, true
		}
		if !ok {
			found, ok = Waived{Waiver: w, Path: f.Path}, true
		}
	}
	return found, ok
}

// covers reports whether w's paths match f, and its old path if it has one, so
// that a file can't move into a waived place. Unlike a rule's glob, one that
// doesn't parse matches nothing.
func covers(p *policy.Policy, w policy.Waiver, f Evidence) bool {
	return inScope(p, w, f.Path) && (f.OldPath == "" || inScope(p, w, f.OldPath))
}

func inScope(p *policy.Policy, w policy.Waiver, path string) bool {
	fold := foldsCase(p)
	if fold {
		path = strings.ToLower(path)
	}
	return slices.ContainsFunc(w.Paths, func(g string) bool {
		if fold {
			g = strings.ToLower(g)
		}
		ok, err := doublestar.Match(g, path)
		return ok && err == nil
	})
}

// foldsCase reports whether p matches paths whatever their case.
func foldsCase(p *policy.Policy) bool { return p.Match.CaseSensitive == nil || !*p.Match.CaseSensitive }
