package github

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/go-github/v94/github"
)

// Account is a GitHub user or app.
type Account struct {
	// Login is empty when the account has been deleted.
	Login string
	// Bot is true for GitHub Apps, such as renovate[bot]. A person's account
	// that a script uses is not marked.
	Bot bool
}

// PullRequest is a pull request's metadata.
type PullRequest struct {
	Number int
	Title  string
	Body   string
	Author Account
	Draft  bool
	Labels []string
	// ChangedFiles is the number of files the pull request changes. Only Pull
	// sets it: GitHub leaves it out of lists.
	ChangedFiles int

	// BaseRef is the branch the pull request itself is opened against. In a
	// stack that is the branch of the pull request below it.
	BaseRef string
	// Target is the branch the change is meant to land on: the base of the
	// stack for a stacked pull request, and BaseRef for any other.
	Target string
	// Stack is the number of the stack the pull request is in, or 0 for none,
	// and Position its place there, where 1 is the bottom.
	Stack, Position int
	// Parent is the head of the open pull request below it in its stack, or
	// empty for none. Only OpenPulls sets it.
	Parent string
	// BaseSHA is the base branch commit GitHub recorded for the pull request.
	// It can be newer or older than the commit the branch started from.
	BaseSHA  string
	BaseRepo string
	HeadRef  string
	HeadSHA  string
	// HeadRepo is owner/name, or empty when the fork has been deleted.
	HeadRepo string

	CreatedAt time.Time
	// MergedAt is zero when the pull request has not been merged.
	MergedAt time.Time
	// MergeCommitSHA is the commit that put a merged pull request on the base
	// branch: the merge commit, the squashed commit, or the last rebased one.
	// Before the merge it is GitHub's test merge, so check MergedAt first.
	MergeCommitSHA string
}

// FromFork reports whether the head branch is in another repository, or in
// one that no longer exists.
func (p PullRequest) FromFork() bool { return p.HeadRepo != p.BaseRepo }

// Pull returns one pull request.
func (c *Client) Pull(ctx context.Context, repo Repo, number int) (PullRequest, error) {
	var pull *github.PullRequest
	err := c.retry(ctx, func() error {
		var err error
		pull, _, err = c.api.PullRequests.Get(ctx, repo.Owner, repo.Name, number)
		return err
	})
	if err != nil {
		return PullRequest{}, fmt.Errorf("pull request %s#%d: %w", repo, number, err)
	}
	return pullRequest(pull), nil
}

// MergedBetween returns the pull requests merged at or after from and before
// to, oldest merge first.
//
// GitHub can't list by merge time, so this reads closed pull requests from
// the most recently updated back to from. A merge is an update, so nothing
// merged in the range can sort later than that. If a pull request is updated
// or reopened while the list is being read, the pages shift and one can be
// missed; on a busy repository, choose a range that has already ended and
// expect that small error.
func (c *Client) MergedBetween(ctx context.Context, repo Repo, from, to time.Time) ([]PullRequest, error) {
	if !from.Before(to) {
		return nil, fmt.Errorf("merged pull requests in %s: the start %s is not before the end %s",
			repo, from.Format(time.RFC3339), to.Format(time.RFC3339))
	}
	// Keyed by number, because a page shift can also repeat a pull request.
	found := map[int]PullRequest{}
	err := c.everyPage(ctx, func(page github.ListOptions) (*github.Response, bool, error) {
		pulls, resp, err := c.api.PullRequests.List(ctx, repo.Owner, repo.Name, &github.PullRequestListOptions{
			State: "closed", Sort: "updated", Direction: "desc", ListOptions: page,
		})
		for _, p := range pulls {
			if p.GetUpdatedAt().Before(from) {
				return resp, false, err
			}
			pull := pullRequest(p)
			if !pull.MergedAt.Before(from) && pull.MergedAt.Before(to) {
				found[pull.Number] = pull
			}
		}
		return resp, true, err
	})
	if err != nil {
		return nil, fmt.Errorf("merged pull requests in %s: %w", repo, err)
	}
	merged := make([]PullRequest, 0, len(found))
	for _, p := range found {
		merged = append(merged, p)
	}
	slices.SortFunc(merged, func(a, b PullRequest) int {
		return cmp.Or(a.MergedAt.Compare(b.MergedAt), cmp.Compare(a.Number, b.Number))
	})
	return merged, nil
}

// maxPullCommits is the most commits GitHub lists for a pull request.
const maxPullCommits = 250

// Commit is one of a pull request's own commits.
type Commit struct {
	Authored time.Time
	// Message is untrusted text.
	Message string
}

// PullCommits returns a pull request's own commits, oldest first. GitHub lists
// at most maxPullCommits, so it returns none for one that has that many.
func (c *Client) PullCommits(ctx context.Context, repo Repo, number int) ([]Commit, error) {
	var out []Commit
	err := c.everyPage(ctx, func(page github.ListOptions) (*github.Response, bool, error) {
		commits, resp, err := c.api.PullRequests.ListCommits(ctx, repo.Owner, repo.Name, number, &page)
		for _, rc := range commits {
			out = append(out, Commit{Authored: rc.GetCommit().GetAuthor().GetDate().Time, Message: rc.GetCommit().GetMessage()})
		}
		return resp, true, err
	})
	if err != nil {
		return nil, fmt.Errorf("commits of pull request %s#%d: %w", repo, number, err)
	}
	if len(out) >= maxPullCommits {
		return nil, nil
	}
	return out, nil
}

func pullRequest(p *github.PullRequest) PullRequest {
	target := p.GetBase().GetRef()
	if p.Stack != nil && p.Stack.Base != nil && p.Stack.Base.Ref != "" {
		target = p.Stack.Base.Ref
	}
	labels := make([]string, 0, len(p.Labels))
	for _, l := range p.Labels {
		labels = append(labels, l.GetName())
	}
	return PullRequest{
		Number:         p.GetNumber(),
		Title:          p.GetTitle(),
		Body:           p.GetBody(),
		Author:         account(p.GetUser()),
		Draft:          p.GetDraft(),
		Labels:         labels,
		ChangedFiles:   p.GetChangedFiles(),
		BaseRef:        p.GetBase().GetRef(),
		Target:         target,
		Stack:          p.GetStack().GetNumber(),
		Position:       p.GetStack().GetPosition(),
		BaseSHA:        p.GetBase().GetSHA(),
		BaseRepo:       p.GetBase().GetRepo().GetFullName(),
		HeadRef:        p.GetHead().GetRef(),
		HeadSHA:        p.GetHead().GetSHA(),
		HeadRepo:       p.GetHead().GetRepo().GetFullName(),
		CreatedAt:      p.GetCreatedAt().Time,
		MergedAt:       p.GetMergedAt().Time,
		MergeCommitSHA: p.GetMergeCommitSHA(),
	}
}

func account(u *github.User) Account {
	return Account{Login: u.GetLogin(), Bot: u.GetType() == "Bot"}
}
