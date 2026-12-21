package devserver

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestStopWhileInstalledWaits forces the order of a deadlock: the callback
// after the install wants a lock that the one stopping the server holds
// (the project's lock, in internal/api). Stop must not wait for it.
func TestStopWhileInstalledWaits(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o644)
	var project sync.Mutex
	called := make(chan struct{})
	ran := make(chan bool, 1)
	s := &Server{
		Dir:      dir,
		Command:  []string{"sleep", "60"},
		Installs: [][]string{{"true"}},
		OnInstalled: func(ctx context.Context) {
			close(called)
			project.Lock() // waits for the one stopping the server
			defer project.Unlock()
			ran <- ctx.Err() == nil
		},
	}
	project.Lock()
	s.Start()
	select {
	case <-called:
	case <-time.After(10 * time.Second):
		t.Fatal("the install never ended")
	}
	stopped := make(chan struct{})
	go func() {
		s.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop waits for a callback that waits for Stop's caller: deadlock")
	}
	project.Unlock()
	if <-ran {
		t.Error("the callback was told the server goes on, after it was stopped")
	}
	if st := s.Status(); st.State == StateRunning {
		t.Errorf("state after Stop: %v", st.State)
	}
}
