package gate

import (
	"context"
	"time"

	"github.com/zendern/priskinator/internal/engine"
)

// listWait is how long a request for past pull requests may wait for a rate
// limit. GitHub resets the limit every hour, and nobody's merge waits for this.
const listWait = time.Hour

// MergedPulls lists the pull requests merged in req's repository at or after
// from and before to, for engine.Simulate. It uses only req's Repository,
// Getenv and Transport.
func MergedPulls(ctx context.Context, req Request, from, to time.Time) (*engine.MergedPulls, error) {
	repo, client, err := reader(req, listWait)
	if err != nil {
		return nil, err
	}
	pulls, err := client.MergedBetween(ctx, repo, from, to)
	if err != nil {
		return nil, err
	}
	list := make([]engine.MergedPull, 0, len(pulls))
	for _, p := range pulls {
		list = append(list, engine.MergedPull{Number: p.Number, Title: p.Title, Commit: p.MergeCommitSHA, MergedAt: p.MergedAt})
	}
	return &engine.MergedPulls{List: list, Commits: func(ctx context.Context, number int) ([]engine.PullCommit, error) {
		commits, err := client.PullCommits(ctx, repo, number)
		if err != nil {
			return nil, err
		}
		out := make([]engine.PullCommit, 0, len(commits))
		for _, c := range commits {
			out = append(out, engine.PullCommit(c))
		}
		return out, nil
	}}, nil
}
