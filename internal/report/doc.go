// Package report renders a verdict for people and programs: plain text for a
// terminal, JSON, and Markdown for a PR comment (ADR 0022). Every command that
// shows a verdict, the CLI today and the gate later, renders it here, so they
// all say the same thing.
//
// report only formats the verdict it is given. It reads no files, runs no
// programs and makes no network calls; CI enforces that.
package report
