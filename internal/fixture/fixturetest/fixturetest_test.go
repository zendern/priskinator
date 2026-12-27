package fixturetest

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/fixture"
)

func TestRunEvaluatesEveryFixture(t *testing.T) {
	var seen []string

	Run(t, "../testdata/valid", func(f fixture.Fixture) (fixture.Result, error) {
		seen = append(seen, f.Name)
		return fixture.Result{Risk: "high", HumanReview: "required", Triggers: []string{"G1.ci-workflows"}, Reviewers: []string{"platform"}}, nil
	})

	if !slices.Equal(seen, []string{"workflow change requires human review"}) {
		t.Fatalf("evaluated %q", seen)
	}
}

// recorder is a testing.TB that records failures. Fatalf stops the calling
// function the way testing.T does, through a panic that try recovers.
type recorder struct {
	testing.TB
	errors []string
	fatal  string
}

type stopped struct{}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.fatal = fmt.Sprintf(format, args...)
	panic(stopped{})
}

func (r *recorder) try(fn func()) {
	defer func() {
		if v := recover(); v != nil {
			if _, ok := v.(stopped); !ok {
				panic(v)
			}
		}
	}()
	fn()
}

func TestMustLoadFailsOnAMissingDir(t *testing.T) {
	r := &recorder{TB: t}
	r.try(func() { mustLoad(r, filepath.Join(t.TempDir(), "missing")) })
	if !strings.HasPrefix(r.fatal, "load fixtures: read fixture dir:") {
		t.Errorf("fatal = %q", r.fatal)
	}
}

func TestCheckReportsEvaluateErrors(t *testing.T) {
	r := &recorder{TB: t}
	f := fixture.Fixture{Path: "x.yaml", Expect: fixture.Expect{Risk: "low"}}
	r.try(func() {
		check(r, f, func(fixture.Fixture) (fixture.Result, error) { return fixture.Result{}, errors.New("boom") })
	})
	if r.fatal != "x.yaml: evaluate: boom" || len(r.errors) != 0 {
		t.Errorf("fatal = %q, errors = %q", r.fatal, r.errors)
	}
}

func TestCheckReportsEveryDifference(t *testing.T) {
	r := &recorder{TB: t}
	f := fixture.Fixture{Path: "x.yaml", Expect: fixture.Expect{Risk: "high", HumanReview: "required"}}
	r.try(func() {
		check(r, f, func(fixture.Fixture) (fixture.Result, error) {
			return fixture.Result{Risk: "low", HumanReview: "optional"}, nil
		})
	})
	want := []string{`x.yaml: risk: got "low", want "high"`, `x.yaml: human_review: got "optional", want "required"`}
	if r.fatal != "" || !slices.Equal(r.errors, want) {
		t.Errorf("fatal = %q, errors = %q, want %q", r.fatal, r.errors, want)
	}
}
