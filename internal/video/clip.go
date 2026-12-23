package video

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
)

// MaxGIFWidth is the widest GIF Vicent makes: wider ones grow heavy fast.
const MaxGIFWidth = 960

// Clip joins the pictures dir/f00001.png, f00002.png… (fps a second, all
// of one size, w×h) into out: an MP4 (H.264, plays everywhere) or, for gif, a
// GIF that loops, with its own palette.
func (f *FFmpeg) Clip(ctx context.Context, dir string, fps, w, h int, gif bool, out string) error {
	if f == nil {
		return ErrNoFFmpeg
	}
	if fps < 1 || fps > 60 {
		return errors.New("fps must be 1 to 60")
	}
	in := []string{"-y", "-framerate", strconv.Itoa(fps), "-start_number", "1", "-i", filepath.Join(dir, "f%05d.png")}
	if gif {
		// One palette for the whole clip; the diff mode keeps it for what
		// moves.
		vf := "scale='min(iw," + strconv.Itoa(MaxGIFWidth) + ")':-2:flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle"
		return f.run(ctx, dir, append(in, "-vf", vf, "-loop", "0", "-f", "gif", out), nil)
	}
	return f.encode(ctx, dir, func(enc string) []string {
		args := append(append([]string{}, in...), "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2,format=yuv420p")
		args = append(args, encodeArgs(enc, forExport, w, h)...)
		return append(args, "-movflags", "+faststart", "-an", "-f", "mp4", out)
	}, out, nil)
}
