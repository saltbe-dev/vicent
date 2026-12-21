package video

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The Linux release has ffmpeg and ffprobe next to vicent: they are found
// there even when the PATH does not point at them.
func TestFindNextToVicent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for ffmpeg")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\necho 'ffmpeg version 8.1.4-vicent Copyright'\n"
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := executable
	executable = func() (string, error) { return filepath.Join(dir, "vicent"), nil }
	t.Cleanup(func() { executable = old })
	t.Setenv("VICENT_FFMPEG", "")
	t.Setenv("PATH", t.TempDir())
	f, err := Find()
	if err != nil {
		t.Fatal(err)
	}
	if f.Bin != filepath.Join(dir, "ffmpeg") || f.ProbeBin != filepath.Join(dir, "ffprobe") || f.Version != "8.1.4-vicent" {
		// A system ffmpeg in /usr/bin would come after: this one is first.
		t.Errorf("found %s, %s (%s)", f.Bin, f.ProbeBin, f.Version)
	}
}
