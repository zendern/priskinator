// Package evidence defines versioned evaluation and merge records (ADR 0009,
// ADR 0030). The stores for them are under internal/evidence/sink.
//
// A failed write must fail the check (ADR 0003): callers may not ignore an
// error from this package or from a sink.
package evidence
