package video

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/saltbe-dev/vicent/internal/clienv"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// ProxyShort is a proxy's short side: 540p, small enough to play and seek
// at once, big enough to judge a cut and a color.
const ProxyShort = 540

// KeyEvery is the proxy's keyframe interval in seconds: a seek (skipping a
// cut while it plays) lands within it without decoding much.
const KeyEvery = 0.5

// proxySize is the proxy's size for a video of w×h: the short side 540
// (never bigger than the video), both even.
func proxySize(w, h int) (int, int) {
	short := min(w, h)
	k := 1.0
	if short > ProxyShort {
		k = float64(ProxyShort) / float64(short)
	}
	even := func(v float64) int { return max(2, int(math.Round(v/2))*2) }
	return even(float64(w) * k), even(float64(h) * k)
}

// Proxy writes the video at src as a proxy at dst (a new file Vicent owns):
// H.264 with a keyframe every half second, AAC audio, and its index at the
// front so it plays at once.
func (f *FFmpeg) Proxy(ctx context.Context, src, dst string, in Info, progress func(float64)) error {
	if sameFile(src, dst) {
		return errors.New("the proxy cannot be the video itself")
	}
	w, h := proxySize(in.Width, in.Height)
	tmp := dst + ".part.mp4"
	defer os.Remove(tmp)
	args := func(enc string) []string {
		a := []string{"-i", src, "-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn",
			"-vf", fmt.Sprintf("scale=%d:%d:flags=bicubic,format=yuv420p", w, h)}
		a = append(a, encodeArgs(enc, forProxy, w, h)...)
		a = append(a,
			"-g", strconv.Itoa(max(1, int(in.FPS*KeyEvery+0.5))),
			"-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%g)", KeyEvery),
			"-c:a", "aac", "-b:a", "128k", "-ac", "2", "-ar", "48000",
			"-movflags", "+faststart", "-f", "mp4", "-y", tmp)
		return a
	}
	err := f.encode(ctx, "", args, tmp, func(sec float64) {
		if progress != nil && in.Duration > 0 {
			progress(math.Min(1, sec/in.Duration))
		}
	})
	if err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// Strip is a filmstrip: Count pictures of W×H side by side, evenly over the
// video, for the timeline.
type Strip struct {
	Count int `json:"count"`
	W     int `json:"w"`
	H     int `json:"h"`
}

// StripHeight is a filmstrip picture's height.
const StripHeight = 72

// MakeStrip writes a filmstrip of the proxy as a JPEG at dst.
func (f *FFmpeg) MakeStrip(ctx context.Context, proxy, dst string, in Info) (Strip, error) {
	n := int(math.Max(1, math.Min(60, math.Ceil(in.Duration/2))))
	pw, ph := proxySize(in.Width, in.Height)
	w := max(2, int(math.Round(float64(pw)*StripHeight/float64(ph)/2))*2)
	s := Strip{Count: n, W: w, H: StripHeight}
	tmp := dst + ".part.jpg"
	defer os.Remove(tmp)
	// A picture every duration/n seconds, the first half a step in: the
	// first frame at or after each step (the fps filter rounds, and can
	// leave the last tile black).
	step := in.Duration / float64(n)
	vf := fmt.Sprintf(`select='gte(t\,%g)*(isnan(prev_selected_t)+gte(t-prev_selected_t\,%g))',scale=%d:%d,tile=%dx1`, step/2, step*0.98, w, StripHeight, n)
	err := f.run(ctx, "", []string{"-i", proxy, "-an", "-vf", vf, "-frames:v", "1", "-q:v", "4", "-f", "image2", "-update", "1", "-y", tmp}, nil)
	if err != nil {
		return s, err
	}
	return s, os.Rename(tmp, dst)
}

// LevelStep is the audio levels' step: a level each 10 ms.
const LevelStep = 0.01

// Floor is the quietest level kept, in dBFS.
const Floor = -96.0

// Levels reads the audio's loudness, a level per 10 ms, each a byte:
// 0 is Floor dBFS (or quieter), 255 is 0 dBFS.
func (f *FFmpeg) Levels(ctx context.Context, src string) ([]byte, error) {
	const rate = 8000
	cmd := exec.CommandContext(ctx, f.Bin, "-nostdin", "-hide_banner", "-loglevel", "error",
		"-i", src, "-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(rate), "-f", "s16le", "-acodec", "pcm_s16le", "-")
	cmd.Env = clienv.Base()
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	levels := levelsOf(out, rate)
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("reading the sound: %v", err)
	}
	return levels, nil
}

func levelsOf(r io.Reader, rate int) []byte {
	per := int(float64(rate) * LevelStep)
	buf := make([]byte, per*2)
	var levels []byte
	for {
		n, err := io.ReadFull(r, buf)
		if n >= 2 {
			sum := 0.0
			k := n / 2
			for i := range k {
				v := float64(int16(binary.LittleEndian.Uint16(buf[i*2:]))) / 32768
				sum += v * v
			}
			levels = append(levels, LevelByte(10*math.Log10(sum/float64(k)+1e-12)))
		}
		if err != nil {
			break
		}
	}
	return levels
}

// LevelByte is a level in dBFS as a byte; DB is the way back.
func LevelByte(db float64) byte {
	return byte(math.Round(math.Max(0, math.Min(255, (db-Floor)/-Floor*255))))
}

// DB is a level byte's dBFS.
func DB(b byte) float64 { return Floor + float64(b)/255*-Floor }

// Still is the proxy's picture at t seconds.
func (f *FFmpeg) Still(ctx context.Context, proxy string, t float64) (*image.NRGBA, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.Bin, "-nostdin", "-hide_banner", "-loglevel", "error",
		"-ss", strconv.FormatFloat(math.Max(0, t), 'f', 3, 64), "-i", proxy, "-frames:v", "1", "-an",
		"-f", "image2pipe", "-c:v", "png", "-pix_fmt", "rgba", "-")
	cmd.Env = clienv.Base()
	var stderr bytes.Buffer
	cmd.Stderr = &capped{w: &stderr, n: 4 << 10}
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return nil, fmt.Errorf("no picture at %.2f s", t)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		return nil, err
	}
	if n, ok := img.(*image.NRGBA); ok {
		return n, nil
	}
	b := img.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			n.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return n, nil
}

// fileKey names a file's content as it is now: its size and time. A video
// changed or replaced since Vicent read it no longer matches.
func fileKey(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("not a file")
	}
	return fmt.Sprintf("%d-%d", st.Size(), st.ModTime().UnixNano()), nil
}
