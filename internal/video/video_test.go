package video

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/photo"
	"github.com/saltbe-dev/vicent/internal/presets"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestClean(t *testing.T) {
	e := Edit{
		Cuts: []Range{{5, 6}, {1, 2}, {1.5, 3}, {9, 12}, {7, 7.01}, {math.NaN(), 1}},
		Captions: []Caption{
			{ID: "b", Start: 4, End: 5, Text: "  second   line "},
			{ID: "../x", Start: 1, End: 2, Text: "first"},
			{ID: "b", Start: 6, End: 7, Text: "same id"},
			{Start: 2, End: 3, Text: "   "},
		},
		Look:  presets.Recipe{Adjust: presets.Adjust{Exposure: 0.5, Clarity: 40, Grain: 20}},
		Frame: Frame{Aspect: "21:9", X: 2},
	}
	c, err := e.Clean(10)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Range{{1, 3}, {5, 6}, {9, 10}}; !equalRanges(c.Cuts, want) {
		t.Errorf("cuts %v, want %v", c.Cuts, want)
	}
	if len(c.Captions) != 3 || c.Captions[0].Text != "first" || c.Captions[1].Text != "second line" || c.Captions[0].ID == "../x" || c.Captions[1].ID == c.Captions[2].ID {
		t.Errorf("captions %+v", c.Captions)
	}
	if c.Look.Adjust.Exposure != 0.5 || c.Look.Adjust.Clarity != 0 || c.Look.Adjust.Grain != 0 || c.Look.Amount != 100 {
		t.Errorf("look %+v: a video's look is color only", c.Look)
	}
	if c.Frame != (Frame{X: 0.5, Y: 0.5}) {
		t.Errorf("frame %+v", c.Frame)
	}
	if _, err := (Edit{Cuts: []Range{{0, 10}}}).Clean(10); err == nil {
		t.Error("cutting everything")
	}
	if got := Kept(c.Cuts, 10); !equalRanges(got, []Range{{0, 1}, {3, 5}, {6, 9}}) {
		t.Errorf("kept %v", got)
	}
	if c.Length(10) != 6 {
		t.Errorf("length %v", c.Length(10))
	}
	for _, tc := range []struct {
		in, out float64
		kept    bool
	}{{0.5, 0.5, true}, {1.5, 1, false}, {4, 2, true}, {7, 4, true}, {9.5, 6, false}} {
		if o, k := OutTime(c.Cuts, tc.in); !near(o, tc.out, 1e-9) || k != tc.kept {
			t.Errorf("OutTime(%v) = %v %v", tc.in, o, k)
		}
	}
}

func equalRanges(a, b []Range) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !near(a[i].Start, b[i].Start, 1e-9) || !near(a[i].End, b[i].End, 1e-9) {
			return false
		}
	}
	return true
}

func TestShownCaptions(t *testing.T) {
	e := Edit{Cuts: []Range{{2, 4}}, Captions: []Caption{
		{ID: "a", Start: 0.5, End: 3, Text: "over the cut"},
		{ID: "b", Start: 2.2, End: 3.8, Text: "all cut"},
		{ID: "c", Start: 4.5, End: 6, Text: "after"},
		{ID: "d", Start: 5.5, End: 7, Text: "overlaps"},
	}}
	got := ShownCaptions(e)
	if len(got) != 3 || !near(got[0].Start, 0.5, 1e-9) || !near(got[0].End, 2, 1e-9) || !near(got[1].Start, 2.5, 1e-9) || !near(got[1].End, 3.5, 1e-9) || got[2].Text != "overlaps" {
		t.Errorf("%+v", got)
	}
}

func TestSilences(t *testing.T) {
	loud, quiet := LevelByte(-12), LevelByte(-70)
	var lv []byte
	add := func(b byte, sec float64) {
		for range int(math.Round(sec / LevelStep)) {
			lv = append(lv, b)
		}
	}
	add(quiet, 0.3) // at the start, shorter than min: kept
	add(loud, 1)
	add(quiet, 1.2)
	add(loud, 1)
	add(quiet, 0.4) // too short
	add(loud, 1)
	add(quiet, 0.8) // at the end
	got := Silences(lv, -40, 0.5, 0.1)
	want := []Range{{1.4, 2.4}, {5, 5.7}}
	if !equalRanges(got, want) {
		t.Errorf("silences %v, want %v", got, want)
	}
	if d := DB(LevelByte(-30)); !near(d, -30, 0.2) {
		t.Errorf("level round trip %v", d)
	}
}

func TestChangeAndLabel(t *testing.T) {
	name := func(string) string { return "Warm" }
	a := Blank()
	b, _ := a.Apply(Change{Cut: []Range{{1, 2}}}).Clean(10)
	if l := Label(a, b, name); l != "Cut 0:01.0–0:02.0" {
		t.Error(l)
	}
	c, _ := b.Apply(Change{Cut: []Range{{4, 5}, {6, 7}}, AddCaptions: []Caption{{Start: 0, End: 1, Text: "Hello there"}}}).Clean(10)
	if l := Label(b, c, name); l != "Cut 2 stretches, Caption “Hello there”" {
		t.Error(l)
	}
	d, _ := c.Apply(Change{Restore: []Range{{4.5, 6.5}}, RemoveCaptions: []string{c.Captions[0].ID}}).Clean(10)
	if !equalRanges(d.Cuts, []Range{{1, 2}, {4, 4.5}, {6.5, 7}}) || len(d.Captions) != 0 {
		t.Errorf("%+v", d)
	}
	if l := Label(c, d, name); l != "Restored 2 stretches, Removed a caption" {
		t.Error(l)
	}
	look := presets.Recipe{Preset: "p", Amount: 70}
	e, _ := d.Apply(Change{Look: &look, Frame: &Frame{Aspect: "9:16", X: 0.3, Y: 0.5}}).Clean(10)
	if l := Label(d, e, name); l != "Preset: Warm, Frame 9:16" {
		t.Error(l)
	}
	var h History = newHistory()
	h.push(b, "one")
	h.push(b, "same")
	h.push(c, "two")
	h.Pos = 1
	h.push(e, "three")
	if len(h.States) != 3 || h.States[2].Label != "three" {
		t.Errorf("history %+v", h.States)
	}
}

func TestCrop(t *testing.T) {
	cases := []struct {
		w, h   int
		f      Frame
		cw, ch int
		x, y   int
	}{
		{1920, 1080, Frame{}, 1920, 1080, 0, 0},
		{1920, 1080, Frame{Aspect: "9:16", X: 0.5, Y: 0.5}, 606, 1080, 656, 0},
		{1920, 1080, Frame{Aspect: "9:16", X: 0, Y: 0.5}, 606, 1080, 0, 0},
		{1920, 1080, Frame{Aspect: "9:16", X: 1, Y: 0.5}, 606, 1080, 1314, 0},
		{1080, 1920, Frame{Aspect: "1:1", X: 0.5, Y: 0.2}, 1080, 1080, 0, 0},
		{1080, 1920, Frame{Aspect: "16:9", X: 0.5, Y: 0.5}, 1080, 606, 0, 656},
	}
	for _, c := range cases {
		cw, ch, x, y := CropRect(c.w, c.h, c.f)
		if cw != c.cw || ch != c.ch || x != c.x || y != c.y {
			t.Errorf("%dx%d %+v: %d %d %d %d", c.w, c.h, c.f, cw, ch, x, y)
		}
	}
	if w, h := OutSize(3840, 2160, 1080); w != 1920 || h != 1080 {
		t.Error(w, h)
	}
	if w, h := OutSize(606, 1080, 1080); w != 606 || h != 1080 {
		t.Error("never up", w, h)
	}
	if w, h := proxySize(3840, 2160); w != 960 || h != 540 {
		t.Error(w, h)
	}
	if w, h := proxySize(1080, 1920); w != 540 || h != 960 {
		t.Error(w, h)
	}
}

func TestGraph(t *testing.T) {
	in := Info{Duration: 10, Width: 1920, Height: 1080, FPS: 30, Audio: true}
	g := graph(in, Blank(), 1920, 1080, false, false)
	if strings.Contains(g, "trim") || strings.Contains(g, "crop") || !strings.HasSuffix(g, "[0:a]aresample=48000[a]") {
		t.Errorf("nothing to do:\n%s", g)
	}
	e, _ := Edit{Cuts: []Range{{2, 3}, {5, 6}}, Frame: Frame{Aspect: "1:1", X: 0.5, Y: 0.5}, Look: presets.Recipe{Amount: 100}}.Clean(10)
	g = graph(in, e, 1080, 1080, true, true)
	for _, want := range []string{
		"[0:v]split=3[s0][s1][s2]", "[0:a]asplit=3[t0][t1][t2]",
		"[s1]trim=start=3.000:end=5.000,setpts=PTS-STARTPTS[v1]",
		"[t2]atrim=start=6.000:end=10.000,asetpts=PTS-STARTPTS,afade=t=in:d=0.012,afade=t=out:st=3.988:d=0.012[a2]",
		"[v0][a0][v1][a1][v2][a2]concat=n=3:v=1:a=1[cv][ca]",
		"[cv]crop=1080:1080:420:0,scale=1080:1080:flags=lanczos,setsar=1,lut3d=file=look.cube:interp=tetrahedral[base]",
		"[base][cap]overlay=0:0:eof_action=pass:format=auto,format=yuv420p[v]",
		"[ca]aresample=48000[a]",
	} {
		if !strings.Contains(g, want) {
			t.Errorf("no %q in\n%s", want, g)
		}
	}
	in.Audio = false
	g = graph(in, e, 1080, 1080, false, false)
	if strings.Contains(g, "[0:a]") || !strings.Contains(g, "concat=n=3:v=1:a=0[cv]") {
		t.Errorf("no sound:\n%s", g)
	}
}

func TestRenderCaption(t *testing.T) {
	img, err := RenderCaption("A caption long enough to wrap onto a second line in a narrow picture", 360, 640)
	if err != nil {
		t.Fatal(err)
	}
	box := 0
	white := 0
	top, bottom := 640, 0
	for y := range 640 {
		for x := range 360 {
			c := img.RGBAAt(x, y)
			if c.A > 0 {
				box++
				top, bottom = min(top, y), max(bottom, y)
			}
			if c.R > 200 && c.A > 200 {
				white++
			}
		}
	}
	size := 360 * CaptionSize
	lines := float64(bottom-top) / (size * CaptionLine)
	if box == 0 || white == 0 || lines < 1.5 || lines > 3.5 || float64(bottom) > 640*(1-CaptionBottom)+1 {
		t.Errorf("box %d px, white %d, rows %d–%d (%.1f lines)", box, white, top, bottom, lines)
	}
	if img.RGBAAt(5, 5).A != 0 {
		t.Error("the rest is not clear")
	}
}

// ff is the test's ffmpeg: VICENT_FFMPEG, or ffmpeg on the PATH.
func ff(t *testing.T) *FFmpeg {
	f, err := Find()
	if err != nil {
		t.Skip("no ffmpeg: set VICENT_FFMPEG")
	}
	return f
}

// clip makes a 6 s test video, 640×360 at 30 fps: a tone, quiet from 2 s
// to 3.5 s.
func clip(t *testing.T, f *FFmpeg, dir string) string {
	p := filepath.Join(dir, "clip.mp4")
	cmd := exec.Command(f.Bin, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=6",
		"-f", "lavfi", "-i", "sine=f=440:d=6,volume='if(between(t,2,3.5),0,0.5)':eval=frame",
		"-c:v", f.h264()[0], "-g", "300", "-c:a", "aac", "-shortest", p)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return p
}

func sum(t *testing.T, p string) [32]byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func TestPipeline(t *testing.T) {
	f := ff(t)
	t.Logf("ffmpeg %s, encoder %s", f.Version, f.Encoder())
	dir := t.TempDir()
	src := clip(t, f, dir)
	before := sum(t, src)

	s, err := Open(filepath.Join(dir, "videos"), f)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	v, err := s.Add(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	if !near(v.Info.Duration, 6, 0.1) || v.Info.Width != 640 || !v.Info.Audio {
		t.Fatalf("probe %+v", v.Info)
	}
	if again, _ := s.Add(ctx, src); again.ID != v.ID {
		t.Error("the same file twice")
	}
	deadline := time.Now().Add(2 * time.Minute)
	for v.State == "preparing" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		v, _ = s.Get(v.ID)
	}
	if v.State != "ready" {
		t.Fatalf("state %s: %s", v.State, v.Error)
	}

	// The proxy: a keyframe at least every half second.
	out, err := exec.Command(f.ProbeBin, "-v", "error", "-select_streams", "v:0", "-skip_frame", "nokey",
		"-show_entries", "frame=pts_time", "-of", "csv=p=0", s.ProxyPath(v.ID)).Output()
	if err != nil {
		t.Fatal(err)
	}
	var keys []float64
	for _, l := range strings.Fields(string(out)) {
		if k, err := strconv.ParseFloat(strings.Trim(l, ","), 64); err == nil {
			keys = append(keys, k)
		}
	}
	if len(keys) < 11 {
		t.Errorf("keyframes at %v", keys)
	}
	for i := 1; i < len(keys); i++ {
		if keys[i]-keys[i-1] > KeyEvery+0.04 {
			t.Errorf("keyframes %v apart at %v", keys[i]-keys[i-1], keys[i])
		}
	}
	// The filmstrip: every picture there (the test video has no black).
	sf, err := os.Open(s.StripPath(v.ID))
	if err != nil || v.Strip.Count != 3 {
		t.Fatalf("strip %+v %v", v.Strip, err)
	}
	strip, err := jpeg.Decode(sf)
	sf.Close()
	if err != nil || strip.Bounds().Dx() != 3*v.Strip.W {
		t.Fatalf("strip %v", err)
	}
	for i := range 3 {
		r, g, b, _ := strip.At(i*v.Strip.W+v.Strip.W/2, v.Strip.H/2).RGBA()
		if r+g+b < 0x3000 {
			t.Errorf("strip picture %d is black", i)
		}
	}

	// The quiet stretch, found from the levels.
	lv, err := s.Levels(v.ID)
	if err != nil || !near(float64(len(lv))*LevelStep, 6, 0.1) {
		t.Fatalf("levels: %d, %v", len(lv), err)
	}
	quiet := Silences(lv, -40, 0.5, 0.05)
	if len(quiet) != 1 || !near(quiet[0].Start, 2.05, 0.06) || !near(quiet[0].End, 3.45, 0.06) {
		t.Fatalf("silences %v", quiet)
	}

	// Edits: cut the quiet, a caption, a look, a tall frame.
	h, err := s.Do(v.ID, Change{Cut: quiet, AddCaptions: []Caption{{Start: 0.5, End: 1.5, Text: "Hello"}}}, "", nil)
	if err != nil || len(h.States) != 2 || h.States[1].Label != "Cut "+Clock(quiet[0].Start)+"–"+Clock(quiet[0].End)+", Caption “Hello”" {
		t.Fatalf("%+v %v", h.States, err)
	}
	h, _ = s.Do(v.ID, Change{Frame: &Frame{Aspect: "9:16", X: 0.5, Y: 0.5}}, "", nil)
	h, _ = s.Goto(v.ID, 1)
	if h.Current().Frame.Aspect != "" {
		t.Error("undo")
	}
	h, _ = s.Goto(v.ID, 2)
	e := h.Current()

	// A look that drops the blue: its LUT.
	lut := &photo.LUT{Size: 2, Is3D: true, Max: [3]float32{1, 1, 1}}
	for b := range 2 {
		for g := range 2 {
			for r := range 2 {
				lut.Data = append(lut.Data, float32(r), float32(g), float32(b)*0)
			}
		}
	}
	if _, err := s.Source(v.ID); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	os.Mkdir(outDir, 0o755)
	dst := filepath.Join(outDir, "clip edited.mp4")
	os.WriteFile(dst, nil, 0o644)
	var last float64
	if err := f.Export(ctx, src, v.Info, e, dst, ExportOptions{Cube: lut.Cube()}, func(p float64) { last = p }); err != nil {
		t.Fatal(err)
	}
	got, err := f.Probe(ctx, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !near(got.Duration, 6-1.4, 0.12) || got.Width != 202 || got.Height != 360 || !got.Audio || last < 0.9 {
		t.Errorf("export %+v, progress %v", got, last)
	}
	if sum(t, src) != before {
		t.Error("the original changed")
	}
	if ents, _ := os.ReadDir(outDir); len(ents) != 1 {
		t.Errorf("left behind: %v", ents)
	}
	// The caption shows at 1 s, not at 3 s; the look took the blue out.
	at := func(sec float64) *image.NRGBA {
		img, err := f.Still(ctx, dst, sec)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	whiteIn := func(img *image.NRGBA) int {
		w, h := img.Rect.Dx(), img.Rect.Dy()
		n := 0
		// White is only the caption's: the look took the blue out of the rest.
		for y := h / 2; y < h; y++ {
			for x := range w {
				if c := img.NRGBAAt(x, y); c.R > 200 && c.G > 200 && c.B > 200 {
					n++
				}
			}
		}
		return n
	}
	with, without := at(1), at(3)
	if whiteIn(with) == 0 || whiteIn(without) != 0 {
		t.Errorf("caption rows: %d at 1 s, %d at 3 s", whiteIn(with), whiteIn(without))
	}
	// Mean blue (edges keep some, from the video's halved color).
	blue, n := 0, 0
	for i := 2; i < len(without.Pix); i += 4 {
		blue += int(without.Pix[i])
		n++
	}
	if blue/n > 12 {
		t.Errorf("blue %d on average: the look did not apply", blue/n)
	}

	// The original moved: no export from something else.
	os.Rename(src, src+".moved")
	if _, err := s.Source(v.ID); err != ErrChanged {
		t.Errorf("moved: %v", err)
	}
	if err := s.Remove(v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src + ".moved"); err != nil {
		t.Error("removing a video took its file")
	}
}

// Where a caption's box is in a picture: its first and last row, and how
// tall its letters are (rows with white in them).
func captionRows(img *image.RGBA) (top, bottom, white int) {
	b := img.Bounds()
	top, bottom = -1, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		box, w := false, false
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.A > 0 {
				box = true
			}
			if c.A == 255 && c.R == 255 {
				w = true
			}
		}
		if box {
			if top < 0 {
				top = y
			}
			bottom = y
		}
		if w {
			white++
		}
	}
	return
}

func TestCaptionPositionAndTitle(t *testing.T) {
	const w, h = 640, 360
	at := func(pos, style string) (int, int, int) {
		img, err := RenderCaptionAt("Hello", pos, style, w, h)
		if err != nil {
			t.Fatal(err)
		}
		return captionRows(img)
	}
	bt, bb, bw := at("", "")
	tt, tb, _ := at(PosTop, "")
	mt, mb, _ := at(PosMiddle, "")
	if float64(bb) > h*(1-CaptionBottom)+1 || bt < h/2 {
		t.Errorf("bottom caption at rows %d–%d", bt, bb)
	}
	if float64(tt) < h*CaptionBottom-1 || tb > h/2 {
		t.Errorf("top caption at rows %d–%d", tt, tb)
	}
	if mid := (mt + mb) / 2; mid < h/2-2 || mid > h/2+2 {
		t.Errorf("middle caption at rows %d–%d", mt, mb)
	}
	// The top and the bottom are as far from their edges.
	if d := tt - (h - 1 - bb); d < -2 || d > 2 {
		t.Errorf("top is %d rows from its edge, bottom %d", tt, h-1-bb)
	}
	_, _, titleW := at(PosMiddle, StyleTitle)
	if float64(titleW) < float64(bw)*1.5 {
		t.Errorf("a title's letters are %d rows tall, a caption's %d", titleW, bw)
	}
	// What an edit keeps: known places and styles, the usual ones as "".
	e, err := Edit{Captions: []Caption{
		{Start: 0, End: 1, Text: "a", Position: "Top", Style: "TITLE"},
		{Start: 1, End: 2, Text: "b", Position: "bottom", Style: "caption"},
		{Start: 2, End: 3, Text: "c", Position: "center", Style: "<b>"},
	}}.Clean(10)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%s/%s %s/%s %s/%s", e.Captions[0].Position, e.Captions[0].Style, e.Captions[1].Position, e.Captions[1].Style, e.Captions[2].Position, e.Captions[2].Style)
	if got != "top/title / middle/" {
		t.Errorf("cleaned: %q", got)
	}
	if s := ShownCaptions(e); len(s) != 3 || s[0].Position != PosTop || s[0].Style != StyleTitle {
		t.Errorf("shown: %+v", s)
	}
}
