// Package fetch downloads commits from GitHub into a scratch git repository,
// so the gate needs no checkout step (ADR 0033).
//
// It only transfers git objects. There is no working tree, and nothing in the
// commits is checked out or run (ADR 0005).
package fetch

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// commitID matches a full SHA-1 or SHA-256 commit ID. Anything else could name
// a branch, or be read by git as a flag.
var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// passed are the caller's environment variables git may need to reach the
// server: a proxy and its certificate authority, on self-hosted runners.
var passed = []string{
	"PATH", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "GIT_SSL_CAINFO",
}

// Commits creates a bare repository in dir, an empty directory, and fetches
// commits into it from the https address url with their full history. Every
// commit must be a full ID, so a branch that moves meanwhile changes nothing.
//
// token authenticates the download; empty means none. It reaches git through
// the environment, never the command line or the repository's configuration.
func Commits(ctx context.Context, dir, url, token string, commits ...string) error {
	if !strings.HasPrefix(url, "https://") {
		return fmt.Errorf("fetch %q: want an https address", url)
	}
	if len(commits) == 0 {
		return errors.New("no commits to fetch")
	}
	for _, c := range commits {
		if !commitID.MatchString(c) {
			return fmt.Errorf("fetch %q: not a full commit ID", c)
		}
	}
	env := environment(url, token)
	// No template, so the repository starts with no hooks.
	if err := run(ctx, dir, env, "init", "--quiet", "--bare", "--template="); err != nil {
		return err
	}
	return run(ctx, dir, env, append([]string{
		"fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--no-auto-maintenance",
		url,
	}, commits...)...)
}

// environment is everything git sees: none of the caller's git settings, and
// the token as a header sent only to url.
func environment(url, token string) []string {
	env := []string{
		"LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
		// Only https, so neither a redirect nor the address can reach a file
		// or start another program.
		"GIT_ALLOW_PROTOCOL=https",
	}
	for _, k := range passed {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	if token == "" {
		return env
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	return append(env,
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http."+url+".extraHeader",
		"GIT_CONFIG_VALUE_0=Authorization: Basic "+basic,
	)
}

// run executes one git command in dir.
func run(ctx context.Context, dir string, env []string, args ...string) error {
	config := []string{
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "credential.helper=",
		// The token must not follow a redirect to another address.
		"-c", "http.followRedirects=false",
		// Give up on a stalled transfer: under 1 kB/s for 30 seconds.
		"-c", "http.lowSpeedLimit=1000",
		"-c", "http.lowSpeedTime=30",
	}
	cmd := exec.CommandContext(ctx, "git", append(config, args...)...) //nolint:gosec // G204: fixed flags, a checked https address and full commit IDs
	cmd.Dir, cmd.Env = dir, env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
