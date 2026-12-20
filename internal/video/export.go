package video

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// CropRect is the part of a w×h picture a frame keeps: its size and where
// it starts (all even, so any encoder takes them).
func CropRect(w, h int, f Frame) (cw, ch, x, y int) {
	a, ok := Aspects[f.Aspect]
	if !ok {
		return w, h, 0, 0
	}
	even := func(v float64) int { return max(2, int(v/2)*2) }
	ratio := float64(a[0]) / float64(a[1])
	if float64(w)/float64(h) > ratio {
		ch, cw = even(float64(h)), even(float64(h)*ratio)
	} else {
		cw, ch = even(float64(w)), even(float64(w)/ratio)
	}
	cw, ch = min(cw, w-w%2), min(ch, h-h%2)
	place := func(center float64, size, whole int) int {
		v := int(math.Round(center*float64(whole) - float64(size)/2))
		return max(0, min(whole-size, v)) / 2 * 2
	}
	return cw, ch, place(f.X, cw, w), place(f.Y, ch, h)
}

// Sizes are the export sizes offered: the short side, 0 for the original's.
var Sizes = []int{0, 2160, 1080, 720}

// OutSize is the exported picture's size: the frame's crop, its short side
// brought down to short (never up), both even.
func OutSize(cw, ch, short int) (int, int) {
	k := 1.0
	if s := min(cw, ch); short > 0 && s > short {
		k = float64(short) / float64(s)
	}
	even := func(v float64) int { return max(2, int(math.Round(v/2))*2) }
	return even(float64(cw) * k), even(float64(ch) * k)
}

// fade is the fade at each side of a cut, so a cut does not click.
const fade = 0.012

// graph is the export's filter graph: the kept stretches joined, cropped,
// scaled, the look's LUT (look.cube, when look), the captions over it
// (input 1, when captions). It ends in [v] and, with audio, [a].
func graph(in Info, e Edit, outW, outH int, look, captions bool) string {
	var g []string
	keep := Kept(e.Cuts, in.Duration)
	n := len(keep)
	whole := n == 1 && keep[0].Start <= 0.0005 && keep[0].End >= in.Duration-0.0005
	video := "[0:v]"
	audio := "[0:a]"
	if !whole {
		vs, as := make([]string, n), make([]string, n)
		for i := range keep {
			vs[i], as[i] = fmt.Sprintf("[s%d]", i), fmt.Sprintf("[t%d]", i)
		}
		if n > 1 {
			g = append(g, "[0:v]split="+fmt.Sprint(n)+strings.Join(vs, ""))
			if in.Audio {
				g = append(g, "[0:a]asplit="+fmt.Sprint(n)+strings.Join(as, ""))
			}
		} else {
			vs[0], as[0] = "[0:v]", "[0:a]"
		}
		var joined strings.Builder
		for i, k := range keep {
			g = append(g, fmt.Sprintf("%strim=start=%.3f:end=%.3f,setpts=PTS-STARTPTS[v%d]", vs[i], k.Start, k.End, i))
			fmt.Fprintf(&joined, "[v%d]", i)
			if in.Audio {
				d := fade
				if k.Len() < 4*fade {
					d = k.Len() / 4
				}
				g = append(g, fmt.Sprintf("%satrim=start=%.3f:end=%.3f,asetpts=PTS-STARTPTS,afade=t=in:d=%.3f,afade=t=out:st=%.3f:d=%.3f[a%d]",
					as[i], k.Start, k.End, d, k.Len()-d, d, i))
				fmt.Fprintf(&joined, "[a%d]", i)
			}
		}
		if in.Audio {
			g = append(g, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[cv][ca]", joined.String(), n))
			audio = "[ca]"
		} else {
			g = append(g, fmt.Sprintf("%sconcat=n=%d:v=1:a=0[cv]", joined.String(), n))
		}
		video = "[cv]"
	}
	cw, ch, x, y := CropRect(in.Width, in.Height, e.Frame)
	chain := []string{}
	if cw != in.Width || ch != in.Height {
		chain = append(chain, fmt.Sprintf("crop=%d:%d:%d:%d", cw, ch, x, y))
	}
	chain = append(chain, fmt.Sprintf("scale=%d:%d:flags=lanczos", outW, outH), "setsar=1")
	if look {
		chain = append(chain, "lut3d=file=look.cube:interp=tetrahedral")
	}
	if captions {
		g = append(g, video+strings.Join(chain, ",")+"[base]")
		g = append(g, "[1:v]format=rgba[cap]", "[base][cap]overlay=0:0:eof_action=pass:format=auto,format=yuv420p[v]")
	} else {
		g = append(g, video+strings.Join(append(chain, "format=yuv420p"), ",")+"[v]")
	}
	if in.Audio {
		g = append(g, audio+"aresample=48000[a]")
	}
	return strings.Join(g, ";\n")
}

// ExportOptions are an export's choices.
type ExportOptions struct {
	// Short is the short side, 0 for the original's.
	Short int
	// Cube is the look as a .cube file, nil for none.
	Cube []byte
}

// Export renders the edit from the original src into dst, a new file the
// caller made empty for it (so its name is taken). The work goes in a
// temporary file next to it, moved over dst at the end.
func (f *FFmpeg) Export(ctx context.Context, src string, in Info, e Edit, dst string, o ExportOptions, progress func(float64)) error {
	if sameFile(src, dst) {
		return errors.New("an export never writes over its video")
	}
	work, err := os.MkdirTemp("", "vicent-export-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	cw, ch, _, _ := CropRect(in.Width, in.Height, e.Frame)
	w, h := OutSize(cw, ch, o.Short)
	if o.Cube != nil {
		if err := os.WriteFile(filepath.Join(work, "look.cube"), o.Cube, 0o600); err != nil {
			return err
		}
	}
	shown := ShownCaptions(e)
	if len(shown) > 0 {
		if err := writeCaptions(work, shown, w, h); err != nil {
			return err
		}
	}
	tmp := filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+".part")
	defer os.Remove(tmp)
	total := e.Length(in.Duration)
	gr := graph(in, e, w, h, o.Cube != nil, len(shown) > 0)
	args := func(enc string) []string {
		a := []string{"-i", src}
		if len(shown) > 0 {
			a = append(a, "-f", "concat", "-safe", "1", "-i", "captions.ffconcat")
		}
		a = append(a, "-filter_complex", gr, "-map", "[v]")
		if in.Audio {
			a = append(a, "-map", "[a]", "-c:a", "aac", "-b:a", "192k")
		}
		a = append(a, encodeArgs(enc, forExport, w, h)...)
		a = append(a, "-pix_fmt", "yuv420p", "-movflags", "+faststart", "-map_metadata", "0", "-map_chapters", "-1",
			"-t", fmt.Sprintf("%.3f", total), "-f", "mp4", "-y", tmp)
		return a
	}
	err = f.encode(ctx, work, args, tmp, func(sec float64) {
		if progress != nil && total > 0 {
			progress(math.Min(1, sec/total))
		}
	})
	if err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
