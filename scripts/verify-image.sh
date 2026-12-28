#!/usr/bin/env bash
# Checks that the image workflow built an image on main, from the signed
# provenance GitHub stores for it (ADR 0011). Needs a token in GH_TOKEN, or
# `gh auth login`.
#
# usage: mise run image-verify [<image>@<digest>], by default the one action.yml
# names
set -euo pipefail

repo=${GITHUB_REPOSITORY:-zendern/priskinator}
image=${1-$(sed -n 's/^  image: docker:\/\///p' action.yml)}

gh attestation verify "oci://$image" --repo "$repo" \
	--signer-workflow "$repo/.github/workflows/image.yml" --source-ref refs/heads/main
