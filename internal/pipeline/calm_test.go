package pipeline

import (
	"testing"

	"github.com/piwi3910/video-framework/internal/adapter"
)

func TestCaptionsMoveAwayFromLightAndFaces(t *testing.T) {
	const w, h = 1080, 1920
	frame := func(x0, x1, y0, y1 float64) gray {
		g := gray{w / calmScale, h / calmScale, make([]byte, w/calmScale*(h/calmScale))}
		for y := range g.h {
			for x := range g.w {
				fx, fy := float64(x)/float64(g.w), float64(y)/float64(g.h)
				if fx >= x0 && fx < x1 && fy >= y0 && fy < y1 {
					g.pix[y*g.w+x] = 230
				}
			}
		}
		return g
	}
	words := func() []phrase {
		return []phrase{{text: "Alive for whom?", start: 0, end: 0.2}, {text: "Tell me.", start: 0.2, end: 0.24}}
	}
	ps := words()
	placeWords(ps, []gray{frame(0, 0, 0, 0)}, nil, w, h)
	if ps[0].bottom != 0 || ps[1].bottom != 0 {
		t.Errorf("a dark picture moved them: %+v", ps)
	}
	ps = words()
	placeWords(ps, []gray{frame(0.42, 0.58, 0.6, 0.72)}, nil, w, h)
	if ps[0].bottom != 400 || ps[1].bottom != 400 {
		t.Errorf("a candle: %+v", ps)
	}
	ps = words()
	placeWords(ps, []gray{frame(0.42, 0.58, 0.6, 0.9)}, []adapter.Face{{At: 0.1, X: 0.2, Y: 0.35, W: 0.6, H: 0.25}}, w, h)
	if ps[0].bottom != 1400 {
		t.Errorf("a tall candle under a face: %+v", ps)
	}
}
