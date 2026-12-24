# Keeps the pull request fields internal/forge/github reads.
def account: if . == null then null else {login, id, type} end;
def branch: {ref, sha, repo: (if .repo == null then null else {full_name: .repo.full_name} end)};
map({
  number, state, title, body: ((.body // "") | split("\n")[0]),
  created_at, updated_at, closed_at, merged_at, merge_commit_sha, draft,
  user: (.user | account), labels: [.labels[] | {name}],
  head: (.head | branch), base: (.base | branch)
})
