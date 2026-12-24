// Package arch holds no code. Its test reads the module's import graph with
// go list and fails when a package imports outside its layer, or when the
// offline layers pull in the network or the adapters, even indirectly (ADR
// 0022). depguard checks each file's direct imports; this test checks every
// package, including new ones, and their transitive dependencies.
package arch
