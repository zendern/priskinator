package github

import (
	"context"
	"errors"
	"fmt"
	"slices"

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

// OpenPulls returns the open pull requests that target the branch base and
// whose head is the commit headSHA, oldest first. There can be several, since
// two branches can point at one commit.
//
// Every pull request in a stack targets the stack's base. GitHub holds each of
// them to that branch's required checks, and can merge them all at once
// (ADR 0038).
//
// It reads the whole list because GitHub's direct ways to go from a commit to
// its pull requests leave out the ones from forks (ADR 0029). A pull request
// that closes while the list is being read shifts the pages and can hide
// another, which then gets no check until its next event.
func (c *Client) OpenPulls(ctx context.Context, repo Repo, base, headSHA string) ([]PullRequest, error) {
	all, err := c.openPulls(ctx, repo, base)
	if err != nil {
		return nil, err
	}
	var found []PullRequest
	for _, p := range all {
		if p.HeadSHA == headSHA {
			p.Parent = parent(p, all)
			found = append(found, p)
		}
	}
	return found, nil
}

// parent returns the head of the closest pull request under p in its stack, or
// empty when there is none.
func parent(p PullRequest, all []PullRequest) string {
	var under PullRequest
	for _, o := range all {
		if p.Stack != 0 && o.Stack == p.Stack && o.Position < p.Position && o.Position > under.Position {
			under = o
		}
	}
	return under.HeadSHA
}

// OpenHeads returns the head commits of every open pull request that
// targets the branch base, oldest pull request first, each commit once.
func (c *Client) OpenHeads(ctx context.Context, repo Repo, base string) ([]string, error) {
	pulls, err := c.openPulls(ctx, repo, base)
	if err != nil {
		return nil, err
	}
	var heads []string
	for _, p := range pulls {
		if !slices.Contains(heads, p.HeadSHA) {
			heads = append(heads, p.HeadSHA)
		}
	}
	return heads, nil
}

func (c *Client) openPulls(ctx context.Context, repo Repo, base string) ([]PullRequest, error) {
	var found []PullRequest
	seen := map[int]bool{}
	err := c.everyPage(ctx, func(page github.ListOptions) (*github.Response, bool, error) {
		pulls, resp, err := c.api.PullRequests.List(ctx, repo.Owner, repo.Name, &github.PullRequestListOptions{
			State: "open", Sort: "created", Direction: "asc", ListOptions: page,
		})
		// The list isn't filtered by base in the request, because GitHub would
		// then leave out stacked pull requests above the bottom one.
		for _, p := range pulls {
			pull := pullRequest(p)
			if p.GetState() != "open" || pull.Target != base || seen[pull.Number] {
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

// CanWrite reports whether the account has write access to the repository or
// more. GitHub answers "write" for the maintain role and "read" for triage.
func (c *Client) CanWrite(ctx context.Context, repo Repo, login string) (bool, error) {
	var level string
	err := c.retry(ctx, func() error {
		p, _, err := c.api.Repositories.GetPermissionLevel(ctx, repo.Owner, repo.Name, login)
		level = p.GetPermission()
		return err
	})
	if err != nil {
		return false, fmt.Errorf("access of %s to %s: %w", login, repo, err)
	}
	return level == "admin" || level == "write", nil
}
