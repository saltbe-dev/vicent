package video

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// What the machine Vicent runs on can do with video, measured, so that
// what Vicent says about it is honest: how many cores and how much memory
// it may use, how much disk is free, whether a hardware H.264 encoder
// really encodes, and how fast an export's encoder goes on a few seconds
// of 1080p. The measurement is kept until the hardware or ffmpeg changes.

// DesktopApp says whether this build of Vicent has a version for the
// person's own computer to point to. Off until there is one.
var DesktopApp = false

// Machine is a measurement.
type Machine struct {
	Key string `json:"key"`
	// Cores and Memory (bytes) are what Vicent may use: a container's
	// limits, when it has them.
	Cores  float64 `json:"cores"`
	Memory int64   `json:"memory"`
	// Hardware are the hardware H.264 encoders that encoded a test.
	Hardware []string `json:"hardware,omitempty"`
	// Encoder is the one exports use, and FPS1080 its frames per second
	// on 1080p (0: not measured).
	Encoder  string    `json:"encoder"`
	FPS1080  float64   `json:"fps1080"`
	Measured time.Time `json:"measured"`
}

func readInt(file string) (int64, bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n, err == nil
}

// limits are the cores and memory Vicent may use.
func limits() (float64, int64) {
	cores := float64(runtime.NumCPU())
	if b, err := os.ReadFile("/sys/fs/cgroup/cpu.max"); err == nil {
		f := strings.Fields(string(b))
		if len(f) == 2 && f[0] != "max" {
			q, e1 := strconv.ParseFloat(f[0], 64)
			p, e2 := strconv.ParseFloat(f[1], 64)
			if e1 == nil && e2 == nil && p > 0 && q/p < cores {
				cores = q / p
			}
		}
	}
	var mem int64
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "MemTotal:"); ok {
				kb, _ := strconv.ParseInt(strings.Fields(v)[0], 10, 64)
				mem = kb << 10
			}
		}
		f.Close()
	}
	if n, ok := readInt("/sys/fs/cgroup/memory.max"); ok && n > 0 && (mem == 0 || n < mem) {
		mem = n
	}
	return math.Round(cores*10) / 10, mem
}

// hardwareTries are the hardware encoders worth a test here.
func hardwareTries() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"h264_videotoolbox"}
	case "windows":
		return []string{"h264_nvenc", "h264_qsv", "h264_amf", "h264_mf"}
	}
	return []string{"h264_nvenc", "h264_vaapi", "h264_qsv"}
}

// machineKey changes when what the measurement depends on changes.
func (f *FFmpeg) machineKey() string {
	cores, mem := limits()
	ver := f.Version
	if st, err := os.Stat(f.Bin); err == nil {
		ver += st.ModTime().String()
	}
	h := sha256.Sum256([]byte(fmt.Sprint(ver, cores, mem, runtime.GOOS, runtime.GOARCH, f.Encoder())))
	return hex.EncodeToString(h[:8])
}

// LoadMachine is the measurement kept in file, if it still holds.
func (f *FFmpeg) LoadMachine(file string) (Machine, bool) {
	var m Machine
	b, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(b, &m) != nil || m.Key != f.machineKey() {
		return Machine{}, false
	}
	return m, true
}

// Measure measures the machine (about 10 to 30 seconds) and keeps it in file.
func (f *FFmpeg) Measure(ctx context.Context, file string) (Machine, error) {
	m := Machine{Key: f.machineKey(), Encoder: f.Encoder(), Measured: time.Now().UTC()}
	m.Cores, m.Memory = limits()
	encs := f.encoders()
	for _, e := range hardwareTries() {
		if !encs[e] {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		args := []string{"-hide_banner", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30", "-frames:v", "30"}
		if e == "h264_vaapi" {
			args = append(args, "-vaapi_device", "/dev/dri/renderD128", "-vf", "format=nv12,hwupload")
		}
		args = append(args, "-c:v", e, "-f", "null", "-")
		hc := exec.CommandContext(c, f.Bin, args...)
		hc.Env = clienv.Base()
		if hc.Run() == nil {
			m.Hardware = append(m.Hardware, e)
		}
		cancel()
	}
	if m.Encoder != "" {
		m.FPS1080 = f.speed(ctx, m.Encoder)
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return m, err
	}
	return m, os.WriteFile(file, b, 0o600)
}

// speed is how many frames of 1080p the export's encoder makes in a second,
// on a test of at most 60 frames or 20 seconds.
func (f *FFmpeg) speed(ctx context.Context, enc string) float64 {
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-nostats", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=30", "-frames:v", "60"}
	args = append(args, encodeArgs(enc, forExport, 1920, 1080)...)
	args = append(args, "-pix_fmt", "yuv420p", "-progress", "pipe:1", "-f", "null", "-")
	cmd := exec.CommandContext(c, f.Bin, args...)
	cmd.Env = clienv.Base()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 0
	}
	start := time.Now()
	if cmd.Start() != nil {
		return 0
	}
	frames := 0
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "frame="); ok {
			frames, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	_ = cmd.Wait()
	took := time.Since(start).Seconds()
	if frames == 0 || took <= 0 {
		return 0
	}
	return math.Round(float64(frames)/took*10) / 10
}

// Estimate is how long exporting seconds of video at w×h and fps takes here.
func (m Machine) Estimate(seconds float64, w, h int, fps float64) time.Duration {
	if m.FPS1080 <= 0 || seconds <= 0 {
		return 0
	}
	if fps <= 0 {
		fps = 30
	}
	frames := seconds * fps * float64(w*h) / (1920 * 1080)
	return time.Duration(frames / m.FPS1080 * float64(time.Second))
}

// Heavy says whether an export of that length would take long enough here
// to be worth saying: slower than the video plays, and over two minutes.
func Heavy(took time.Duration, seconds float64) bool {
	return took > 2*time.Minute && took.Seconds() > seconds
}

// Words writes a duration as a person reads it: "about 1 h 20 min".
func Words(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "less than a minute"
	case d < time.Hour:
		return fmt.Sprintf("about %d min", int(math.Round(d.Minutes())))
	}
	h := int(d.Hours())
	m := int(math.Round(d.Minutes())) - h*60
	if m == 0 {
		return fmt.Sprintf("about %d h", h)
	}
	return fmt.Sprintf("about %d h %d min", h, m)
}

// Plain is the machine in a person's words: "2 cores and no graphics card
// Vicent can use for video".
func (m Machine) Plain() string {
	cores := strconv.FormatFloat(m.Cores, 'f', -1, 64)
	s := cores + " core"
	if m.Cores != 1 {
		s += "s"
	}
	if gb := float64(m.Memory) / (1 << 30); m.Memory > 0 && gb < 4 {
		s += fmt.Sprintf(", %.1f GB of memory", gb)
	}
	used := false
	for _, h := range m.Hardware {
		used = used || h == m.Encoder
	}
	if !used {
		s += " and no graphics card Vicent can use for video"
	}
	return s
}
