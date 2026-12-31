package pipeline

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestInView(t *testing.T) {
	set := json.RawMessage(`{"room":{"width":4.5,"depth":4,"height":2.5},"openings":[{"name":"window","wall":"back","center":2.25,"bottom":1.25,"width":0.9,"height":0.95},{"name":"door","wall":"right","center":0.8,"bottom":0,"width":0.75,"height":1.9}],
"objects":[{"name":"table","at":[2.25,2.3,0],"size":[2,0.85,0.76]}],"cameras":[{"name":"wide","at":[2.25,0.25,1.5],"look_at":[2.25,3,1.15],"lens":24},{"name":"corner","at":[2.6,1.3,1.5],"look_at":[1.0,4,1.7],"lens":70},{"name":"door","at":[2,1.5,1.5],"look_at":[4.5,0.8,1],"lens":35}]}`)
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
