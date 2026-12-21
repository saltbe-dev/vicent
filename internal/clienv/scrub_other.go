//go:build !unix

package clienv

// Scrub takes the AI CLIs' variables out of Vicent's environment (Hold).
// Windows has no exec that keeps the process: what it was started with
// stays where the system keeps it.
func Scrub() { Hold() }
