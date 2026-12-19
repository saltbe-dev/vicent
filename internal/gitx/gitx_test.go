package gitx

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRevertConflict(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "T")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "T")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	ctx := context.Background()
	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	os.WriteFile(f, []byte("one\n"), 0o644)
	if _, err := Init(ctx, dir, "start"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, []byte("two\n"), 0o644)
	first, _ := Commit(ctx, dir, "make it two", "")
	os.WriteFile(f, []byte("three\n"), 0o644)
	if _, err := Commit(ctx, dir, "make it three", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Revert(ctx, dir, first); err != ErrConflict {
		t.Fatalf("revert under a later change: %v", err)
	}
	if b, _ := os.ReadFile(f); string(b) != "three\n" {
		t.Fatalf("a failed undo must leave the files as they were: %q", b)
	}
	if dirty, _ := Dirty(ctx, dir); dirty {
		t.Fatal("a failed undo left changes behind")
	}
	if c, err := Commit(ctx, dir, "nothing", ""); err != nil || c != "" {
		t.Fatalf("empty commit: %q %v", c, err)
	}
	if _, err := Revert(ctx, dir, "HEAD; rm -rf /"); err == nil {
		t.Fatal("accepted a non-commit")
	}
}

func TestGuard(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o644)
	t.Setenv("GIT_AUTHOR_NAME", "T")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "T")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	if _, err := Init(ctx, dir, "start"); err != nil {
		t.Fatal(err)
	}
	g, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a"), []byte("y"), 0o644)
	if _, err := Commit(ctx, dir, "work", ""); err != nil {
		t.Fatal(err)
	}
	if err := g.Check(dir); err != nil {
		t.Fatalf("Vicent's own commits must not trip the guard: %v", err)
	}
	os.WriteFile(filepath.Join(dir, ".git", "hooks", "pre-commit"), []byte("#!/bin/sh\n"), 0o755)
	if err := g.Check(dir); err != ErrTampered {
		t.Fatalf("a new hook: %v", err)
	}
}

// Another git holding the index for a moment does not make a change fail.
func TestWaitsForIndexLock(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_AUTHOR_NAME", "T")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "T")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644)
	if _, err := Init(context.Background(), dir, "start"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("b"), 0o644)
	lock := filepath.Join(dir, ".git", "index.lock")
	os.WriteFile(lock, nil, 0o644)
	go func() {
		time.Sleep(300 * time.Millisecond)
		os.Remove(lock)
	}()
	if err := Amend(context.Background(), dir, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if dirty, _ := Dirty(context.Background(), dir); dirty {
		t.Error("not amended")
	}
}
