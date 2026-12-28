---
status: accepted
date: 2026-12-28
decision-makers: Nathan Zender
---

# Store evidence in S3 with object lock, through a role that can only write

Amends ADR 0009 (decision 2, the bullet that names MinIO), ADR 0022 (Layers, what `internal/gate` may import) and ADR 0030 (Decision Outcome, how a sink treats a record that is already there, and which evaluations get a record).

## Context and Problem Statement

ADR 0009 chose an S3-compatible store in write-once mode, reached through OIDC federation by a role that may only put objects, with MinIO for tests. Building it (#48) leaves open how a retry is told apart from an overwrite when the role can't read, what the sink checks before it writes something nobody can remove, and what to test against: the MinIO community repository was archived on 2026-04-25 and no longer publishes binaries or images.

## Decision Drivers

- Nobody, the gate included, can change or remove a record before its retention ends (threat T10).
- The gate's role holds as little permission as possible.
- A lost answer or a rerun must not turn a stored record into a failed check.
- A record that isn't evidence must never get in, because it can't be taken out.
- The tests must show a real store refusing a deletion, not a fake one.

## Considered Options

For a record that is already stored:

1. Write only when the key is free, and take "already there" as stored
2. Write only when the key is free, and read the existing object to compare

For the tests:

1. The last MinIO release
2. versitygw
3. A fake in memory

## Decision Outcome

Chosen options: "take 'already there' as stored", because the key is the hash of the content and the role then needs no read permission, and "versitygw", because it is maintained, open source and enforces object lock.

- `internal/evidence/sink/s3` writes each record with one `PutObject`, locked in compliance mode. Retention starts at the write and is 397 days unless configured, the longest 13 months can be.
- The request has `If-None-Match: *`, so the store refuses a second write under the same key. The sink reports that as success. It first checks that the key holds the SHA-256 of the record's bytes, so only the same record can have that key. Replacement for ADR 0030's rule for this store: different bytes under a name can't be detected when writing. An auditor detects them, because the hash doesn't match.
- The request carries the record's SHA-256, which the store checks against what it received.
- The sink refuses, before sending anything, an evaluation whose `run.platform` isn't a supported CI platform (`local`, `unknown` or missing), and a record type it doesn't know. The filesystem sink still takes them.
- An answer without a version ID is an error: object lock needs versioning, so such a store ignored the lock.
- The store's address must be https. Redirects are refused.
- The only credentials are a 15-minute session of a role, which the sink gets by exchanging the job's GitHub OIDC token with `AssumeRoleWithWebIdentity`. It has no setting for a key, and it reads no AWS variables or configuration files, so a stored key can't be picked up by accident.
- The role's two policies are in `templates/aws`. The trust policy names the repository and its owner by ID, the default branch, and the gate workflow at a full commit ID. The permission policy allows adding objects under the repository's prefix, and only with `If-None-Match`, which makes the store refuse an overwrite even from changed code.
- The AWS SDK for Go is used in this package only, which a depguard rule checks. It is the reference client for conditional writes, object lock and web identity.
- The gate writes the record, because it must happen between the verdict and the check: one record for each pull request the check is for, then the check. If a write fails, the verdict becomes a failed evaluation, so the check fails in advisory and enforcing mode. In shadow mode it stays neutral and says so. The check says only that the record wasn't stored; the reason goes to the job's log, because it can name a cloud account.
- A verdict that is out of date before it is posted (the pull request moved on or closed) gets no record. It decided nothing, and the run for the new commit writes its own.
- Replacement for ADR 0022's `internal/gate` row: it may also import `internal/evidence`, `internal/evidence/sink` and `internal/evidence/sink/s3`.
- Replacement for ADR 0009's MinIO bullet: versitygw, pinned in `mise.toml`, is the S3-compatible store that local development and the tests use.

### Consequences

- Good, because the gate's role needs `s3:PutObject` and `s3:PutObjectRetention` and nothing else, so a stolen session can't read or remove evidence.
- Good, because the same code writes to AWS and to any store that supports conditional writes and object lock.
- Bad, because a store that ignores `If-None-Match` adds another version on a retry. The first version stays locked.
- Bad, because the AWS SDK adds about ten modules.

### Confirmation

Tests in `internal/evidence/sink/s3` write to a versitygw process and check that a record is stored once, that the bucket's owner can neither delete it nor shorten its lock, and that a bucket without object lock is an error. Tests of the role run versitygw's IAM service with the policies from `templates/aws` and a stand-in for GitHub's token issuer. They check that the role can add a record and can't overwrite, read, list or delete one or write in another repository's folder, and that a token with any other owner, repository, branch, workflow or audience is refused. Gate tests check that the record is written before the check and that a refused write fails it. Tests with recorded answers cover a lost answer, a refusal and a redirect.

## Pros and Cons of the Options

### Take "already there" as stored

- Good, because the role can't read.
- Bad, because it relies on the key's hash instead of a comparison.

### Read the existing object to compare

- Good, because a mismatch is found at once.
- Bad, because the role needs `s3:GetObject`, for a case that only someone who already has write access could cause.

### The last MinIO release

- Good, because ADR 0009 names it.
- Bad, because it gets no security fixes and has to be built from source.

### versitygw

- Good, because it is one Apache-2.0 binary with releases for every platform we use.
- Bad, because fewer people know it.

### A fake in memory

- Good, because it needs no tool.
- Bad, because it proves only that the fake locks records.

## More Information

- Issue #48. ADR 0009 (evidence storage), ADR 0030 (record names).
- [Conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes-enforce.html) and [object lock](https://docs.aws.amazon.com/AmazonS3/latest/userguide/object-lock.html) in S3, [minio/minio](https://github.com/minio/minio) (archived), [versitygw](https://github.com/versity/versitygw).
