# Keeps the timeline fields internal/forge/github reads. It drops commit author
# names and emails.
def account: if . == null then null else {login, id, type} end;
map({
  event, created_at, submitted_at, sha, commit_id, state,
  committer: (if .event == "committed" then {date: .committer.date} else null end),
  actor: (.actor | account), user: (.user | account), assignee: (.assignee | account),
  label: (.label | if . == null then null else {name} end),
  performed_via_github_app: (.performed_via_github_app | if . == null then null else {slug} end)
} | with_entries(select(.value != null)))
