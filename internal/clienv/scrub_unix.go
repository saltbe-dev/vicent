//go:build unix

package clienv

import (
	"encoding/json"
	"io"
	"os"
	"strconv"
	"syscall"
)

// heldFD names the descriptor the held variables come through after Scrub
// started Vicent again.
const heldFD = "VICENT_HELD_FD"

// Scrub takes the AI CLIs' variables out of Vicent's environment (Hold)
// and, when there were any, starts Vicent again in the same process (exec)
// without them, handing them over through a pipe: what a process was
// started with stays readable in /proc/<pid>/environ, so unsetting is not
// enough. It returns only in the Vicent that is clean.
func Scrub() {
	if fd := os.Getenv(heldFD); fd != "" {
		_ = os.Unsetenv(heldFD)
		if n, err := strconv.Atoi(fd); err == nil && n > 2 {
			f := os.NewFile(uintptr(n), "held")
			b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
			_ = f.Close()
			var vars map[string]string
			if json.Unmarshal(b, &vars) == nil {
				Keep(vars)
			}
		}
		Hold()
		return
	}
	Hold()
	mu.Lock()
	b, _ := json.Marshal(held)
	n := len(held)
	mu.Unlock()
	if n == 0 || len(b) > 32<<10 { // a pipe holds 64 KiB without a reader
		return
	}
	r, w, err := os.Pipe()
	if err != nil {
		return
	}
	defer r.Close()
	if _, err := w.Write(b); err != nil {
		w.Close()
		return
	}
	w.Close()
	fd, err := syscall.Dup(int(r.Fd())) // a dup is kept across exec
	if err != nil {
		return
	}
	exe, err := os.Executable()
	if err == nil {
		err = syscall.Exec(exe, os.Args, append(os.Environ(), heldFD+"="+strconv.Itoa(fd)))
	}
	// Exec failed: Vicent goes on, the variables held in memory only.
	_ = syscall.Close(fd)
}
