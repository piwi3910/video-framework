package pipeline

import (
	"image"
	"image/color"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func onecolor(w, h int, c color.RGBA) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			im.SetRGBA(x, y, c)
		}
	}
	return im
}

func TestOnlyTheMarkedPlaceChanges(t *testing.T) {
	old, now := onecolor(400, 400, color.RGBA{10, 20, 30, 255}), onecolor(200, 200, color.RGBA{110, 120, 130, 255})
	out, drift := join(old, now, []domain.Mark{{Shape: "circle", Box: [4]int{500, 500, 700, 700}}})
	if out.RGBAAt(5, 5) != (color.RGBA{10, 20, 30, 255}) || out.RGBAAt(240, 240) != (color.RGBA{110, 120, 130, 255}) {
		t.Errorf("%v %v", out.RGBAAt(5, 5), out.RGBAAt(240, 240))
	}
	if drift < 99 || drift > 101 {
		t.Error(drift)
	}
	if out, _ = join(old, now, nil); out.RGBAAt(5, 5) != (color.RGBA{110, 120, 130, 255}) {
		t.Error("without marks the new picture counts")
	}
	if w, h := editSize(1152, 2016); w != 1152 || h != 2016 {
		t.Error(w, h)
	}
	if w, h := editSize(1000, 3000); w%32 != 0 || h != 2048 {
		t.Error(w, h)
	}
}
