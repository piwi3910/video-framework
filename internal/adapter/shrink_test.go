package adapter

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestShrink(t *testing.T) {
	for _, x := range []struct{ w, h, area, wantW, wantH int }{{768, 1344, 768 * 1344 / 4, 384, 672}, {200, 100, 1000000, 200, 100}} {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, x.w, x.h))); err != nil {
			t.Fatal(err)
		}
		got, err := Shrink(t.Context(), Blob{Mime: "image/png", Data: b.Bytes(), Minor: true}, float64(x.area))
		if err != nil {
			t.Fatal(err)
		}
		c, err := png.DecodeConfig(bytes.NewReader(got.Data))
		if err != nil || c.Width != x.wantW || c.Height != x.wantH {
			t.Errorf("%dx%d became %dx%d, %v", x.w, x.h, c.Width, c.Height, err)
		}
	}
}
