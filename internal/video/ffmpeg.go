// Package video is Vicent's video track: proxies to edit on at once, an
// edit decision list over the original (cuts, captions, a look, a frame),
// and the export from the original at full quality.
//
// Everything runs through ffmpeg, but only the fixed operations in this
// package: no free arguments reach it, every input is a file the caller has
// checked, and nothing is ever written over an input.
package video

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrNoFFmpeg is returned when ffmpeg is not on this computer.
var ErrNoFFmpeg = errors.New("ffmpeg was not found: install it (on a Mac, `brew install ffmpeg`), or set VICENT_FFMPEG to its path")

// FFmpeg is the ffmpeg (and ffprobe) Vicent uses.
type FFmpeg struct {
	Bin, ProbeBin string
	Version       string

	once    sync.Once
	encs    map[string]bool
	mu      sync.Mutex
	encoder string // the H.264 encoder that worked, once one has
}

// executable is where Vicent's own executable is (tests point it elsewhere).
var executable = os.Executable

// Find looks for ffmpeg: VICENT_FFMPEG (its path), then the PATH, then
// next to Vicent's own executable, then where package managers put it (an app opened from the Finder has a short
// PATH). ffprobe is the one next to it.
func Find() (*FFmpeg, error) {
	var tries []string
	if p := os.Getenv("VICENT_FFMPEG"); p != "" {
		tries = append(tries, p)
	} else {
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			tries = append(tries, p)
		}
		// The one that came with Vicent (the Linux release has it next to
		// the executable), wherever the PATH points.
		if exe, err := executable(); err == nil {
			name := "ffmpeg"
			if runtime.GOOS == "windows" {
				name = "ffmpeg.exe"
			}
			tries = append(tries, filepath.Join(filepath.Dir(exe), name))
		}
		switch runtime.GOOS {
		case "darwin":
			tries = append(tries, "/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/opt/local/bin/ffmpeg")
		case "linux":
			tries = append(tries, "/usr/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/snap/bin/ffmpeg")
		case "windows":
			if d := os.Getenv("LOCALAPPDATA"); d != "" {
				tries = append(tries, filepath.Join(d, "Microsoft", "WinGet", "Links", "ffmpeg.exe"))
			}
		}
	}
	for _, bin := range tries {
		st, err := os.Stat(bin)
		if err != nil || st.IsDir() {
			continue
		}
		probe := filepath.Join(filepath.Dir(bin), strings.Replace(filepath.Base(bin), "ffmpeg", "ffprobe", 1))
		if _, err := os.Stat(probe); err != nil {
			continue
		}
		f := &FFmpeg{Bin: bin, ProbeBin: probe}
		vc := exec.Command(bin, "-hide_banner", "-version")
		vc.Env = clienv.Base()
		out, err := vc.Output()
		if err != nil {
			continue
		}
		if m := regexp.MustCompile(`ffmpeg version (\S+)`).FindSubmatch(out); m != nil {
			f.Version = string(m[1])
		}
		return f, nil
	}
	return nil, ErrNoFFmpeg
}

func (f *FFmpeg) encoders() map[string]bool {
	f.once.Do(func() {
		f.encs = map[string]bool{}
		ec := exec.Command(f.Bin, "-hide_banner", "-encoders")
		ec.Env = clienv.Base()
		out, _ := ec.Output()
		for _, l := range strings.Split(string(out), "\n") {
			if fs := strings.Fields(l); len(fs) >= 2 && len(fs[0]) == 6 {
				f.encs[fs[1]] = true
			}
		}
	})
	return f.encs
}

// h264 are the H.264 encoders to try, best first: the system's own
// (hardware, and no patent question for Vicent), then x264, then OpenH264
// (in builds without GPL parts).
func (f *FFmpeg) h264() []string {
	var order []string
	switch runtime.GOOS {
	case "darwin":
		order = []string{"h264_videotoolbox", "libx264", "libopenh264"}
	case "windows":
		order = []string{"h264_mf", "libx264", "libopenh264"}
	default:
		order = []string{"libx264", "libopenh264"}
	}
	f.mu.Lock()
	good := f.encoder
	f.mu.Unlock()
	encs := f.encoders()
	var out []string
	if good != "" {
		out = append(out, good)
	}
	for _, e := range order {
		if encs[e] && e != good {
			out = append(out, e)
		}
	}
	return out
}

// Encoder is the H.264 encoder Vicent uses ("" when there is none).
func (f *FFmpeg) Encoder() string {
	if e := f.h264(); len(e) > 0 {
		return e[0]
	}
	return ""
}

// quality is how hard to encode: a proxy is quick and small, an export is
// the finished film.
type quality int

const (
	forProxy quality = iota
	forExport
)

// encodeArgs are the video encoder's options for a picture of w×h.
func encodeArgs(enc string, q quality, w, h int) []string {
	px := float64(w * h)
	// Bitrates for the encoders that take one: about 2 Mb/s for a 540p
	// proxy, 12 Mb/s for 1080p, scaled by the picture's size.
	rate := func(per1080 float64) string {
		return strconv.Itoa(max(1, int(per1080*px/(1920*1080)+0.5))) + "M"
	}
	switch enc {
	case "libx264":
		if q == forProxy {
			return []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "23"}
		}
		return []string{"-c:v", "libx264", "-preset", "medium", "-crf", "18"}
	case "h264_videotoolbox":
		if q == forProxy {
			return []string{"-c:v", enc, "-allow_sw", "1", "-b:v", rate(6)}
		}
		return []string{"-c:v", enc, "-allow_sw", "1", "-b:v", rate(14)}
	default: // libopenh264, h264_mf
		if q == forProxy {
			return []string{"-c:v", enc, "-b:v", rate(6)}
		}
		return []string{"-c:v", enc, "-b:v", rate(14)}
	}
}

// Info is what ffprobe says of a video, as it shows (a phone video turned
// on its side reports its size turned).
type Info struct {
	Duration float64 `json:"duration"` // seconds
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	FPS      float64 `json:"fps"`
	Codec    string  `json:"codec"`
	Audio    bool    `json:"audio"`
}

// Probe reads a video's info.
func (f *FFmpeg) Probe(ctx context.Context, path string) (Info, error) {
	var in Info
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.ProbeBin, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "--", path)
	cmd.Env = clienv.Base()
	out, err := cmd.Output()
	if err != nil {
		return in, errors.New("this is not a video ffmpeg can read")
	}
	return parseProbe(out)
}

func parseProbe(out []byte) (Info, error) {
	var in Info
	var p struct {
		Streams []struct {
			CodecType    string `json:"codec_type"`
			CodecName    string `json:"codec_name"`
			Width        int    `json:"width"`
			Height       int    `json:"height"`
			AvgFrameRate string `json:"avg_frame_rate"`
			RFrameRate   string `json:"r_frame_rate"`
			Duration     string `json:"duration"`
			Disposition  struct {
				AttachedPic int `json:"attached_pic"`
			} `json:"disposition"`
			Tags struct {
				Rotate string `json:"rotate"`
			} `json:"tags"`
			SideData []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return in, errors.New("this is not a video ffmpeg can read")
	}
	video := false
	for _, s := range p.Streams {
		switch {
		case s.CodecType == "audio":
			in.Audio = true
		case s.CodecType == "video" && s.Disposition.AttachedPic == 0 && !video:
			video = true
			in.Width, in.Height, in.Codec = s.Width, s.Height, s.CodecName
			in.FPS = rational(s.AvgFrameRate)
			if in.FPS <= 0 || in.FPS > 1000 {
				in.FPS = rational(s.RFrameRate)
			}
			rot := 0.0
			if r, err := strconv.ParseFloat(s.Tags.Rotate, 64); err == nil {
				rot = r
			}
			for _, sd := range s.SideData {
				if sd.Rotation != 0 {
					rot = sd.Rotation
				}
			}
			if int(rot+360)%180 == 90 {
				in.Width, in.Height = in.Height, in.Width
			}
			if d, err := strconv.ParseFloat(s.Duration, 64); err == nil {
				in.Duration = d
			}
		}
	}
	if d, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil && d > 0 {
		in.Duration = d
	}
	if !video || in.Width <= 0 || in.Height <= 0 {
		return in, errors.New("this file has no video")
	}
	if in.Duration <= 0 {
		return in, errors.New("this video has no length ffmpeg can read")
	}
	if in.FPS <= 0 {
		in.FPS = 30
	}
	return in, nil
}

func rational(s string) float64 {
	a, b, ok := strings.Cut(s, "/")
	n, err := strconv.ParseFloat(a, 64)
	if err != nil {
		return 0
	}
	if !ok {
		return n
	}
	d, err := strconv.ParseFloat(b, 64)
	if err != nil || d == 0 {
		return 0
	}
	return n / d
}

// run runs ffmpeg with args (in dir, when given), reporting how far it is
// in seconds of output when progress is set.
func (f *FFmpeg) run(ctx context.Context, dir string, args []string, progress func(sec float64)) error {
	all := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-nostats"}, args...)
	if progress != nil {
		// -progress goes first: options after the last output would be
		// ignored.
		all = append([]string{"-progress", "pipe:1"}, all...)
	}
	cmd := exec.CommandContext(ctx, f.Bin, all...)
	cmd.Env = clienv.Base()
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	var stderr strings.Builder
	cmd.Stderr = &capped{w: &stderr, n: 16 << 10}
	var out io.ReadCloser
	if progress != nil {
		var err error
		if out, err = cmd.StdoutPipe(); err != nil {
			return err
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if out != nil {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok {
				if us, err := strconv.ParseInt(v, 10, 64); err == nil && us >= 0 {
					progress(float64(us) / 1e6)
				}
			}
		}
	}
	err := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if lines := strings.Split(msg, "\n"); len(lines) > 4 {
			msg = strings.Join(lines[len(lines)-4:], "\n")
		}
		return fmt.Errorf("ffmpeg: %s", msg)
	}
	return nil
}

// encode runs args (an encode) with each H.264 encoder in turn until one
// works: a system encoder can be listed and still fail (no such hardware).
// argsFor builds the arguments for an encoder.
func (f *FFmpeg) encode(ctx context.Context, dir string, argsFor func(enc string) []string, out string, progress func(float64)) error {
	encs := f.h264()
	if len(encs) == 0 {
		return errors.New("this ffmpeg has no H.264 encoder: install one with x264 or OpenH264 (on a Mac, `brew install ffmpeg`)")
	}
	var err error
	for _, enc := range encs {
		os.Remove(out)
		if err = f.run(ctx, dir, argsFor(enc), progress); err == nil {
			f.mu.Lock()
			f.encoder = enc
			f.mu.Unlock()
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
	}
	return err
}

type capped struct {
	w io.Writer
	n int
}

func (c *capped) Write(p []byte) (int, error) {
	if c.n > 0 {
		k := min(len(p), c.n)
		c.w.Write(p[:k])
		c.n -= k
	}
	return len(p), nil
}

// sameFile reports whether a and b are the same file (so an output is never
// an input).
func sameFile(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	if err1 == nil && err2 == nil {
		return os.SameFile(sa, sb)
	}
	ca, _ := filepath.Abs(a)
	cb, _ := filepath.Abs(b)
	return ca == cb
}

// Exts are the videos Vicent opens.
var Exts = []string{".mp4", ".mov", ".m4v", ".mkv", ".webm", ".avi", ".mts", ".m2ts", ".3gp", ".mxf"}

// IsVideo reports whether a file name is a video's.
func IsVideo(name string) bool {
	return slices.Contains(Exts, strings.ToLower(filepath.Ext(name)))
}
