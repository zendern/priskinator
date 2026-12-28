package policy

import (
	"fmt"
	"slices"
	"time"
)

// MaxWaiverDays is how far ahead a waiver may expire. One that expires later
// doesn't apply yet (ADR 0045).
const MaxWaiverDays = 90

// Waiver keeps one rule from firing for some paths until a date (ADR 0009,
// ADR 0045).
type Waiver struct {
	ID            string   `yaml:"id"`
	Rule          string   `yaml:"rule"`
	Paths         []string `yaml:"paths"`
	Justification string   `yaml:"justification"`
	Owner         string   `yaml:"owner"`
	// Expires is the last day the waiver applies, as YYYY-MM-DD in UTC.
	Expires string `yaml:"expires"`
}

const day = 24 * time.Hour

// DaysLeft returns how many days after now's the waiver's last day is. It is
// negative once the waiver has expired, or when its date can't be read.
func (w Waiver) DaysLeft(now time.Time) int {
	last, err := time.Parse(time.DateOnly, w.Expires)
	if err != nil {
		return -1
	}
	return int(last.Sub(now.UTC().Truncate(day)) / day)
}

// Active reports whether the waiver applies at now.
func (w Waiver) Active(now time.Time) bool {
	left := w.DaysLeft(now)
	return left >= 0 && left <= MaxWaiverDays
}

// path is where the waiver is reported, by ID because its place in the list
// can change.
func (w Waiver) path() string { return "/waivers/" + w.ID }

// waives describes the waiver in a loosening.
func (w Waiver) waives() string {
	return fmt.Sprintf("waives %s for %v until %s (owner %s): %s", w.Rule, w.Paths, w.Expires, w.Owner, w.Justification)
}

func (w Waiver) equal(o Waiver) bool {
	return w.ID == o.ID && w.Rule == o.Rule && slices.Equal(w.Paths, o.Paths) &&
		w.Justification == o.Justification && w.Owner == o.Owner && w.Expires == o.Expires
}

func waiverIndex(ws []Waiver, id string) int {
	return slices.IndexFunc(ws, func(w Waiver) bool { return w.ID == id })
}

func cloneWaivers(ws []Waiver) []Waiver {
	out := slices.Clone(ws)
	for i := range out {
		out[i].Paths = slices.Clone(out[i].Paths)
	}
	return out
}

// mergeWaivers adds the repo's waivers to out. Waiving a rule for some paths is
// switching it off there, so a repo may waive exactly the rules it may switch
// off: not one the org baseline configures. It can't change an org waiver.
func mergeWaivers(out *Policy, repo []Waiver, locked func(path string) bool, report func(Weakening)) {
	for _, w := range repo {
		if i := waiverIndex(out.Waivers, w.ID); i >= 0 {
			if !w.equal(out.Waivers[i]) {
				report(Weakening{Rule: w.Rule, Path: w.path(), Message: "reuses the ID of a waiver in the baseline"})
			}
			continue
		}
		if locked("/triggers/" + w.Rule + "/enabled") {
			report(Weakening{Rule: w.Rule, Path: w.path(), Message: "waives " + w.Rule + ", which the org baseline sets"})
			continue
		}
		out.Waivers = append(out.Waivers, cloneWaivers([]Waiver{w})...)
		report(Weakening{Rule: w.Rule, Path: w.path(), Message: w.waives(), Applied: true})
	}
}

// widerWaivers returns a loosening for each waiver in to that from doesn't
// have, or that waives more than from's: another rule, more paths or a later
// date.
func widerWaivers(from, to []Waiver) []Weakening {
	var out []Weakening
	for _, w := range to {
		if i := waiverIndex(from, w.ID); i >= 0 {
			f := from[i]
			// Dates in this form sort as text.
			if w.Rule == f.Rule && len(difference(w.Paths, f.Paths)) == 0 && w.Expires <= f.Expires {
				continue
			}
		}
		out = append(out, Weakening{Rule: w.Rule, Path: w.path(), Message: w.waives()})
	}
	return out
}

// checkWaivers enforces what the schema can't: real dates and one waiver per ID.
func checkWaivers(ws []Waiver, add func(path, format string, args ...any)) {
	for i, w := range ws {
		at := fmt.Sprintf("/waivers/%d", i)
		if _, err := time.Parse(time.DateOnly, w.Expires); err != nil {
			add(at+"/expires", "%q is not a date like 2027-01-31", w.Expires)
		}
		if waiverIndex(ws, w.ID) != i {
			add(at+"/id", "waiver %q is listed twice", w.ID)
		}
	}
}
