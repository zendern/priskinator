#!/usr/bin/env bash
# Checks that a built image runs the way the gate action uses it: all three
# programs start, ast-grep is the version priskinator accepts, a real evaluation
# of two commits in this clone succeeds, and on a GitHub runner the image's user
# can write a file that belongs to the runner, as the job summary does.
#
# usage: check-image.sh <image> <base commit> <head commit>
set -euo pipefail

image=$1 base=$2 head=$3

docker run --rm "$image" version
docker run --rm --entrypoint git "$image" --version

want=$(sed -n 's/^"aqua:ast-grep\/ast-grep" = "\(.*\)"$/\1/p' mise.toml)
got=$(docker run --rm --entrypoint ast-grep "$image" --version)
if [[ $got != "ast-grep $want" ]]; then
	echo "the image has '$got', but mise.toml pins '$want'" >&2
	exit 1
fi

docker run --rm --network none --volume "$PWD:/repo:ro" "$image" \
	evaluate --repo /repo --base "$base" --head "$head"

if [[ ${GITHUB_ACTIONS:-} == true ]]; then
	summary=$(mktemp)
	docker run --rm --entrypoint sh --volume "$summary:/summary" "$image" -c 'id >>/summary'
	cat "$summary"
fi
