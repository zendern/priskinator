#!/usr/bin/env bash
# Checks that a built image runs the way the gate action uses it: all four
# programs start, ast-grep and gitleaks are the versions mise.toml pins, a
# real evaluation of two commits in this clone succeeds, and on a GitHub runner the image's user
# can write where only the runner can, as the job summary needs.
#
# usage: mise run image-check <image> <base commit> <head commit>
set -euo pipefail

image=$1 base=$2 head=$3

docker run --rm "$image" version
docker run --rm --entrypoint git "$image" --version

# check_version <tool> <name in mise.toml>: compares the version, the last word
# of what the tool prints, with the pin.
check_version() {
	local want got
	want=$(sed -n "s|^\"$2\" = \"\(.*\)\"\$|\1|p" mise.toml)
	got=$(docker run --rm --entrypoint "$1" "$image" --version)
	if [[ -z $want || ${got##* } != "$want" ]]; then
		echo "the image has '$got', but mise.toml pins $1 '$want'" >&2
		exit 1
	fi
}
check_version ast-grep aqua:ast-grep/ast-grep
check_version gitleaks aqua:gitleaks/gitleaks

docker run --rm --network none --volume "$PWD:/repo:ro" "$image" \
	evaluate --repo /repo --base "$base" --head "$head"

if [[ ${GITHUB_ACTIONS:-} == true ]]; then
	# The image has no shell, so git does the writing.
	docker run --rm --entrypoint git --volume "$(mktemp -d):/owned" "$image" init --quiet /owned
fi
