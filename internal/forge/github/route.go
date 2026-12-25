package github

import (
	"context"
	"fmt"

	"github.com/google/go-github/v94/github"
)

// AddLabel puts a label on a pull request. GitHub creates the label when the
// repository doesn't have it.
func (c *Client) AddLabel(ctx context.Context, repo Repo, number int, label string) error {
	err := c.retry(ctx, func() error {
		_, _, err := c.api.Issues.AddLabelsToIssue(ctx, repo.Owner, repo.Name, number, []string{label})
		return err
	})
	if err != nil {
		return fmt.Errorf("add label %s to %s#%d: %w", label, repo, number, err)
	}
	return nil
}

// RemoveLabel takes a label off a pull request.
func (c *Client) RemoveLabel(ctx context.Context, repo Repo, number int, label string) error {
	err := c.retry(ctx, func() error {
		_, err := c.api.Issues.RemoveLabelForIssue(ctx, repo.Owner, repo.Name, number, label)
		return err
	})
	if err != nil {
		return fmt.Errorf("remove label %s from %s#%d: %w", label, repo, number, err)
	}
	return nil
}

// RequestTeam asks a team, by its slug, to review a pull request. The team has
// to have access to the repository.
func (c *Client) RequestTeam(ctx context.Context, repo Repo, number int, team string) error {
	err := c.retry(ctx, func() error {
		_, _, err := c.api.PullRequests.RequestReviewers(ctx, repo.Owner, repo.Name, number, github.ReviewersRequest{TeamReviewers: []string{team}})
		return err
	})
	if err != nil {
		return fmt.Errorf("request a review from team %s on %s#%d: %w", team, repo, number, err)
	}
	return nil
}
