package api

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/saltbe-dev/vicent/internal/events"
	"github.com/saltbe-dev/vicent/internal/video"
)

// The honest notice about video: what this machine can do, measured once
// (internal/video/machine.go), and what that means for the person's own
// video, in plain words, with the reason. A notice, never a block.

var measuring sync.Mutex

func (vs *Videos) machineFile() string { return filepath.Join(vs.Store.Dir, "machine.json") }

// machine is the measurement, or nil while it is being made (it starts it).
func (s *Server) machine(vs *Videos) *video.Machine {
	ff := vs.Store.FF
	if ff == nil {
		return nil
	}
	if m, ok := ff.LoadMachine(vs.machineFile()); ok {
		return &m
	}
	if measuring.TryLock() {
		go func() {
			defer measuring.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if _, err := ff.Measure(ctx, vs.machineFile()); err == nil {
				s.Hub.Publish(eventMachine)
			}
		}()
	}
	return nil
}

var eventMachine = events.Event{Type: "video.machine"}

// lengthWords is a video's length: "45 s", "10 min", "1 h 5 min".
func lengthWords(sec float64) string {
	d := time.Duration(sec * float64(time.Second)).Round(time.Second)
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + " s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Round(time.Minute).Minutes())) + " min"
	}
	h, m := int(d.Hours()), int(d.Round(time.Minute).Minutes())%60
	if m == 0 {
		return strconv.Itoa(h) + " h"
	}
	return strconv.Itoa(h) + " h " + strconv.Itoa(m) + " min"
}

// where is this machine, in the person's words.
func (s *Server) where() string {
	if s.Embed != nil {
		return "This server"
	}
	return "This computer"
}

type sizeEstimate struct {
	Short   int     `json:"short"`
	Seconds float64 `json:"seconds"`
	Words   string  `json:"words"`
}

// videoEstimate: how long exporting this video at ?short= takes here, and
// what to say about it ("notice" is empty when there is nothing to say).
func (s *Server) videoEstimate(w http.ResponseWriter, r *http.Request) {
	vs := s.videos(w)
	if vs == nil {
		return
	}
	id := r.PathValue("id")
	v, err := vs.Store.Get(id)
	if err != nil {
		videoErr(w, err)
		return
	}
	short, _ := strconv.Atoi(r.URL.Query().Get("short"))
	if !validShort(short) {
		short = 0
	}
	m := s.machine(vs)
	if m == nil || m.FPS1080 <= 0 {
		writeJSON(w, http.StatusOK, map[string]any{"measuring": m == nil})
		return
	}
	length := v.Info.Duration
	if h, err := vs.Store.Edit(id); err == nil {
		length = h.Current().Length(v.Info.Duration)
	}
	at := func(short int) (int, int, time.Duration) {
		cw, ch, _, _ := video.CropRect(v.Info.Width, v.Info.Height, video.Edit{}.Frame)
		if h, err := vs.Store.Edit(id); err == nil {
			cw, ch, _, _ = video.CropRect(v.Info.Width, v.Info.Height, h.Current().Frame)
		}
		ow, oh := video.OutSize(cw, ch, short)
		return ow, oh, m.Estimate(length, ow, oh, v.Info.FPS)
	}
	ow, oh, took := at(short)
	out := map[string]any{"seconds": took.Seconds(), "words": video.Words(took), "heavy": video.Heavy(took, length)}
	if video.Heavy(took, length) {
		notice := s.where() + " has " + m.Plain() + ". Short edits work; this video (" + lengthWords(length) +
			", " + strconv.Itoa(ow) + "×" + strconv.Itoa(oh) + ") would take " + video.Words(took) + " to export."
		if video.DesktopApp {
			notice += " For heavy video, use Vicent on your computer."
		}
		out["notice"] = notice
		var smaller []sizeEstimate
		for _, sz := range []int{1080, 720} {
			if sw, sh, t := at(sz); sw*sh < ow*oh {
				smaller = append(smaller, sizeEstimate{Short: sz, Seconds: t.Seconds(), Words: video.Words(t)})
			}
		}
		out["smaller"] = smaller
	}
	// The export's file: about 12 Mb/s at 1080p, scaled by the picture.
	need := int64(length * 12e6 / 8 * float64(ow*oh) / (1920 * 1080))
	if free := video.Free(vs.Store.Dir); free >= 0 && free < 2*need {
		out["disk"] = "There may not be room for it: the export needs about " + strconv.FormatInt(need>>20, 10) + " MB and " + strconv.FormatInt(free>>20, 10) + " MB are free."
	}
	writeJSON(w, http.StatusOK, out)
}
