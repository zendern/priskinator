---
status: proposed
date: 2026-12-27
decision-makers: Nathan Zender
---

# Release from a pushed tag, and publish only files whose provenance verifies

## Context and Problem Statement

ADR 0011 asks for reproducible, signed releases with an SBOM, whose provenance is verified before publication. The gate's container image already works that way (`.github/workflows/image.yml`). The command line has no release: people would have to build it. How is a version of priskinator cut, and what does one version number promise?

## Decision Drivers

- Adopters pin priskinator, so a bad release reaches their gate.
- Tags in this repository can't be moved or deleted, so a failed release uses up its version number.
- The gate runs a published image that `action.yml` names by digest, not the code at the tag.
- One maintainer, so few manual steps.

## Considered Options

1. GoReleaser, started by a pushed tag, into a draft that the workflow publishes after verifying provenance
2. Our own build script and `gh release create`
3. release-please or a similar tool that opens a release pull request and tags on merge

## Decision Outcome

Chosen option: "GoReleaser into a draft", because it builds the archives, SBOMs, checksums and notes from one short file, and nobody can download a file before its provenance has been checked.

- **Trigger.** A pushed `vX.Y.Z` tag on `main`. With `-rc.N` after it, the release is a pre-release. Before 1.0, any release may change a format.
- **Contents.** Archives for Linux and macOS on amd64 and arm64, an SPDX SBOM for each, `checksums.txt`, and notes made from the Conventional Commit titles since the last tag. There is no `CHANGELOG.md`, because it would repeat the notes.
- **Signature.** GitHub artifact attestations, as for the image. They cover each archive, SBOM and unpacked binary. There is no separate signing key.
- **One version, one engine.** `mise run release-check` refuses a release if `action.yml` runs an image built from other code, or if the templates adopters copy pin an older gate. Run it before tagging; the release workflow runs it again on the tag.

### Consequences

- Good, because the gate and the command line of one version rate a pull request the same way.
- Good, because the same commit gives the same binaries and archives. SBOMs hold a creation time, so they differ.
- Bad, because a release needs up to two pull requests first: one for the image digest and one for the template's pin.
- Bad, because the notes are only as good as the pull request titles.
- Bad, because macOS binaries aren't notarized by Apple, so macOS blocks one downloaded with a browser.

### Confirmation

- The release workflow verifies every file before it publishes the draft.
- Pull requests that change the release setup get a trial build.

## Pros and Cons of the Options

### Our own build script

- Good, because it adds no tool.
- Bad, because archives, SBOMs, checksums and grouped notes are all code to maintain.

### A release pull request

- Good, because the notes and version can be reviewed before the tag exists.
- Bad, because a bot needs write access to `main`'s contents and tags, which is a new way to publish code that adopters trust.

## More Information

Implements the supply chain part of [ADR 0011](0011-platform-and-distribution.md) for the command line and the distribution rule in [ADR 0017](0017-actions-gate-with-oidc-token-broker.md).
