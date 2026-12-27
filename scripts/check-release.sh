#!/usr/bin/env bash
# Checks that HEAD can be released. A pushed tag can't be moved or deleted
# (the tag ruleset), so run this before tagging: `mise run release-check`. The
# release workflow runs it again on the tag.
#
# usage: check-release.sh [tag]
set -euo pipefail

failed=0
fail() {
	echo "not ready: $1" >&2
	failed=1
}

if [[ $# -gt 0 && ! $1 =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.(0|[1-9][0-9]*))?$ ]]; then
	fail "$1 is not a version tag, such as v0.1.0 or v1.0.0-rc.1"
fi

git merge-base --is-ancestor HEAD origin/main || fail "HEAD is not on main"

# The gate runs a published image, not this checkout, so a release whose image is
# older would rate pull requests differently in the gate than on the command
# line. Tests don't reach either binary.
image=$(sed -n 's|^  image: docker://ghcr.io/zendern/priskinator:sha-\([0-9a-f]\{40\}\)@sha256:.*|\1|p' action.yml)
if [[ -z $image ]] || ! git cat-file -e "$image^{commit}" 2>/dev/null; then
	fail "action.yml names no image built from a commit in this clone"
elif ! git diff --quiet "$image" HEAD -- cmd internal go.mod go.sum Dockerfile ':!*_test.go' ':!*/testdata/*' ||
	! diff <(git show "$image:mise.toml" | grep -E 'ast-grep/ast-grep"|gitleaks/gitleaks"') \
		<(git show HEAD:mise.toml | grep -E 'ast-grep/ast-grep"|gitleaks/gitleaks"') >/dev/null; then
	fail "action.yml runs the image built from ${image:0:7}, and priskinator has changed since"
fi

# Adopters copy the template, so the gate it pins must be this release's.
for file in templates/github/priskinator-gate.yml templates/github/priskinator.sts.yaml; do
	pin=$(sed -n 's|.*zendern/priskinator/.*gate\\\{0,1\}\.yml@\([0-9a-f]\{40\}\).*|\1|p' "$file" | sort -u)
	if [[ ! $pin =~ ^[0-9a-f]{40}$ ]] || ! git cat-file -e "$pin^{commit}" 2>/dev/null; then
		fail "$file names no single gate commit in this clone"
	elif ! git diff --quiet "$pin" HEAD -- action.yml .github/workflows/gate.yml; then
		fail "$file pins the gate at ${pin:0:7}, and the gate has changed since"
	fi
done

[[ $failed == 0 ]] && echo "ready to release $(git rev-parse HEAD)"
exit "$failed"
