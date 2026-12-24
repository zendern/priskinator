// Package content runs pinned ast-grep rule packs over the added lines of a
// change (ADR 0006, ADR 0012, ADR 0026). It sees file contents as data the
// engine reads from git, never the repository itself, and returns findings
// for the verdict to fire like path rules.
package content
