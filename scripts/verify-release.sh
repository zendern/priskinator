#!/usr/bin/env bash
# Checks the signed provenance of every file in a draft release, and of the
# binaries in ./dist that its archives hold. The release workflow runs this
# before it publishes the draft (ADR 0042). Needs a token in GH_TOKEN.
#
# usage: mise run release-verify <tag>
set -euo pipefail

tag=$1
repo=${GITHUB_REPOSITORY:-zendern/priskinator}
draft=$(mktemp -d)
trap 'rm -rf "$draft"' EXIT

gh release download "$tag" --repo "$repo" --dir "$draft"
for file in "$draft"/* dist/priskinator_*/priskinator; do
	gh attestation verify "$file" --repo "$repo" \
		--signer-workflow "$repo/.github/workflows/release.yml" --source-ref "refs/tags/$tag"
done
