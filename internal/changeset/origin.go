package changeset

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Origin says where the repository at dir was cloned from: the address of its
// origin remote.
func Origin(ctx context.Context, dir string, opts Options) (string, error) {
	g, err := newGit(ctx, dir, opts)
	if err != nil {
		return "", err
	}
	out, err := g.run(ctx, nil, "config", "--get", "remote.origin.url")
	if err != nil {
		return "", fmt.Errorf("find the origin remote: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// DefaultBranch returns the full name of the origin remote's default branch in
// the repository at dir, such as refs/remotes/origin/main. git records it when
// it clones. When it isn't recorded this is an error rather than a guess,
// because a wrong branch would give a verdict for another change.
func DefaultBranch(ctx context.Context, dir string, opts Options) (string, error) {
	g, err := newGit(ctx, dir, opts)
	if err != nil {
		return "", err
	}
	out, err := g.run(ctx, nil, "symbolic-ref", "refs/remotes/origin/HEAD")
	if err != nil {
		return "", fmt.Errorf("find the remote's default branch: %w", err)
	}
	ref := strings.TrimSpace(string(out))
	if !strings.HasPrefix(ref, "refs/remotes/origin/") {
		return "", errors.New("find the remote's default branch: refs/remotes/origin/HEAD points to " + ref)
	}
	return ref, nil
}
