// Package github adapts GitHub's API for reading pull requests and posting
// results (ADR 0011, ADR 0017). It returns its own types, so nothing outside
// this package depends on the API client.
//
// Everything a pull request's author can write (titles, bodies, branch names,
// labels in some repositories) is untrusted: callers treat it as data.
package github
