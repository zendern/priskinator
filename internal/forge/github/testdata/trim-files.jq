# Keeps the changed file fields internal/forge/github reads.
map({filename, status, additions, deletions, previous_filename} | with_entries(select(.value != null)))
