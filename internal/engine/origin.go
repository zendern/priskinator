package engine

import (
	"context"

	"github.com/zendern/priskinator/internal/changeset"
)

// Origin returns the address the repository at repo was cloned from.
func Origin(ctx context.Context, repo string) (string, error) {
	return changeset.Origin(ctx, repo, changeset.Options{})
}

// DefaultBranch returns the full name of the remote's default branch, as the
// clone at repo knows it, for a Request with FromMergeBase.
func DefaultBranch(ctx context.Context, repo string) (string, error) {
	return changeset.DefaultBranch(ctx, repo, changeset.Options{})
}
