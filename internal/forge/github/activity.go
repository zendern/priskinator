package github

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/go-github/v94/github"
)

// maxFiles is the most files GitHub lists for one pull request. It cuts the
// rest off without saying so.
const maxFiles = 3000

// ErrTooManyFiles means GitHub's file list may be cut short.
var ErrTooManyFiles = errors.New("GitHub lists at most 3000 files for a pull request")

// File is one file a pull request changes, as GitHub lists it. It has no
// patch: GitHub leaves patches out for large and binary files, so diffs are
// read with git (internal/changeset).
type File struct {
	Path string
	// PreviousPath is set for renamed and copied files.
	PreviousPath string
	// Status is GitHub's word for the change: added, removed, modified,
	// renamed, copied, changed or unchanged.
	Status    string
	Additions int
	Deletions int
}

// Files returns the files a pull request changes. It fails with
// ErrTooManyFiles rather than return a list that may be incomplete.
func (c *Client) Files(ctx context.Context, repo Repo, number int) ([]File, error) {
	var files []File
	err := c.everyPage(ctx, func(page github.ListOptions) (*github.Response, bool, error) {
		found, resp, err := c.api.PullRequests.ListFiles(ctx, repo.Owner, repo.Name, number, &page)
		for _, f := range found {
			files = append(files, File{
				Path:         f.GetFilename(),
				PreviousPath: f.GetPreviousFilename(),
				Status:       f.GetStatus(),
				Additions:    f.GetAdditions(),
				Deletions:    f.GetDeletions(),
			})
		}
		return resp, true, err
	})
	if err == nil && len(files) >= maxFiles {
		err = ErrTooManyFiles
	}
	if err != nil {
		return nil, fmt.Errorf("files of %s#%d: %w", repo, number, err)
	}
	return files, nil
}

// Review is one submitted review.
type Review struct {
	ID     int64
	Author Account
	// State is APPROVED, CHANGES_REQUESTED, COMMENTED or DISMISSED.
	State string
	// CommitSHA is the head commit the review was made on. An approval of an
	// older commit doesn't cover what was pushed after it.
	CommitSHA   string
	SubmittedAt time.Time
}

// Reviews returns every review of a pull request, oldest first.
func (c *Client) Reviews(ctx context.Context, repo Repo, number int) ([]Review, error) {
	var reviews []Review
	err := c.everyPage(ctx, func(page github.ListOptions) (*github.Response, bool, error) {
		found, resp, err := c.api.PullRequests.ListReviews(ctx, repo.Owner, repo.Name, number, &page)
		for _, r := range found {
			reviews = append(reviews, Review{
				ID:          r.GetID(),
				Author:      account(r.GetUser()),
				State:       r.GetState(),
				CommitSHA:   r.GetCommitID(),
				SubmittedAt: r.GetSubmittedAt().Time,
			})
		}
		return resp, true, err
	})
	if err != nil {
		return nil, fmt.Errorf("reviews of %s#%d: %w", repo, number, err)
	}
	return reviews, nil
}

// Event is one entry in a pull request's timeline.
type Event struct {
	// Kind is GitHub's event name, such as labeled, assigned, committed,
	// reviewed or merged.
	Kind string
	// Actor is who did it. It is empty for committed events, whose author is
	// only what the commit claims.
	Actor Account
	// App is the slug of the GitHub App that acted, including one acting for
	// the person in Actor, so an event with an App may not be a person's own act.
	App string
	At  time.Time
	// Label is the label added or removed, for labeled and unlabeled.
	Label string
	// Assignee is the account assigned or unassigned.
	Assignee Account
	// Team is the slug of the team whose review was requested or whose request
	// was removed, for review_requested and review_request_removed.
	Team string
	// CommitSHA is the commit pushed, reviewed, merged or force-pushed, or the
	// one that mentions the pull request (referenced).
	CommitSHA string
}

// Timeline returns every event on a pull request, in the order GitHub shows
// them. That order is not strictly by time: commits carry the date they were
// made, not the date they were pushed.
func (c *Client) Timeline(ctx context.Context, repo Repo, number int) ([]Event, error) {
	var events []Event
	err := c.everyPage(ctx, func(page github.ListOptions) (*github.Response, bool, error) {
		found, resp, err := c.api.Issues.ListIssueTimeline(ctx, repo.Owner, repo.Name, number, &page)
		for _, e := range found {
			events = append(events, event(e))
		}
		return resp, true, err
	})
	if err != nil {
		return nil, fmt.Errorf("timeline of %s#%d: %w", repo, number, err)
	}
	return events, nil
}

// event reads the fields GitHub names differently by kind: a review has a
// user and a submission time, and a commit has only the committer's date.
func event(e *github.Timeline) Event {
	out := Event{
		Kind:      e.GetEvent(),
		Actor:     account(e.GetActor()),
		App:       e.GetPerformedViaGithubApp().GetSlug(),
		At:        e.GetCreatedAt().Time,
		Label:     e.GetLabel().GetName(),
		Assignee:  account(e.GetAssignee()),
		Team:      e.GetRequestedTeam().GetSlug(),
		CommitSHA: e.GetCommitID(),
	}
	if out.Kind == "reviewed" {
		out.Actor = account(e.GetUser())
		out.At = e.GetSubmittedAt().Time
	}
	if out.Kind == "committed" {
		out.CommitSHA = e.GetSHA()
		out.At = e.GetCommitter().GetDate().Time
	}
	return out
}
