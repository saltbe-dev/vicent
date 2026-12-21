package video

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEstimate(t *testing.T) {
	m := Machine{Cores: 2, FPS1080: 7.5, Encoder: "libx264"}
	// 10 minutes of 4K at 30 fps: 18000 frames, 4 times the pixels of 1080p.
	took := m.Estimate(600, 3840, 2160, 30)
	if took != time.Duration(18000*4/7.5*float64(time.Second)) {
		t.Fatalf("estimate: %v", took)
	}
	if w := Words(took); w != "about 2 h 40 min" {
		t.Errorf("words: %q", w)
	}
	if !Heavy(took, 600) || Heavy(90*time.Second, 30) || Heavy(5*time.Minute, 600) {
		t.Error("heavy")
	}
	if p := m.Plain(); p != "2 cores and no graphics card Vicent can use for video" {
		t.Errorf("plain: %q", p)
	}
	m.Hardware, m.Encoder = []string{"h264_videotoolbox"}, "h264_videotoolbox"
	if p := m.Plain(); strings.Contains(p, "graphics") {
		t.Errorf("with a working encoder: %q", p)
	}
	if (Machine{}).Estimate(600, 1920, 1080, 30) != 0 {
		t.Error("an estimate without a measurement")
	}
}

func TestMeasure(t *testing.T) {
	ff, err := Find()
	if err != nil {
		t.Skip("no ffmpeg")
	}
	file := filepath.Join(t.TempDir(), "machine.json")
	if _, ok := ff.LoadMachine(file); ok {
		t.Fatal("a measurement before measuring")
	}
	m, err := ff.Measure(context.Background(), file)
	if err != nil || m.Cores <= 0 || m.FPS1080 <= 0 || m.Encoder == "" {
		t.Fatalf("measure: %+v %v", m, err)
	}
	if got, ok := ff.LoadMachine(file); !ok || got.FPS1080 != m.FPS1080 {
		t.Error("the measurement is not kept")
	}
	t.Logf("%s: %.1f fps at 1080p with %s, hardware %v", m.Plain(), m.FPS1080, m.Encoder, m.Hardware)
}
