package changeset

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Blame returns the mainline commits that last changed the given lines of path
// as it was at commit, each once. It follows first parents only, so a merged
// branch counts as its merge commit. It looks no further back than since: a
// line older than that is blamed on since itself. commit and since must be
// full commit IDs, and lines 1-based.
func Blame(ctx context.Context, dir, commit, since, path string, lines []int, opts Options) ([]string, error) {
	g, err := newGit(ctx, dir, opts)
	if err != nil {
		return nil, err
	}
	for _, rev := range []string{commit, since} {
		if err := g.verifyCommit(ctx, rev); err != nil {
			return nil, err
		}
	}
	if len(lines) == 0 {
		return nil, nil
	}
	// The empty file name clears the repository's own blame.ignoreRevsFile,
	// which must not hide a commit.
	args := []string{"blame", "--ignore-revs-file=", "--first-parent", "--porcelain"}
	for _, r := range lineRanges(lines) {
		args = append(args, "-L"+r)
	}
	out, err := g.run(ctx, nil, append(args, since+".."+commit, "--", path)...)
	if err != nil {
		return nil, fmt.Errorf("blame %s: %w", path, err)
	}
	return parseBlame(string(out)), nil
}

// lineRanges turns line numbers into git's start,end ranges, joining
// neighbours.
func lineRanges(lines []int) []string {
	sorted := slices.Clone(lines)
	slices.Sort(sorted)
	var out []string
	for i := 0; i < len(sorted); {
		end := i
		for end+1 < len(sorted) && sorted[end+1] <= sorted[end]+1 {
			end++
		}
		out = append(out, strconv.Itoa(sorted[i])+","+strconv.Itoa(sorted[end]))
		i = end + 1
	}
	return out
}

// parseBlame returns the distinct commits in porcelain blame output, in order.
// A line's entry starts with its commit ID, and the line itself follows a tab.
func parseBlame(out string) []string {
	var commits []string
	for line := range strings.Lines(out) {
		id, _, _ := strings.Cut(line, " ")
		if objectID.MatchString(id) && !slices.Contains(commits, id) {
			commits = append(commits, id)
		}
	}
	return commits
}
