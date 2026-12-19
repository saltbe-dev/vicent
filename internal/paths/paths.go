// Package paths says where Vicent keeps its state.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// DataDir is VICENT_DATA_DIR, else the platform's per-user data folder.
func DataDir() string {
	if d := os.Getenv("VICENT_DATA_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Vicent")
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "Vicent")
		}
		return filepath.Join(home, "AppData", "Local", "Vicent")
	}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "vicent")
	}
	return filepath.Join(home, ".local", "share", "vicent")
}

// State is the file with the allowed folders and the projects.
func State(dir string) string { return filepath.Join(dir, "state.json") }

// Socket is the control socket: the owner of this computer, no token.
func Socket(dir string) string { return filepath.Join(dir, "vicent.sock") }

// Key is the file with the key the web UI signs in with.
func Key(dir string) string { return filepath.Join(dir, "ui.key") }

// Runs is where each agent run's MCP configuration is written.
func Runs(dir string) string { return filepath.Join(dir, "runs") }

// Addr is where the running daemon writes its web address.
func Addr(dir string) string { return filepath.Join(dir, "ui.addr") }

// Presets is the photo preset library.
func Presets(dir string) string { return filepath.Join(dir, "presets") }

// Photos is the photos presets are tried on (Vicent's copies).
func Photos(dir string) string { return filepath.Join(dir, "photos") }
