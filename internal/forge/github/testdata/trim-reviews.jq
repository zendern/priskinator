# Keeps the review fields internal/forge/github reads.
map({id, state, commit_id, submitted_at, user: (.user | if . == null then null else {login, id, type} end)})
