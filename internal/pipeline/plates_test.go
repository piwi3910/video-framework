package pipeline

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"slices"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestInView(t *testing.T) {
	set := json.RawMessage(`{"room":{"width":4.5,"depth":4,"height":2.5},"openings":[{"name":"window","wall":"back","center":2.25,"bottom":1.25,"width":0.9,"height":0.95},{"name":"door","wall":"right","center":0.8,"bottom":0,"width":0.75,"height":1.9}],
"objects":[{"name":"table","shape":"table","at":[2.25,2.3,0],"size":[2,0.85,0.76]}],"cameras":[{"name":"wide","at":[2.25,0.25,1.5],"look_at":[2.25,3,1.15],"lens":24},{"name":"corner","at":[2.6,1.3,1.5],"look_at":[1.0,4,1.7],"lens":70},{"name":"door","at":[2,1.5,1.5],"look_at":[4.5,0.8,1],"lens":35}]}`)
	for camera, want := range map[string][2][]string{"wide": {{"window", "table", "floor"}, {"door"}}, "corner": {{"walls"}, {"window", "door", "table", "floor"}}, "Door": {{"door"}, {"window"}}} {
		got, err := inView(set, camera, 768, 1344)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range want[0] {
			if !slices.Contains(got, n) {
				t.Errorf("%s misses %s: %v", camera, n, got)
			}
		}
		for _, n := range want[1] {
			if slices.Contains(got, n) {
				t.Errorf("%s has %s: %v", camera, n, got)
			}
		}
	}
}

func TestFollows(t *testing.T) {
	set, err := os.ReadFile("../../sets/examples/kitchen.json")
	if err != nil {
		t.Fatal(err)
	}
	var c roomCode
	if err := json.Unmarshal(set, &c); err != nil {
		t.Fatal(err)
	}
	grid, err := c.seen(c.Cameras[0].Name, 768, 1344)
	if err != nil {
		t.Fatal(err)
	}
	draw := func(off int) []byte { // every thing in its own colour
		im := image.NewRGBA(image.Rect(0, 0, 768, 1344))
		for y := range 1344 {
			for x := range 768 {
				h := 0
				for _, r := range grid[min(len(grid)-1, (y*len(grid)/1344+off)%len(grid))][x*len(grid[0])/768] {
					h = h*31 + int(r)
				}
				im.Set(x, y, color.RGBA{uint8(h), uint8(h >> 3), uint8(h >> 6), 255})
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	good, err1 := follows(draw(0), set, c.Cameras[0].Name)
	bad, err2 := follows(draw(9), set, c.Cameras[0].Name)
	if err1 != nil || err2 != nil || good < 1.5*bad || good < 1.8 {
		t.Errorf("right %.2f, shifted %.2f, %v %v", good, bad, err1, err2)
	}
}

func TestSwatches(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 768, 1344))
	for i := range im.Pix {
		im.Pix[i] = 200
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	set, err := os.ReadFile("../../sets/examples/kitchen.json")
	if err != nil {
		t.Fatal(err)
	}
	var c roomCode
	if err := json.Unmarshal(set, &c); err != nil {
		t.Fatal(err)
	}
	sample, got, err := swatches(b.Bytes(), set, c.Cameras[0].Name, []string{"walls", "floor", "nothing"})
	if err != nil || sample == nil || len(got) == 0 || slices.Contains(got, "nothing") {
		t.Fatal(got, err)
	}
	if x, err := png.DecodeConfig(bytes.NewReader(sample.Data)); err != nil || x.Width != 512*len(got) || x.Height != 512 {
		t.Error(x, err)
	}
}

func TestViewsUsePlates(t *testing.T) {
	place := RefItem{Item: domain.LibraryItem{ID: "p", Name: "Room", Kind: domain.KindPlace}, Version: domain.ItemVersion{Description: "a room", Files: []domain.AssetFile{{ID: "f", Role: "front", Mime: "image/png"}, {ID: "old", Role: "plate", Name: "wide", Mime: "image/png"}, {ID: "a", Role: "plate", Name: "wide", Mime: "image/png"}, {ID: "b", Role: "plate", Name: "left", Mime: "image/png"}}}}
	spec := domain.ShotSpec{Action: "She waits", DurationS: 9, Cuts: []domain.Cut{{Seconds: 3, Framing: "Wide", Action: "She waits", View: "wide"}, {Seconds: 3, Framing: "Close", Action: "She looks up", View: "left"}, {Seconds: 3, Framing: "Wide", Action: "She goes", View: "wide"}}}
	pr, err := BuildPrompt(domain.Project{Language: "English"}, spec, []RefItem{place})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, f := range pr.Pictures {
		ids = append(ids, f.ID)
	}
	if !slices.Equal(ids, []string{"a", "b"}) || len(pr.Minor) != 2 {
		t.Errorf("pictures %v", ids)
	}
	t.Log(pr.Text)
}

func TestRightSide(t *testing.T) {
	names := []string{"wide", "left person", "right person"}
	for _, x := range [][3]string{
		{"left person", "Close-up, Elena is on the right side of the frame", "right person"},
		{"right person", "Close-up, Elena is on the right side of the frame", "right person"},
		{"wide", "Wide, Tomas on the left", "wide"},
		{"left person", "Medium shot, Elena on the left, Tomas on the right", "left person"},
		{"", "Close-up of hands on the left", ""},
	} {
		if got := rightSide(x[0], x[1], names); got != x[2] {
			t.Errorf("%q with %q became %q", x[0], x[1], got)
		}
	}
}
