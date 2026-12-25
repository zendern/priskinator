package github

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/go-github/v94/github"
)

// maxRedirects lets a branch read follow a rename of the branch.
const maxRedirects = 1

// Branch is a branch and the commit at its tip.
type Branch struct {
	Name string
	SHA  string
}

// DefaultBranch returns the repository's default branch as it is now.
func (c *Client) DefaultBranch(ctx context.Context, repo Repo) (Branch, error) {
	var name string
	err := c.retry(ctx, func() error {
		r, _, err := c.api.Repositories.Get(ctx, repo.Owner, repo.Name)
		name = r.GetDefaultBranch()
		return err
	})
	if err == nil && name == "" {
		err = errors.New("GitHub named none")
	}
	if err != nil {
		return Branch{}, fmt.Errorf("default branch of %s: %w", repo, err)
	}
	var sha string
	err = c.retry(ctx, func() error {
		b, _, err := c.api.Repositories.GetBranch(ctx, repo.Owner, repo.Name, name, maxRedirects)
		sha = b.GetCommit().GetSHA()
		return err
	})
	if err == nil && sha == "" {
		err = errors.New("GitHub gave no commit")
	}
	if err != nil {
		return Branch{}, fmt.Errorf("branch %s of %s: %w", name, repo, err)
	}
	return Branch{Name: name, SHA: sha}, nil
}

// OpenPulls returns the open pull requests into the branch base whose head is
// the commit headSHA, oldest first. There can be several, since two branches
// can point at one commit.
//
// It reads the whole list because GitHub's direct ways to go from a commit to
// its pull requests leave out the ones from forks (ADR 0029). A pull request
// that closes while the list is being read shifts the pages and can hide
// another, which then gets no check until its next event.
func (c *Client) OpenPulls(ctx context.Context, repo Repo, base, headSHA string) ([]PullRequest, error) {
	var found []PullRequest
	seen := map[int]bool{}
	err := c.everyPage(ctx, func(page github.ListOptions) (*github.Response, bool, error) {
		pulls, resp, err := c.api.PullRequests.List(ctx, repo.Owner, repo.Name, &github.PullRequestListOptions{
			State: "open", Base: base, Sort: "created", Direction: "asc", ListOptions: page,
		})
		for _, p := range pulls {
			pull := pullRequest(p)
			if p.GetState() != "open" || pull.BaseRef != base || pull.HeadSHA != headSHA || seen[pull.Number] {
				continue
			}
			seen[pull.Number] = true
			found = append(found, pull)
		}
		return resp, true, err
	})
	if err != nil {
		return nil, fmt.Errorf("open pull requests in %s: %w", repo, err)
	}
	return found, nil
}
