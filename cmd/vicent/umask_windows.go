//go:build windows

package main

func private(f func()) { f() }
