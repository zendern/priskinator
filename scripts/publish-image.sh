#!/usr/bin/env bash
# Builds the gate image for amd64 and arm64 and pushes it, tagged with the
# commit it is built from. Only the image workflow runs this: it is logged in
# to both registries, signs the digest this writes to the step's outputs, and
# has checked an image built from the same commit.
#
# usage: BUILDKIT=<image of BuildKit> mise run image-publish <image>
set -euo pipefail

image=$1
: "${BUILDKIT:?}" "${GITHUB_OUTPUT:?}" "${GITHUB_REPOSITORY:?}" "${GITHUB_SERVER_URL:?}"
: "${GITHUB_SHA:?}" "${GITHUB_STEP_SUMMARY:?}" "${RUNNER_TEMP:?}"

# Building for two platforms at once needs BuildKit in a container.
docker buildx create --use --driver-opt "image=$BUILDKIT"
# Provenance comes from the workflow's signed attestation, not BuildKit's
# unsigned one.
docker buildx build --platform linux/amd64,linux/arm64 --provenance=false \
	--build-arg "VERSION=$GITHUB_SHA" \
	--label "org.opencontainers.image.source=$GITHUB_SERVER_URL/$GITHUB_REPOSITORY" \
	--label "org.opencontainers.image.revision=$GITHUB_SHA" \
	--tag "$image:sha-$GITHUB_SHA" --metadata-file "$RUNNER_TEMP/image.json" --push .

digest=$(jq -er '."containerimage.digest"' "$RUNNER_TEMP/image.json")
echo "digest=$digest" >>"$GITHUB_OUTPUT"
echo "Published \`$image@$digest\`" >>"$GITHUB_STEP_SUMMARY"
