package changeset

import (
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
	// Authored is when the change was first committed. A rebase keeps it.
	Authored time.Time
	// Subject is the first line of the message. Its author wrote it, so it is
	// untrusted text.
	Subject string
	// Body is the rest of the message, also untrusted.
	Body string
}

// mainlineFormat ends each field with NUL, which no field can contain.
const (
	mainlineFormat = "%H%x00%P%x00%cI%x00%aI%x00%s%x00%b%x00"
	mainlineFields = 6
)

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

// parseMainline reads rev-list output: for each commit a "commit <id>" line,
// the fields of mainlineFormat, and a newline.
func parseMainline(out []byte) ([]MainlineCommit, error) {
	var commits []MainlineCommit
	fields := strings.Split(string(out), "\x00")
	for ; len(fields) > mainlineFields; fields = fields[mainlineFields:] {
		sha := fields[0][strings.LastIndexByte(fields[0], '\n')+1:]
		committed, err := time.Parse(time.RFC3339, fields[2])
		if err != nil {
			return nil, fmt.Errorf("commit %s: %w", sha, err)
		}
		authored, err := time.Parse(time.RFC3339, fields[3])
		if err != nil {
			return nil, fmt.Errorf("commit %s: %w", sha, err)
		}
		parent, others, _ := strings.Cut(fields[1], " ")
		commits = append(commits, MainlineCommit{
			SHA: sha, Parent: parent, Merge: others != "", Committed: committed, Authored: authored, Subject: fields[4], Body: fields[5],
		})
	}
	if rest := strings.Join(fields, " "); rest != "\n" {
		return nil, fmt.Errorf("unexpected history output %q", rest)
	}
	return commits, nil
}
