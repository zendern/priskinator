// Package evidence defines versioned evaluation and merge records and the
// sinks that store them (ADR 0009, ADR 0030).
//
// A failed write must fail the check (ADR 0003): callers may not ignore an
// error from this package.
package evidence
