//go:build !windows

package main

import "syscall"

// private runs f with a umask that keeps what it creates to the owner.
func private(f func()) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	f()
}
