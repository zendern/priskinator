// Package engine runs one evaluation end to end (ADR 0003, ADR 0022): it
// resolves the base and head commits, reads the change set, the base policy and
// .gitattributes from git, layers the policy over the org baseline, and returns
// the verdict. Every command that evaluates a change, the CLI today and the gate
// later, calls Evaluate, so they decide the same way.
//
// engine is part of the evaluation core (ADR 0011): it makes no network calls
// and does not import the forge, AI or evidence adapters, which pass their data
// in. It is the only package outside changeset that reads git.
package engine
