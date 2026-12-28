// Package ai runs the optional, escalate-only AI assessment (ADR 0008). Run
// sends one request through a provider adapter and returns only output that
// matches the schema; anything else is an error. Each adapter is a package
// under provider (ADR 0046).
package ai
