package evidence

import "strconv"

// Values of Run.Platform.
const (
	platformGitHubActions = "github-actions"
	// platformLocal is a run outside CI, such as on a developer's machine.
	platformLocal = "local"
	// platformUnknown is any CI platform other than GitHub Actions, the only
	// supported one.
	platformUnknown = "unknown"
)

// Run says where an evaluation ran, as opposed to Evaluation's Host, which is
// where the repository lives. A platform leaves out what it doesn't say. It is
// what the job reports about itself, so it leads an auditor to the job but
// proves nothing on its own.
type Run struct {
	// Platform is the CI platform, "local" outside CI, or "unknown".
	Platform string `json:"platform"`
	// URL is the page of the run on the platform.
	URL string `json:"url,omitempty"`
	// Attempt counts from 1 when a rerun keeps the same URL.
	Attempt int `json:"attempt,omitempty"`
	// Workflow is the file that defines the run, as the platform names it.
	Workflow string `json:"workflow,omitempty"`
	// WorkflowSHA is the commit that file came from.
	WorkflowSHA string `json:"workflow_sha,omitempty"`
	// Runner is the platform's name for the machine that ran the job.
	Runner string `json:"runner,omitempty"`
	// RunnerEnvironment is the platform's own word for who runs that machine,
	// such as github-hosted or self-hosted.
	RunnerEnvironment string `json:"runner_environment,omitempty"`
}

// DetectRun reads where this process runs from the variables GitHub Actions
// sets. Callers pass os.Getenv. A local run says only that: the machine's name
// proves nothing and may name a person, in a record nobody can delete.
func DetectRun(getenv func(string) string) Run {
	if getenv("GITHUB_ACTIONS") == "true" {
		// An attempt that isn't a number is left out, like a missing one.
		attempt, _ := strconv.Atoi(getenv("GITHUB_RUN_ATTEMPT"))
		return Run{
			Platform:          platformGitHubActions,
			URL:               getenv("GITHUB_SERVER_URL") + "/" + getenv("GITHUB_REPOSITORY") + "/actions/runs/" + getenv("GITHUB_RUN_ID"),
			Attempt:           attempt,
			Workflow:          getenv("GITHUB_WORKFLOW_REF"),
			WorkflowSHA:       getenv("GITHUB_WORKFLOW_SHA"),
			Runner:            getenv("RUNNER_NAME"),
			RunnerEnvironment: getenv("RUNNER_ENVIRONMENT"),
		}
	}
	// These say only that a CI platform is running the job, so that it isn't
	// recorded as local. Several platforms don't set CI.
	for _, name := range []string{"CI", "TF_BUILD", "CODEBUILD_BUILD_ID", "JENKINS_URL"} {
		if getenv(name) != "" {
			return Run{Platform: platformUnknown}
		}
	}
	return Run{Platform: platformLocal}
}
