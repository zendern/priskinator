package changeset

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ResolveCommit returns the full ID of the commit rev names, such as a branch,
// tag, or abbreviated ID, in the repository at dir. --end-of-options keeps a
// revision that starts with "-" from being read as an option.
func ResolveCommit(ctx context.Context, dir, rev string, opts Options) (string, error) {
	g, err := newGit(ctx, dir, opts)
	if err != nil {
		return "", err
	}
	out, err := g.run(ctx, nil, "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", rev, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// MergeBase returns the full ID of the commit where head's history left
// base's, so the diff from it to head is only what head changed. base and head
// are full commit IDs. When the history doesn't give exactly one such commit it
// returns an error, because measuring from the wrong one could hide part of the
// change. That covers a head that shares no history with base, one crafted to
// have several merge bases, and a shallow clone, which may lack the right one.
func MergeBase(ctx context.Context, dir, base, head string, opts Options) (string, error) {
	g, err := newGit(ctx, dir, opts)
	if err != nil {
		return "", err
	}
	for _, rev := range []string{base, head} {
		if err := g.verifyCommit(ctx, rev); err != nil {
			return "", err
		}
	}
	shallow, err := g.run(ctx, nil, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return "", fmt.Errorf("check for a shallow clone: %w", err)
	}
	if strings.TrimSpace(string(shallow)) != "false" {
		return "", errors.New("the repository is a shallow clone, so the merge base can't be trusted; fetch the full history")
	}
	// git exits 1 when there is no merge base, which run reports as an error.
	out, err := g.run(ctx, nil, "merge-base", "--all", base, head)
	if err != nil {
		return "", fmt.Errorf("merge base of %s and %s: %w", base, head, err)
	}
	found := strings.Fields(string(out))
	if len(found) != 1 {
		return "", fmt.Errorf("%s and %s have %d merge bases, want 1; rebase the change onto its base", base, head, len(found))
	}
	return found[0], nil
}

// ErrNotRegular is returned for a path that exists at a commit but is not a
// regular file, such as a symlink, a submodule, or a directory.
var ErrNotRegular = errors.New("not a regular file")

// ErrTooLarge is returned for a file larger than the limit it was read with.
var ErrTooLarge = errors.New("file too large")

// ReadFile returns the content of path at commit, read from git's objects, and
// false when the path does not exist there. A path that is not a regular file,
// or is larger than limit bytes, is an error rather than a miss, so a symlinked
// or oversized policy can't pass as no policy.
func ReadFile(ctx context.Context, dir, commit, path string, limit int64, opts Options) ([]byte, bool, error) {
	g, err := newGit(ctx, dir, opts)
	if err != nil {
		return nil, false, err
	}
	if err := g.verifyCommit(ctx, commit); err != nil {
		return nil, false, err
	}
	out, err := g.run(ctx, nil, "ls-tree", "-z", "--full-tree", commit, "--", path)
	if err != nil {
		return nil, false, fmt.Errorf("look up %s: %w", path, err)
	}
	entry, _, _ := bytes.Cut(out, []byte{0})
	meta, name, _ := strings.Cut(string(entry), "\t")
	if name != path {
		return nil, false, nil
	}
	fields := strings.Fields(meta)
	if len(fields) != 3 || (fields[0] != ModeRegular && fields[0] != ModeExecutable) {
		return nil, false, fmt.Errorf("%s at %s: %w (%s)", path, commit, ErrNotRegular, meta)
	}
	oid := fields[2]
	sizeOut, err := g.run(ctx, nil, "cat-file", "-s", oid)
	if err != nil {
		return nil, false, fmt.Errorf("size of %s: %w", path, err)
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(sizeOut)), 10, 64)
	if err != nil {
		return nil, false, fmt.Errorf("size of %s: %w", path, err)
	}
	if size > limit {
		return nil, false, fmt.Errorf("%w: %s at %s is %d bytes, over the %d-byte limit", ErrTooLarge, path, commit, size, limit)
	}
	data, err := g.run(ctx, nil, "cat-file", "blob", oid)
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	return data, true, nil
}

// ListFiles returns the paths of every file tracked at commit, in git's
// order. Submodules and symlinks are listed too; only trees are left out.
// The engine uses it to judge how much of a repository a scoring exclusion
// covers (ADR 0037).
func ListFiles(ctx context.Context, dir, commit string, opts Options) ([]string, error) {
	g, err := newGit(ctx, dir, opts)
	if err != nil {
		return nil, err
	}
	if err := g.verifyCommit(ctx, commit); err != nil {
		return nil, err
	}
	out, err := g.run(ctx, nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", commit)
	if err != nil {
		return nil, fmt.Errorf("list files at %s: %w", commit, err)
	}
	var files []string
	for _, name := range bytes.Split(out, []byte{0}) {
		if len(name) > 0 {
			files = append(files, string(name))
		}
	}
	return files, nil
}
