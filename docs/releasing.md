# Release a version

Pushing a version tag publishes a release ([ADR 0042](adr/0042-release-from-a-tag.md)). A tag can't be moved or deleted afterwards, so check first.

## 1. Get `main` ready

The gate and the binaries of a version must be the same code:

1. After the last code change merges, wait for the `image` workflow on `main`. Its summary names the image it published.
2. In a pull request, set that image in `action.yml`.
3. After that merges, set its commit in `templates/github/priskinator-gate.yml` and `templates/github/priskinator.sts.yaml`, in one pull request.

Then, on an up-to-date `main`:

```sh
mise run release-check     # says what is missing
mise run release-snapshot  # optional: builds the files into ./dist
```

## 2. Tag it

```sh
git tag -s v0.1.0 -m v0.1.0
git push origin v0.1.0
```

Use a release candidate, such as `v0.1.0-rc.1`, for a rehearsal: it is published as a pre-release. The first release of a new setup should be one.

The `release` workflow then builds the files, puts them in a draft, attests and verifies them, and publishes the draft. If it fails, nothing is public. Re-run it for a passing problem. For a mistake in the code, fix it on `main` and use the next version number.

## 3. Check it

Read the notes and edit them on GitHub if a title is unclear. Then verify a download:

```sh
gh release download v0.1.0 --repo zendern/priskinator --pattern '*linux_amd64.tar.gz'
gh attestation verify priskinator_0.1.0_linux_amd64.tar.gz --repo zendern/priskinator \
  --signer-workflow zendern/priskinator/.github/workflows/release.yml --source-ref refs/tags/v0.1.0
```
