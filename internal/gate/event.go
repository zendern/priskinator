package gate

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/zendern/priskinator/internal/forge/github"
)

// Event is the GitHub Actions event that started the gate.
type Event struct {
	// Name is the event's name, as in GITHUB_EVENT_NAME.
	Name string
	// Payload is its JSON, as in the file GITHUB_EVENT_PATH names.
	Payload []byte
}

// commands are the comments that ask for another evaluation. Both do the same;
// ADR 0017 names both.
var commands = []string{"/priskinator rerun", "/priskinator evaluate"}

// payload is the part of the events the gate reads.
type payload struct {
	Action      string `json:"action"`
	Ref         string `json:"ref"`
	WorkflowRun struct {
		HeadSHA string `json:"head_sha"`
	} `json:"workflow_run"`
	Issue struct {
		Number      int             `json:"number"`
		PullRequest json.RawMessage `json:"pull_request"`
	} `json:"issue"`
	Comment struct {
		Body string `json:"body"`
		User struct {
			Login string `json:"login"`
		} `json:"user"`
	} `json:"comment"`
}

// PullHead returns the head commit of a pull request in req's repository, as it
// is now, so a person can name the pull request instead of the commit.
func PullHead(ctx context.Context, req Request, number int) (string, error) {
	repo, client, err := reader(req, maxWait)
	if err != nil {
		return "", err
	}
	pull, err := client.Pull(ctx, repo, number)
	return pull.HeadSHA, err
}

// Heads returns the head commits ev asks req's repository to gate, for Run:
//
//   - workflow_run: the commit the signal workflow ran for (ADR 0029).
//   - issue_comment: the pull request's head, when the new comment is one of
//     the commands and its author can write to the repository.
//   - push to the default branch: the head of every open pull request into it,
//     because its policy may have changed.
//
// When there are none, note says why. An event the gate doesn't handle is an
// error, so a caller with the wrong trigger notices.
func Heads(ctx context.Context, req Request, ev Event) (heads []string, note string, err error) {
	var p payload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, "", fmt.Errorf("read the %s event: %w", ev.Name, err)
	}
	repo, client, err := reader(req, maxWait)
	if err != nil {
		return nil, "", err
	}
	switch ev.Name {
	case "workflow_run":
		return []string{p.WorkflowRun.HeadSHA}, "", nil
	case "issue_comment":
		return commented(ctx, client, repo, p)
	case "push":
		return pushed(ctx, client, repo, p.Ref)
	default:
		return nil, "", fmt.Errorf("the gate does not run on %q events", ev.Name)
	}
}

func commented(ctx context.Context, client *github.Client, repo github.Repo, p payload) ([]string, string, error) {
	if len(p.Issue.PullRequest) == 0 || p.Action != "created" || !slices.Contains(commands, strings.TrimSpace(p.Comment.Body)) {
		return nil, "the comment is not a priskinator command on a pull request", nil
	}
	ok, err := client.CanWrite(ctx, repo, p.Comment.User.Login)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, p.Comment.User.Login + " needs write access to run priskinator commands", nil
	}
	pull, err := client.Pull(ctx, repo, p.Issue.Number)
	if err != nil {
		return nil, "", err
	}
	return []string{pull.HeadSHA}, "", nil
}

func pushed(ctx context.Context, client *github.Client, repo github.Repo, ref string) ([]string, string, error) {
	base, err := client.DefaultBranch(ctx, repo)
	if err != nil {
		return nil, "", err
	}
	if ref != "refs/heads/"+base.Name {
		return nil, ref + " is not the default branch", nil
	}
	heads, err := client.OpenHeads(ctx, repo, base.Name)
	if err != nil {
		return nil, "", err
	}
	if len(heads) == 0 {
		return nil, "no pull request into the default branch is open", nil
	}
	return heads, "", nil
}
