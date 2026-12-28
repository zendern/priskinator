// Package approval counts a pull request's approvals against what its verdict needs (ADR 0004, ADR 0044).
package approval

import (
	"slices"
	"strings"
	"time"

	"github.com/zendern/priskinator/internal/codeowners"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

// Review states that matter here, in GitHub's words. Any other state than a
// comment cancels the reviewer's earlier approval.
const (
	Approved  = "APPROVED"
	Commented = "COMMENTED"
)

// Review is one submitted review.
type Review struct {
	// Login is empty for a deleted account.
	Login string
	Bot   bool
	State string
	// HeadSHA is the head commit that was reviewed.
	HeadSHA string
	At      time.Time
}

// Pull is the pull request whose approvals are counted.
type Pull struct {
	// Org owns the repository. A team named without an organization is its.
	Org     string
	Author  string
	HeadSHA string
	// Reviews are oldest first.
	Reviews []Review
}

// Directory answers questions about accounts. An error leaves the requirement
// open.
type Directory interface {
	CanWrite(login string) (bool, error)
	InTeam(org, team, login string) (bool, error)
}

// Approver is someone whose approval counted.
type Approver struct {
	Login string
	At    time.Time
	// Teams are the teams the verdict names that the approver is in.
	Teams []string
}

// Need is one thing still missing. Only one of its kinds is set.
type Need struct {
	// More is how many approvals are missing from the total.
	More int
	// Owned are files without an approval from one of their owners.
	Owned codeowners.Owned
	// Team is a team the verdict names, as the policy writes it.
	Team string
}

// Result is the outcome of counting. The zero value is not met.
type Result struct {
	Met       bool
	Total     int // approvals needed in all
	Approvers []Approver
	Missing   []Need
	// Problems are the lookups that failed, each once.
	Problems []string
}

// total is how many approvals risk needs. An unknown risk counts as high.
func total(risk policy.Risk) int {
	if risk.Rank() >= policy.RiskHigh.Rank() {
		return 2
	}
	return 1
}

// Count checks p's approvals against v. One approval can meet several
// requirements.
func Count(v verdict.Verdict, p Pull, dir Directory) Result {
	c := counter{pull: p, dir: dir, out: Result{Total: total(v.Risk)}}
	for _, r := range latest(p.Reviews) {
		if c.counts(r) {
			c.out.Approvers = append(c.out.Approvers, Approver{Login: r.Login, At: r.At})
		}
	}
	if more := c.out.Total - len(c.out.Approvers); more > 0 {
		c.out.Missing = append(c.out.Missing, Need{More: more})
	}
	if v.Risk.Rank() >= policy.RiskMedium.Rank() {
		for _, o := range v.CodeOwners {
			if !slices.ContainsFunc(c.out.Approvers, func(a Approver) bool { return c.owns(a.Login, o.Owners) }) {
				c.out.Missing = append(c.out.Missing, Need{Owned: o})
			}
		}
	}
	for _, team := range v.RequiredReviewers {
		found := false
		for i := range c.out.Approvers {
			if a := &c.out.Approvers[i]; c.inTeam(team, a.Login) {
				a.Teams = append(a.Teams, team)
				found = true
			}
		}
		if !found {
			c.out.Missing = append(c.out.Missing, Need{Team: team})
		}
	}
	c.out.Met = len(c.out.Missing) == 0
	return c.out
}

// latest returns each reviewer's last decision, in the order they were made.
func latest(reviews []Review) []Review {
	var out []Review
	for _, r := range reviews {
		if r.State == Commented {
			continue
		}
		out = slices.DeleteFunc(out, func(o Review) bool { return strings.EqualFold(o.Login, r.Login) })
		out = append(out, r)
	}
	return out
}

type counter struct {
	pull Pull
	dir  Directory
	out  Result
}

// counts reports whether r is an approval that counts (ADR 0009).
func (c *counter) counts(r Review) bool {
	if r.State != Approved || r.HeadSHA != c.pull.HeadSHA || r.Bot || r.Login == "" || strings.EqualFold(r.Login, c.pull.Author) {
		return false
	}
	return c.known(c.dir.CanWrite(r.Login))
}

// owns reports whether login is one of owners, as CODEOWNERS names them. An
// email address can't be matched to an account.
func (c *counter) owns(login string, owners []string) bool {
	return slices.ContainsFunc(owners, func(o string) bool {
		name, ok := strings.CutPrefix(o, "@")
		if ok && strings.Contains(name, "/") {
			return c.inTeam(name, login)
		}
		return ok && strings.EqualFold(name, login)
	})
}

// inTeam reports whether login is in team, written as a slug or org/slug.
func (c *counter) inTeam(team, login string) bool {
	org, slug, ok := strings.Cut(team, "/")
	if !ok {
		org, slug = c.pull.Org, team
	}
	return c.known(c.dir.InTeam(org, slug, login))
}

// known is a lookup's answer, or false when it failed.
func (c *counter) known(yes bool, err error) bool {
	if err != nil {
		if msg := err.Error(); !slices.Contains(c.out.Problems, msg) {
			c.out.Problems = append(c.out.Problems, msg)
		}
		return false
	}
	return yes
}
