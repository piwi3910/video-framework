package pipeline

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os/exec"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

// Captions move out of the way of faces and of bright things such as a flame, but only when that helps clearly:
// words that jump around are harder to read than words on a candle.
const (
	calmScale  = 12  // frames are looked at in this part of their size
	calmFPS    = 4   // and this often
	calmBright = 200 // white words need a darker background than this
	calmStep   = 100 // and nothing in it that is so much brighter than the rest
	calmGain   = 0.05
	calmCut    = 16 // the mean change of a pixel from one frame to the next at a cut
)

// heights are the distances from the bottom that are tried in an upright video, the usual one first. The apps cover
// what is lower.
var heights = []int{520, 400, 640, 760, 900, 1400}

type gray struct {
	w, h int
	pix  []byte
}

// thumbs reads small grey frames of a clip as they will look in the export.
func (c clip) thumbs(ctx context.Context) ([]gray, error) {
	w, h := c.w/calmScale, c.h/calmScale
	in := []string{"-v", "error", "-nostdin"}
	if c.picture {
		in = append(in, "-f", "image2", "-pattern_type", "none")
	}
	in = append(in, "-protocol_whitelist", "file", "-i", "file:"+c.path, "-an", "-vf",
		fmt.Sprintf("fps=%d,scale=%d:%d:force_original_aspect_ratio=%s:flags=area,crop=min(iw\\,%d):min(ih\\,%d),pad=%d:%d:(ow-iw)/2:(oh-ih)/2", calmFPS, w, h, c.fit(), w, h, w, h),
		"-f", "rawvideo", "-pix_fmt", "gray", "pipe:1")
	x := exec.CommandContext(ctx, "ffmpeg", in...)
	var out, said bytes.Buffer
	x.Stdout, x.Stderr = &out, &said
	if err := x.Run(); err != nil {
		return nil, fmt.Errorf("look for a place for the captions: %w: %.300s", err, said.Bytes())
	}
	fs := []gray{}
	for {
		b := make([]byte, w*h)
		if _, err := io.ReadFull(&out, b); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return fs, nil
			}
			return nil, err
		}
		fs = append(fs, gray{w, h, b})
	}
}

// placeWords gives the phrases of an upright clip their height. All words between two cuts of the picture keep the
// same one: words that jump with every phrase are harder to read than words on a candle.
func placeWords(ps []phrase, fs []gray, faces []adapter.Face, w, h int) {
	if h <= w || len(fs) == 0 {
		return
	}
	cost := func(p phrase, bottom int) float64 {
		x0, x1, y0, y1 := boxOf(p.text, w, h, bottom*h/1920)
		bright := 0.0
		for n := int(p.start * calmFPS); n <= int(p.end*calmFPS) && n < len(fs); n++ {
			bright = max(bright, fs[n].bright(x0, x1, y0, y1))
		}
		face := 0.0
		for _, f := range faces {
			if f.At < p.start-0.3 || f.At > p.end+0.3 {
				continue
			}
			ox := min(x1, f.X+f.W) - max(x0, f.X)
			oy := min(y1, f.Y+f.H*1.08) - max(y0, f.Y-f.H*0.1) // with the chin and the hair line
			if ox > 0 && oy > 0 {
				face = max(face, ox*oy/((x1-x0)*(y1-y0)))
			}
		}
		return bright + 4*face
	}
	cuts := pictureCuts(fs)
	for i := 0; i < len(ps); {
		j := i + 1
		for j < len(ps) && !slices.ContainsFunc(cuts, func(c float64) bool { return c > ps[i].start+0.1 && c <= ps[j].start+0.1 }) {
			j++
		}
		all := func(bottom int) float64 { // the worst moment counts, and the rest a little
			worst, sum := 0.0, 0.0
			for _, p := range ps[i:j] {
				x := cost(p, bottom)
				worst, sum = max(worst, x), sum+x
			}
			return worst + 0.5*sum/float64(j-i) + 0.2*math.Abs(float64(bottom-heights[0]))/1920
		}
		best := heights[0]
		for _, b := range heights[1:] {
			if all(b) < all(best) {
				best = b
			}
		}
		if best != heights[0] && all(heights[0])-all(best) >= calmGain {
			for k := i; k < j; k++ {
				ps[k].bottom = best * h / 1920
			}
		}
		i = j
	}
}

// pictureCuts finds the moments at which the whole picture changes.
func pictureCuts(fs []gray) (out []float64) {
	for n := 1; n < len(fs); n++ {
		sum := 0
		for i, v := range fs[n].pix {
			sum += int(math.Abs(float64(v) - float64(fs[n-1].pix[i])))
		}
		if sum > calmCut*len(fs[n].pix) {
			out = append(out, float64(n)/calmFPS)
		}
	}
	return
}

// bright is the part of a box that white words are hard to read on: what is nearly white, and what stands out from
// the rest, such as a candle in front of a black jumper.
func (g gray) bright(x0, x1, y0, y1 float64) float64 {
	pix := []byte{}
	for y := max(0, int(y0*float64(g.h))); y < min(g.h, int(math.Ceil(y1*float64(g.h)))); y++ {
		for x := max(0, int(x0*float64(g.w))); x < min(g.w, int(math.Ceil(x1*float64(g.w)))); x++ {
			pix = append(pix, g.pix[y*g.w+x])
		}
	}
	if len(pix) == 0 {
		return 0
	}
	slices.Sort(pix)
	limit := min(calmBright, int(pix[len(pix)/2])+calmStep)
	n, _ := slices.BinarySearch(pix, byte(min(255, limit)))
	return float64(len(pix)-n) / float64(len(pix))
}

// boxOf is roughly where the words are drawn, in parts of the frame.
func boxOf(text string, w, h, bottom int) (x0, x1, y0, y1 float64) {
	l := lookOf(w, h)
	room := float64(w - l.left - l.right)
	wide := width(text) * float64(l.size) * 0.5
	lines := math.Ceil(wide / room)
	wide = min(wide, room)
	high := lines * float64(l.size) * 1.2
	x0 = (float64(w) - wide) / 2 / float64(w)
	y1 = float64(h-bottom) / float64(h)
	return x0, 1 - x0, y1 - high/float64(h), y1
}

// faces asks the checker where faces are. Without one that can tell, only brightness counts.
func (p *Pipeline) faces(ctx context.Context, projectID string, f domain.AssetFile) []adapter.Face {
	var m domain.Model
	err := p.S.Do(ctx, func(t *store.T) error {
		a, err := t.AgentFor(projectID, domain.RoleChecker)
		if err != nil || a.ModelID == nil {
			return err
		}
		m, err = t.Model(*a.ModelID)
		return err
	})
	if err != nil || m.ID == "" || !strings.HasPrefix(f.Mime, "video/") {
		return nil
	}
	a, err := adapter.For(m)
	if err != nil {
		return nil
	}
	c, ok := a.(adapter.Checks)
	if !ok {
		return nil
	}
	b, err := p.blobs([]domain.AssetFile{f})
	if err != nil {
		return nil
	}
	out, err := c.Faces(ctx, m, b[0])
	if err != nil {
		slog.Warn("captions are placed without faces", "error", err)
	}
	return out
}
