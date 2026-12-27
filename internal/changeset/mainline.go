package changeset

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"
)

// MainlineCommit is one commit on a branch's first-parent history: a direct
// push, a squashed pull request, or a merge commit.
type MainlineCommit struct {
	SHA string
	// Parent is the first parent, the branch as it was before this commit. It
	// is empty for a root commit, and for the oldest commit of a shallow clone.
	Parent string
	// Merge is true when the commit has more than one parent.
	Merge bool
	// Committed is when the commit was made, which for a pull request merged
	// on GitHub is when it was merged.
	Committed time.Time
	// Subject is the first line of the message. Its author wrote it, so it is
	// untrusted text.
	Subject string
}

// mainlineFormat separates the fields with NUL, which no field can contain.
const mainlineFormat = "%H%x00%P%x00%cI%x00%s"

// Mainline returns the first-parent history of head, newest first. head must
// be a full commit ID.
func Mainline(ctx context.Context, dir, head string, opts Options) ([]MainlineCommit, error) {
	g, err := newGit(ctx, dir, opts)
	if err != nil {
		return nil, err
	}
	if err := g.verifyCommit(ctx, head); err != nil {
		return nil, err
	}
	out, err := g.run(ctx, nil, "rev-list", "--first-parent", "--format="+mainlineFormat, head)
	if err != nil {
		return nil, fmt.Errorf("list history: %w", err)
	}
	return parseMainline(out)
}

// parseMainline reads rev-list output: a "commit <id>" line, then a line in
// mainlineFormat, for each commit.
func parseMainline(out []byte) ([]MainlineCommit, error) {
	var commits []MainlineCommit
	for line := range bytes.Lines(out) {
		text := strings.TrimSuffix(string(line), "\n")
		fields := strings.SplitN(text, "\x00", 4)
		if len(fields) == 1 && strings.HasPrefix(text, "commit ") {
			continue
		}
		if len(fields) != 4 {
			return nil, fmt.Errorf("unexpected history line %q", text)
		}
		committed, err := time.Parse(time.RFC3339, fields[2])
		if err != nil {
			return nil, fmt.Errorf("commit %s: %w", fields[0], err)
		}
		parent, others, _ := strings.Cut(fields[1], " ")
		commits = append(commits, MainlineCommit{
			SHA: fields[0], Parent: parent, Merge: others != "", Committed: committed, Subject: fields[3],
		})
	}
	return commits, nil
}
