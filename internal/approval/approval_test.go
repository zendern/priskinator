package approval

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/codeowners"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

// people maps each account that can write to the teams it is in. Looking up
// "lost" or a team called "hidden" fails.
type people map[string][]string

func (p people) CanWrite(login string) (bool, error) {
	if login == "lost" {
		return true, errors.New("no answer for lost")
	}
	_, ok := p[login]
	return ok, nil
}

func (p people) InTeam(org, team, login string) (bool, error) {
	if team == "hidden" {
		return true, errors.New("can't read hidden")
	}
	return slices.Contains(p[login], org+"/"+team), nil
}

const head = "head"

func by(login, state string) Review { return Review{Login: login, State: state, HeadSHA: head} }

func approvals(logins ...string) []Review {
	var out []Review
	for _, l := range logins {
		out = append(out, by(l, Approved))
	}
	return out
}

var staff = people{"ana": {"o/core", "o/security"}, "bo": {"o/platform"}, "cy": nil, "author": nil, "ci": nil}

// What each verdict needs, by ADR 0004 option A and ADR 0044.
func TestRequirements(t *testing.T) {
	core := codeowners.Owned{Owners: []string{"dev@example.com", "@o/core", "@Bo"}, Paths: []string{"a.go"}}
	docs := codeowners.Owned{Owners: []string{"@cy"}, Paths: []string{"b.md"}}
	mail := codeowners.Owned{Owners: []string{"ana"}, Paths: []string{"c"}}
	for name, tc := range map[string]struct {
		risk   policy.Risk
		owned  []codeowners.Owned
		teams  []string
		by     []string
		total  int
		wanted []Need
	}{
		"low, nobody":                       {risk: policy.RiskLow, total: 1, wanted: []Need{{More: 1}}},
		"low, one":                          {risk: policy.RiskLow, by: []string{"cy"}, total: 1},
		"low asks for no code owner":        {risk: policy.RiskLow, owned: []codeowners.Owned{core}, by: []string{"cy"}, total: 1},
		"medium without owners":             {risk: policy.RiskMedium, by: []string{"cy"}, total: 1},
		"medium, not an owner":              {risk: policy.RiskMedium, owned: []codeowners.Owned{core}, by: []string{"cy"}, total: 1, wanted: []Need{{Owned: core}}},
		"medium, an owning team":            {risk: policy.RiskMedium, owned: []codeowners.Owned{core}, by: []string{"ana"}, total: 1},
		"medium, an owning person":          {risk: policy.RiskMedium, owned: []codeowners.Owned{core}, by: []string{"bo"}, total: 1},
		"every owned file counts":           {risk: policy.RiskMedium, owned: []codeowners.Owned{core, docs}, by: []string{"ana"}, total: 1, wanted: []Need{{Owned: docs}}},
		"an owner without @ is not a login": {risk: policy.RiskMedium, owned: []codeowners.Owned{mail}, by: []string{"ana"}, total: 1, wanted: []Need{{Owned: mail}}},
		"high, nobody":                      {risk: policy.RiskHigh, owned: []codeowners.Owned{core}, total: 2, wanted: []Need{{More: 2}, {Owned: core}}},
		"high, one":                         {risk: policy.RiskHigh, owned: []codeowners.Owned{core}, by: []string{"ana"}, total: 2, wanted: []Need{{More: 1}}},
		"high, two, one an owner":           {risk: policy.RiskHigh, owned: []codeowners.Owned{core}, by: []string{"cy", "ana"}, total: 2},
		"high, two, no owner":               {risk: policy.RiskHigh, owned: []codeowners.Owned{core}, by: []string{"cy", "author2"}, total: 2, wanted: []Need{{More: 1}, {Owned: core}}},
		"unknown risk is high":              {risk: "odd", by: []string{"cy"}, total: 2, wanted: []Need{{More: 1}}},
		"a team is asked for at any risk":   {risk: policy.RiskLow, teams: []string{"platform"}, by: []string{"ana"}, total: 1, wanted: []Need{{Team: "platform"}}},
		"one approval meets several":        {risk: policy.RiskMedium, owned: []codeowners.Owned{core}, teams: []string{"o/security"}, by: []string{"ana"}, total: 1},
		"another organization's team":       {risk: policy.RiskLow, teams: []string{"other/platform"}, by: []string{"bo"}, total: 1, wanted: []Need{{Team: "other/platform"}}},
	} {
		t.Run(name, func(t *testing.T) {
			v := verdict.Verdict{Risk: tc.risk, CodeOwners: tc.owned, RequiredReviewers: tc.teams}
			got := Count(v, Pull{Org: "o", Author: "author", HeadSHA: head, Reviews: approvals(tc.by...)}, staff)
			if got.Total != tc.total || !reflect.DeepEqual(got.Missing, tc.wanted) || got.Met != (len(tc.wanted) == 0) || got.Problems != nil {
				t.Errorf("Count = %+v, want %d in total and %+v missing", got, tc.total, tc.wanted)
			}
		})
	}
	if (Result{}).Met {
		t.Error("nothing counted passes")
	}
}

func TestWhichApprovalsCount(t *testing.T) {
	stale, bot := by("ana", Approved), by("ci", Approved)
	stale.HeadSHA, bot.Bot = "older", true
	for name, tc := range map[string]struct {
		reviews []Review
		want    []string
	}{
		"current":                      {approvals("ana"), []string{"ana"}},
		"stale":                        {[]Review{stale}, nil},
		"stale, then approved again":   {[]Review{stale, by("ana", Approved)}, []string{"ana"}},
		"bot":                          {[]Review{bot}, nil},
		"author":                       {approvals("Author"), nil},
		"deleted account":              {approvals(""), nil},
		"no write access":              {approvals("visitor"), nil},
		"twice by one person":          {approvals("ana", "Ana"), nil}, // only "ana" can write here
		"same person again":            {approvals("ana", "ana"), []string{"ana"}},
		"changes requested after":      {[]Review{by("ana", Approved), by("ana", "CHANGES_REQUESTED")}, nil},
		"changes requested before":     {[]Review{by("ana", "CHANGES_REQUESTED"), by("ana", Approved)}, []string{"ana"}},
		"dismissed":                    {[]Review{by("ana", "DISMISSED")}, nil},
		"commented after":              {[]Review{by("ana", Approved), by("ana", Commented)}, []string{"ana"}},
		"commented before":             {[]Review{by("ana", Commented), by("ana", Approved)}, []string{"ana"}},
		"someone else asks for change": {[]Review{by("ana", Approved), by("bo", "CHANGES_REQUESTED")}, []string{"ana"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := Count(verdict.Verdict{Risk: policy.RiskLow}, Pull{Org: "o", Author: "author", HeadSHA: head, Reviews: tc.reviews}, staff)
			var logins []string
			for _, a := range got.Approvers {
				logins = append(logins, a.Login)
			}
			if !slices.Equal(logins, tc.want) || got.Met != (len(tc.want) > 0) {
				t.Errorf("approvers %q, met %v, want %q", logins, got.Met, tc.want)
			}
		})
	}
}

func TestCountNamesTheApproversTeams(t *testing.T) {
	r := by("ana", Approved)
	r.At = time.Unix(5, 0)
	v := verdict.Verdict{Risk: policy.RiskLow, RequiredReviewers: []string{"core", "platform", "security"}}
	got := Count(v, Pull{Org: "o", HeadSHA: head, Reviews: []Review{r, by("bo", Approved)}}, staff)
	want := []Approver{{Login: "ana", At: r.At, Teams: []string{"core", "security"}}, {Login: "bo", Teams: []string{"platform"}}}
	if !got.Met || !reflect.DeepEqual(got.Approvers, want) {
		t.Errorf("Count = %+v, want approvers %+v", got, want)
	}
}

// A lookup that fails never counts, whatever it returned.
func TestCountKeepsWaitingWhenALookupFails(t *testing.T) {
	v := verdict.Verdict{Risk: policy.RiskLow, RequiredReviewers: []string{"hidden"}}
	got := Count(v, Pull{Org: "o", HeadSHA: head, Reviews: approvals("lost", "ana", "bo")}, staff)
	if got.Met || len(got.Approvers) != 2 || !reflect.DeepEqual(got.Missing, []Need{{Team: "hidden"}}) ||
		fmt.Sprint(got.Problems) != "[no answer for lost can't read hidden]" {
		t.Errorf("Count = %+v, want the team missing and each problem once", got)
	}
}
