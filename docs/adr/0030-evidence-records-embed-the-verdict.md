---
status: accepted; amended by 0043
date: 2026-12-24
decision-makers: Nathan Zender
---

# Evidence records embed the verdict JSON and are named by time and content hash

Amends ADR 0009 (decision 1, the records' shape; decision 2, the storage prefix) and ADR 0022 (Layers, what `cmd/priskinator` may import).

## Context and Problem Statement

ADR 0009 sketched the evaluation record before the verdict had a published format. Its example repeats the verdict's fields (commits, policy hash, tool version, risk, factors, triggers) in a different layout. ADR 0024 has since given the verdict its own versioned JSON, with the same commits, policy hashes and tool version in it. That example also assumed GitHub: a repository name without its host, and a pull request number. What does the evaluation record hold, how is it named so a merge record can point at it, and how does a sink keep it from being overwritten?

## Decision Drivers

- An auditor must see exactly the verdict people saw, not a second rendering of it.
- One format per thing: the same fields mapped twice can drift apart.
- Identical inputs must give an identical record (ADR 0003, threat T10).
- The tool must run on any git host (ADR 0011), and one store may serve several.
- Storage is write-once (ADR 0009, decision 2), so a retry must not need an overwrite.

## Considered Options

1. Map the verdict into ADR 0009's own layout, field by field
2. Embed the verdict JSON unchanged in a small envelope

## Decision Outcome

Amended by ADR 0043: the S3 sink takes a key that is already stored as the same record, because the key holds the hash and it can't read, and the gate keeps no record of a verdict it doesn't post. The original text is kept below for history.

Chosen option: "Embed the verdict JSON unchanged", because the record then holds the published verdict and nothing can drift.

Replacement for ADR 0009's evaluation record example:

```json
{
  "schema": "priskinator.evidence.evaluation/v1",
  "host": "github.com",
  "repo": "org/repo",
  "change_id": "123",
  "evaluated_at": "2026-12-24T00:00:00Z",
  "run": {
    "platform": "github-actions",
    "url": "https://github.com/org/repo/actions/runs/123456",
    "attempt": 1,
    "workflow": "org/repo/.github/workflows/gate.yml@refs/heads/main",
    "workflow_sha": "…",
    "runner": "GitHub Actions 12",
    "runner_environment": "github-hosted"
  },
  "image_digest": "sha256:…",
  "policy_source": "org/priskinator-policy@<sha>",
  "diff_sha256": "…",
  "verdict": {"schema": "priskinator.verdict/v1", "…": "…"}
}
```

- `verdict` is the document `priskinator evaluate --format json` prints. It carries the commits, policy hashes, tool version, triggers, reasons and score. Its own `schema` field versions it, so a new verdict version does not need a new record version.
- `diff_sha256` is the hex SHA-256 of git's raw listing followed by its patch, the exact bytes the engine parsed. A different git version may write another diff for the same commits. It is missing when evaluation failed before the diff was read.
- `host` is the git host's name, such as `github.com`, `gitlab.com` or a self-hosted name. `org/repo` can exist on two hosts, so a repository is the host and the path together. The merge record has it too.
- The merge record names an account by the host's permanent ID, with its current name beside it for reading: a login can be renamed and reused, and Bitbucket Cloud no longer identifies accounts by username. `merge_method` is the host's own word, because hosts differ, and is missing when the host doesn't say. An author whose host doesn't mark bots has type `unknown` and is recorded as `responsible_user: unverified` (ADR 0015).
- `change_id` is the host's own ID for the pull request, merge request or change. It is a string because not every host uses numbers: AWS CodeCommit's API types it as a string, and Gerrit has a text Change-Id.
- `run` says where the evaluation ran, so an auditor can go from a record to the job and compare it with the store's access log. It is read from the variables GitHub Actions sets, the only supported platform. A run on any other CI platform is recorded as `unknown`. It is self-reported: the access log stays the proof (ADR 0009).
- `run.runner` is the platform's name for the runner, not the operating system's host name, which in a container is only the container's. A run outside CI is recorded as `local` and nothing else: a developer's machine name proves nothing and may name a person, in a record nobody can delete. A store of real evidence must refuse a `local` or `unknown` record (#48); the filesystem sink takes one, for testing.
- The merge record has no `run`. Its facts come from the git host, where they can be checked again, and `evaluation_id` leads to the evaluation's run. #49 can add one if its collector needs it.
- `change_id`, `image_digest` and `policy_source` are left out when there is none, as in a local run.
- Every evaluation gets a record, including one that failed.
- The AI fields wait for the AI pass (#55), which must also record the deterministic result separately, and `waivers_applied` waits for waivers (#50). Until then a record says nothing about either, rather than claiming a value nobody computed.
- A record's ID is its time and the SHA-256 of its bytes, `20261224T000000Z-<sha256>`. It is stored at `<host>/<repo>/evaluations/<id>.json`. IDs sort by time, so a date range is a range of names; the hash shows whether a record was altered; and the host and repository prefix is what the store's permissions in ADR 0009 are granted on.
- The caller passes the time, to the second in UTC. The same inputs and time give the same bytes and the same ID.
- A record is checked against its JSON Schema before it is stored, so an invalid one is an error, not evidence.
- A sink never replaces a record. Storing the same record again succeeds, so a retry is safe; different bytes under the same name are an error. An error from a sink fails the check (ADR 0009, decision 2), which is the caller's job.
- The `Sink` interface is in `internal/evidence/sink`, and each store is a package under it, such as `sink/file`, so a store's dependencies stay in its own package.
- The schema is `internal/evidence/evaluation.v1.schema.json`. Until 1.0, v1 may gain optional fields, which keeps earlier records valid; #150 sets the promise after that.
- `internal/evidence` may import `internal/report` for the verdict JSON, as `internal/forge/github` already may (ADR 0022).
- `host` is where the repository lives, not the machine that ran the evaluation. `evaluate` works out the host and repository instead of asking: from the pull request with `--pr`, otherwise from the address of the clone's origin remote. When that gives no full host name, as with an alias from an SSH configuration, storing the record fails instead of recording a guess. The values are a label and not proof: whoever runs the command controls the clone. Proof of origin comes from the store accepting writes only from the gate (ADR 0009).
- `priskinator evaluate --evidence-dir <dir> [--change-id <id>]` stores the record with the filesystem sink. The command prints the verdict either way and exits 1 when the record can't be stored.
- Replacement for ADR 0022's entry-points row: `cmd/priskinator` may import `internal/engine`, `internal/report` and `internal/evidence`, with the sinks under it (and `internal/gate`). It hands the engine's verdict to a sink and decides nothing itself.

### Consequences

- Good, because an auditor reads one verdict format everywhere.
- Good, because a merge record can name an evaluation by ID and find it without a search.
- Bad, because a reader must validate the record and the verdict inside it against two schemas.
- Bad, because the record's commits are one level down, in `verdict`.

### Confirmation

`internal/evidence` tests validate computed and failed records against both schemas, check that the schema rejects unknown keys and host and repository names that could leave the store, that the same repository path on two hosts gets two folders, that the same input gives the same bytes and ID, and that the filesystem sink accepts a repeat and refuses to overwrite.

## Pros and Cons of the Options

### Map the verdict field by field

- Good, because it matches the ADR 0009 example.
- Bad, because the verdict is then written in three places: the internal type, the verdict JSON and the record.

### Embed the verdict

- Good, because the record is a small envelope.
- Bad, because the record's shape differs from the ADR 0009 example.

## More Information

- Issue #31. AWS CodeCommit [GetPullRequest](https://docs.aws.amazon.com/codecommit/latest/APIReference/API_GetPullRequest.html) and Gerrit [ChangeInfo](https://gerrit-review.googlesource.com/Documentation/rest-api-changes.html#change-info) show the change IDs. Bitbucket Cloud's [account changes](https://developer.atlassian.com/cloud/bitbucket/bitbucket-api-changes-gdpr/) and Azure DevOps' [merge strategies](https://learn.microsoft.com/en-us/javascript/api/azure-devops-extension-api/gitpullrequestmergestrategy) show the account and merge differences.
- ADR 0011 (any forge), ADR 0022 (layers), ADR 0024 (verdict JSON).
