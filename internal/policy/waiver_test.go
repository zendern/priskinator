package policy

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func waiverYAML(id, rule, paths, expires string) string {
	return fmt.Sprintf("  - {id: %s, rule: %s, paths: [%s], justification: why, owner: ana, expires: %s}\n", id, rule, paths, expires)
}

func TestWaiverDaysLeft(t *testing.T) {
	// Already the 2nd in UTC.
	now := time.Date(2027, 1, 1, 22, 0, 0, 0, time.FixedZone("", -5*3600))
	for expires, want := range map[string]struct {
		left   int
		active bool
	}{
		"2027-01-01": {-1, false},
		"2027-01-02": {0, true},
		"2027-01-03": {1, true},
		"2027-04-02": {90, true},
		"2027-04-03": {91, false},
		"soon":       {-1, false},
	} {
		w := Waiver{Expires: expires}
		if got := w.DaysLeft(now); got != want.left || w.Active(now) != want.active {
			t.Errorf("%s: %d days left, active %v, want %+v", expires, got, w.Active(now), want)
		}
	}
	if (Waiver{Expires: "2027-01-02"}).Active(time.Time{}) {
		t.Error("a waiver is active without a time")
	}
}

func TestParseWaivers(t *testing.T) {
	want := []Waiver{{ID: "W-1", Rule: "G3.lint-config", Paths: []string{"a/**"}, Justification: "why", Owner: "ana", Expires: "2027-01-31"}}
	for _, date := range []string{"2027-01-31", `"2027-01-31"`} {
		p, err := Parse([]byte("version: 1\nwaivers:\n" + waiverYAML("W-1", "G3.lint-config", `"a/**"`, date)))
		if err != nil || !reflect.DeepEqual(p.Waivers, want) {
			t.Errorf("%s: Parse = %+v, %v, want %+v", date, p, err, want)
		}
	}
	for name, tc := range map[string]struct{ waivers, want string }{
		"no such day":     {waiverYAML("W-1", "G3.x", "a", `"2027-02-30"`), `/waivers/0/expires: "2027-02-30" is not a date`},
		"a time of day":   {waiverYAML("W-1", "G3.x", "a", "2027-01-31T10:00:00Z"), `/waivers/0/expires: "2027-01-31T10:00:00Z" is not a date`},
		"no date":         {waiverYAML("W-1", "G3.x", "a", "never"), "/waivers/0/expires"},
		"not a rule":      {waiverYAML("W-1", "oversize", "a", "2027-01-31"), "/waivers/0/rule"},
		"no paths":        {waiverYAML("W-1", "G3.x", "", "2027-01-31"), "/waivers/0/paths"},
		"bad glob":        {waiverYAML("W-1", "G3.x", "/a", "2027-01-31"), "/waivers/0/paths/0: glob"},
		"twice":           {waiverYAML("W-1", "G3.x", "a", "2027-01-31") + waiverYAML("W-1", "G4.x", "a", "2027-01-31"), `/waivers/1/id: waiver "W-1" is listed twice`},
		"missing details": {"  - {id: W-1, rule: G3.x, paths: [a]}\n", "missing properties 'justification', 'owner', 'expires'"},
	} {
		if _, err := Parse([]byte("version: 1\nwaivers:\n" + tc.waivers)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tc.want)
		}
	}
}

// A repo may waive exactly the rules it may switch off (ADR 0020).
func TestResolveWaivers(t *testing.T) {
	org := []byte("version: 1\ntriggers:\n  G1.ci-workflows: {risk: high}\nwaivers:\n" + waiverYAML("ORG-1", "G1.ci-workflows", "org", "2027-01-31"))
	repo := []byte("version: 1\nwaivers:\n" +
		waiverYAML("ORG-1", "G1.ci-workflows", "everything", "2027-01-31") +
		waiverYAML("W-1", "G1.ci-workflows", "a", "2027-01-31") +
		waiverYAML("W-2", "G3.lint-config", "a", "2027-01-31"))
	res, err := Resolve(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, w := range res.Policy.Waivers {
		ids = append(ids, w.ID+" "+w.Paths[0])
	}
	if !slices.Equal(ids, []string{"ORG-1 org", "W-2 a"}) || !slices.Equal(res.Triggers, []string{TriggerPolicyWeakeningAttempt}) {
		t.Errorf("waivers = %q, triggers = %v", ids, res.Triggers)
	}
	want := []Weakening{
		{Rule: "G1.ci-workflows", Path: "/waivers/ORG-1", Message: "reuses the ID of a waiver in the baseline"},
		{Rule: "G1.ci-workflows", Path: "/waivers/W-1", Message: "waives G1.ci-workflows, which the org baseline sets"},
		{Rule: "G3.lint-config", Path: "/waivers/W-2", Message: "waives G3.lint-config for [a] until 2027-01-31 (owner ana): why", Applied: true},
	}
	if !reflect.DeepEqual(res.Weakenings, want) {
		t.Errorf("weakenings = %+v\nwant %+v", res.Weakenings, want)
	}
}

func TestLooseningsNamesWaivers(t *testing.T) {
	policyWith := func(waivers string) *Policy {
		if waivers == "" {
			return resolved(t, "version: 1\n")
		}
		return resolved(t, "version: 1\nwaivers:\n"+waivers)
	}
	before := waiverYAML("W-1", "G3.lint-config", "a, b", "2027-01-31")
	for name, tc := range map[string]struct {
		from, to string
		want     bool
	}{
		"new":           {"", before, true},
		"one of two":    {waiverYAML("W-0", "G3.lint-config", "a", "2027-01-31"), waiverYAML("W-0", "G3.lint-config", "a", "2027-01-31") + before, true},
		"same":          {before, before, false},
		"gone":          {before, "", false},
		"narrower":      {before, waiverYAML("W-1", "G3.lint-config", "b", "2027-01-30"), false},
		"another path":  {before, waiverYAML("W-1", "G3.lint-config", "a, c", "2027-01-31"), true},
		"another rule":  {before, waiverYAML("W-1", "G4.hook-managers", "a, b", "2027-01-31"), true},
		"a later date":  {before, waiverYAML("W-1", "G3.lint-config", "a, b", "2027-02-01"), true},
		"another owner": {before, strings.Replace(before, "ana", "bo", 1), false},
	} {
		got := Loosenings(policyWith(tc.from), policyWith(tc.to))
		if tc.want != (len(got) == 1 && got[0].Path == "/waivers/W-1" && strings.HasPrefix(got[0].Message, "waives G")) || (!tc.want && got != nil) {
			t.Errorf("%s: Loosenings = %+v, want one: %v", name, got, tc.want)
		}
	}
}

func TestWaiverEqual(t *testing.T) {
	w := Waiver{ID: "i", Rule: "r", Paths: []string{"p"}, Justification: "j", Owner: "o", Expires: "e"}
	if !w.equal(w) {
		t.Error("a waiver differs from itself")
	}
	for i := range reflect.TypeFor[Waiver]().NumField() {
		o := w
		if f := reflect.ValueOf(&o).Elem().Field(i); f.Kind() == reflect.String {
			f.SetString("other")
		} else {
			o.Paths = []string{"other"}
		}
		if w.equal(o) {
			t.Errorf("a different %s goes unnoticed", reflect.TypeFor[Waiver]().Field(i).Name)
		}
	}
}

func TestCloneCopiesWaiverPaths(t *testing.T) {
	p := &Policy{Waivers: []Waiver{{Paths: []string{"a"}}}}
	clone(p).Waivers[0].Paths[0] = "mutated"
	if p.Waivers[0].Paths[0] != "a" {
		t.Error("a clone shares its waivers' paths")
	}
}
