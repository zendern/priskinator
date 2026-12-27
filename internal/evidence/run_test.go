package evidence

import (
	"strings"
	"testing"
)

// githubActions are the variables a job on GitHub Actions has.
var githubActions = map[string]string{
	"CI": "true", "GITHUB_ACTIONS": "true",
	"GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "acme/app",
	"GITHUB_RUN_ID": "1658821493", "GITHUB_RUN_ATTEMPT": "3",
	"GITHUB_WORKFLOW_REF": "acme/ci/.github/workflows/gate.yml@refs/heads/main",
	"GITHUB_WORKFLOW_SHA": strings.Repeat("e", 40),
	"RUNNER_NAME":         "GitHub Actions 12", "RUNNER_ENVIRONMENT": "github-hosted",
}

func TestDetectRun(t *testing.T) {
	onGitHub := Run{
		Platform: "github-actions", URL: "https://github.com/acme/app/actions/runs/1658821493", Attempt: 3,
		Workflow: "acme/ci/.github/workflows/gate.yml@refs/heads/main", WorkflowSHA: strings.Repeat("e", 40),
		Runner: "GitHub Actions 12", RunnerEnvironment: "github-hosted",
	}
	for name, tt := range map[string]struct {
		env  map[string]string
		want Run
	}{
		"GitHub Actions":      {githubActions, onGitHub},
		"another CI platform": {map[string]string{"CI": "1", "HOSTNAME": "build-1"}, Run{Platform: "unknown"}},
		"Azure Pipelines":     {map[string]string{"TF_BUILD": "True"}, Run{Platform: "unknown"}},
		"AWS CodeBuild":       {map[string]string{"CODEBUILD_BUILD_ID": "app:1"}, Run{Platform: "unknown"}},
		"Jenkins":             {map[string]string{"JENKINS_URL": "https://ci.example.com/"}, Run{Platform: "unknown"}},
		// Codespaces sets some of these variables outside Actions.
		"local": {map[string]string{"HOSTNAME": "anas-laptop", "GITHUB_REPOSITORY": "acme/app", "RUNNER_NAME": "x"}, Run{Platform: "local"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := DetectRun(func(k string) string { return tt.env[k] })
			if got != tt.want {
				t.Errorf("DetectRun = %+v, want %+v", got, tt.want)
			}
			e := fullEvaluation()
			e.Run = got
			mustEvaluation(t, e)
		})
	}
}
