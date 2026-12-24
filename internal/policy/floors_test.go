package policy

import (
	"strings"
	"testing"
)

const coreFloor = `{description: core, paths: ["internal/**"], risk: medium, skip_tests: true}`

func floorNamed(t *testing.T, p *Policy, desc string) Floor {
	t.Helper()
	for _, f := range p.Scoring.Floors {
		if f.Description == desc {
			return f
		}
	}
	t.Fatalf("no floor %q in %+v", desc, p.Scoring.Floors)
	return Floor{}
}

func TestRepoFloorsMaySkipTests(t *testing.T) {
	res, err := Resolve(nil, []byte("version: 1\nscoring:\n  floors:\n    - "+coreFloor+"\n    - {description: core, paths: [\"internal/**\"], risk: medium, skip_tests: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !floorNamed(t, res.Policy, "core").SkipTests || len(res.Triggers) != 0 {
		t.Fatalf("floor = %+v, triggers %v; want skip_tests applied", res.Policy.Scoring.Floors, res.Triggers)
	}
	want := Weakening{Path: "/scoring/floors", Message: `floor "core" skips test files`, Applied: true}
	if len(res.Weakenings) != 1 || res.Weakenings[0] != want {
		t.Fatalf("weakenings = %+v, want one %+v so the change shows as a loosening", res.Weakenings, want)
	}
}

func TestRepoMaySkipTestsInADefaultFloor(t *testing.T) {
	base := Defaults()
	base.Scoring.Floors = append(base.Scoring.Floors, Floor{Description: "default core", Paths: []string{"core/**"}, Risk: RiskHigh})
	got, ws := Merge(base, mustParse(t, "version: 1\nscoring:\n  floors:\n    - {description: mine, paths: [\"core/**\"], risk: high, skip_tests: true}\n"))
	if f := floorNamed(t, got, "default core"); !f.SkipTests || len(got.Scoring.Floors) != len(base.Scoring.Floors) {
		t.Fatalf("floors = %+v, want the default floor switched, not a second floor", got.Scoring.Floors)
	}
	if len(ws) != 1 || !ws[0].Applied || !strings.Contains(ws[0].Message, `"default core" skips test files`) {
		t.Fatalf("weakenings = %+v", ws)
	}
	if base.Scoring.Floors[len(base.Scoring.Floors)-1].SkipTests {
		t.Fatal("Merge changed its input")
	}
}

func TestOrgFloorsCannotSkipTests(t *testing.T) {
	org := "version: 1\nscoring:\n  floors:\n    - {description: org core, paths: [\"internal/**\"], risk: medium}\n"
	res, err := Resolve([]byte(org), []byte("version: 1\nscoring:\n  floors:\n    - "+coreFloor+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if floorNamed(t, res.Policy, "org core").SkipTests {
		t.Fatal("a repo made an org floor skip tests")
	}
	if len(res.Triggers) != 1 || res.Triggers[0] != TriggerPolicyWeakeningAttempt {
		t.Fatalf("triggers = %v, want policy-weakening-attempt", res.Triggers)
	}
	if w := res.Weakenings; len(w) != 1 || w[0].Applied || !strings.Contains(w[0].Message, `"org core" is the org baseline's`) {
		t.Fatalf("weakenings = %+v", w)
	}

	// The org itself may set it on its own floor.
	res, err = Resolve([]byte("version: 1\nscoring:\n  floors:\n    - "+coreFloor+"\n"), nil)
	if err != nil || !floorNamed(t, res.Policy, "core").SkipTests {
		t.Fatalf("org floor with skip_tests = %+v, %v", res.Policy.Scoring.Floors, err)
	}
	// An org floor that repeats a default floor makes it the org's.
	base := Defaults()
	base.Scoring.Floors = []Floor{{Description: "dup", Paths: []string{"x/**"}, Risk: RiskLow}}
	over := Overlay(base, mustParse(t, "version: 1\nscoring:\n  floors:\n    - {description: dup, paths: [\"x/**\"], risk: low}\n"))
	if len(over.Scoring.Floors) != 1 || !over.Scoring.Floors[0].org {
		t.Fatalf("floors = %+v, want one floor marked the org's", over.Scoring.Floors)
	}
}

func TestOrgCanForbidSkippingTests(t *testing.T) {
	res, err := Resolve([]byte("version: 1\nscoring: {repo_skip_tests: false}\n"), []byte("version: 1\nscoring:\n  floors:\n    - "+coreFloor+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if floorNamed(t, res.Policy, "core").SkipTests {
		t.Fatal("skip_tests applied though the org forbids it")
	}
	if w := res.Weakenings; len(w) != 1 || w[0].Applied || !strings.Contains(w[0].Message, "the org baseline forbids") {
		t.Fatalf("weakenings = %+v", w)
	}
	// Even with no org baseline, a repo that forbids it can't use it.
	res, err = Resolve(nil, []byte("version: 1\nscoring:\n  repo_skip_tests: false\n  floors:\n    - "+coreFloor+"\n"))
	if err != nil || floorNamed(t, res.Policy, "core").SkipTests {
		t.Fatalf("floors = %+v, %v", res.Policy.Scoring.Floors, err)
	}
}

func TestDeletingAPolicyThatSkipsTestsIsNoLoosening(t *testing.T) {
	from, err := Resolve(nil, []byte("version: 1\nscoring:\n  floors:\n    - "+coreFloor+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range Loosenings(from.Policy, Defaults()) {
		if strings.Contains(w.Message, "skips") {
			t.Fatalf("Loosenings reported %+v", w)
		}
	}
}

func TestOrgFloorMatchingTheFirstFloorMarksIt(t *testing.T) {
	base := Defaults()
	base.Scoring.Floors = []Floor{
		{Description: "first", Paths: []string{"a/**"}, Risk: RiskLow},
		{Description: "second", Paths: []string{"b/**"}, Risk: RiskLow},
	}
	over := Overlay(base, mustParse(t, "version: 1\nscoring:\n  floors:\n    - {description: first, paths: [\"a/**\"], risk: low, skip_tests: true}\n"))
	f := over.Scoring.Floors
	if len(f) != 2 || !f[0].org || !f[0].SkipTests || f[1].org || f[1].SkipTests {
		t.Fatalf("floors = %+v, want only the first marked the org's and skipping tests", f)
	}
}

func TestAppendFloorsSkipsAFloorAlreadyFirst(t *testing.T) {
	dst := []Floor{{Description: "a", Paths: []string{"a/**"}, Risk: RiskLow}, {Description: "b", Paths: []string{"b/**"}, Risk: RiskLow}}
	if got := appendFloors(dst, []Floor{{Description: "again", Paths: []string{"a/**"}, Risk: RiskLow}}); len(got) != 2 {
		t.Fatalf("appendFloors = %+v, want the repeat of the first floor left out", got)
	}
}

func TestRepoKeepingSkipTestsForbiddenIsNoWeakening(t *testing.T) {
	res, err := Resolve([]byte("version: 1\nscoring: {repo_skip_tests: false}\n"), []byte("version: 1\nscoring: {repo_skip_tests: false}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Weakenings) != 0 || res.Policy.Scoring.RepoSkipTests == nil || *res.Policy.Scoring.RepoSkipTests {
		t.Fatalf("weakenings = %+v, repo_skip_tests = %v; want it kept false with nothing reported", res.Weakenings, res.Policy.Scoring.RepoSkipTests)
	}
}

func TestEachRefusedFloorIsReported(t *testing.T) {
	two := "version: 1\nscoring:\n  floors:\n    - " + coreFloor + "\n    - {description: cli, paths: [\"cmd/**\"], risk: medium, skip_tests: true}\n"
	res, err := Resolve([]byte("version: 1\nscoring: {repo_skip_tests: false}\n"), []byte(two))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Weakenings) != 2 || floorNamed(t, res.Policy, "cli").SkipTests {
		t.Fatalf("weakenings = %+v, want both floors refused", res.Weakenings)
	}

	// A refused org floor doesn't stop the repo's own floor after it.
	org := "version: 1\nscoring:\n  floors:\n    - {description: org core, paths: [\"internal/**\"], risk: medium}\n"
	res, err = Resolve([]byte(org), []byte(two))
	if err != nil {
		t.Fatal(err)
	}
	if floorNamed(t, res.Policy, "org core").SkipTests || !floorNamed(t, res.Policy, "cli").SkipTests || len(res.Weakenings) != 2 {
		t.Fatalf("floors = %+v, weakenings = %+v; want the org floor refused and the repo floor applied", res.Policy.Scoring.Floors, res.Weakenings)
	}
}
