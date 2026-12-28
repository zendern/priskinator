package gate

import (
	"context"

	"github.com/zendern/priskinator/internal/approval"
	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/verdict"
)

// approvals counts each pull request's approvals against v, by its number
// (ADR 0044). There is nothing to count when no approval could change the check.
func approvals(ctx context.Context, read, post *github.Client, repo github.Repo, pulls []github.PullRequest, v verdict.Verdict) map[int]approval.Result {
	if v.EvaluationFailed() || v.HumanReview == verdict.HumanReviewOptional {
		return nil
	}
	dir := &directory{ctx: ctx, read: read, post: post, repo: repo, seen: map[string]lookup{}}
	out := map[int]approval.Result{}
	for _, p := range pulls {
		reviews, err := read.Reviews(ctx, repo, p.Number)
		pull := approval.Pull{Org: repo.Owner, Author: p.Author.Login, HeadSHA: p.HeadSHA}
		for _, r := range reviews {
			pull.Reviews = append(pull.Reviews, approval.Review{
				Login: r.Author.Login, Bot: r.Author.Bot, State: r.State, HeadSHA: r.CommitSHA, At: r.SubmittedAt,
			})
		}
		res := approval.Count(v, pull, dir)
		if err != nil {
			// No reviews were read, so nothing is met.
			res.Problems = append(res.Problems, err.Error())
		}
		out[p.Number] = res
	}
	return out
}

// waiting returns the result of the first of pulls whose approvals aren't met,
// or else of the first one. They share one check, so it has to wait for them
// all. ok is false when nothing was counted.
func waiting(pulls []github.PullRequest, counted map[int]approval.Result) (res approval.Result, ok bool) {
	if len(counted) == 0 {
		return approval.Result{}, false
	}
	for _, p := range pulls {
		if !counted[p.Number].Met {
			return counted[p.Number], true
		}
	}
	return counted[pulls[0].Number], true
}

// directory looks accounts up on GitHub, each question once. The job's own
// token can't read an organization's teams, so those are read with the broker's.
type directory struct {
	ctx        context.Context //nolint:containedctx // it lives for one count
	read, post *github.Client
	repo       github.Repo
	seen       map[string]lookup
}

type lookup struct {
	yes bool
	err error
}

func (d *directory) CanWrite(login string) (bool, error) {
	return d.once(login, func() (bool, error) { return d.read.CanWrite(d.ctx, d.repo, login) })
}

func (d *directory) InTeam(org, team, login string) (bool, error) {
	return d.once(org+"/"+team+" "+login, func() (bool, error) { return d.post.InTeam(d.ctx, org, team, login) })
}

func (d *directory) once(question string, ask func() (bool, error)) (bool, error) {
	a, ok := d.seen[question]
	if !ok {
		a.yes, a.err = ask()
		d.seen[question] = a
	}
	return a.yes, a.err
}
