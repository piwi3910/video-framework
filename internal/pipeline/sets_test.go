package pipeline

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func staged(g domain.Staging) (domain.ShotSpec, []RefItem) {
	k := item("k", domain.KindPlace, "Kitchen", "a small bright kitchen", nil, "front")
	k.Version.Set = json.RawMessage(`{"cameras":[{"name":"wide"}],"marks":[{"name":"sink"},{"name":"door"}]}`)
	return domain.ShotSpec{Action: "Ann waits", Framing: "Wide shot", Staging: &g}, []RefItem{k, item("a", domain.KindCharacter, "Ann", "a tall woman", nil, "front"), item("b", domain.KindCharacter, "Bo", "a man", nil, "front")}
}

func TestStagedStillIsTheLastPicture(t *testing.T) {
	spec, refs := staged(domain.Staging{Camera: "wide", Actors: []domain.StagedActor{{ItemID: "b", Mark: "sink"}, {ItemID: "a", Mark: "door"}}})
	p, err := BuildPrompt(domain.Project{}, spec, refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Pictures) != 4 || p.Pictures[3].Role != "set" || p.setPictures() != 1 {
		t.Fatalf("%+v", p.Pictures)
	}
	for _, want := range []string{
		"<Picture 4> is a plain 3D layout of <Subject 3>: the red mannequin marks <Subject 2>, the blue mannequin marks <Subject 1>.",
		"positions, room layout and camera angle follow <Picture 4>; its plain surfaces and mannequins are only stand-ins",
		"every position match <Picture 4>.",
	} {
		if !strings.Contains(p.Text, want) {
			t.Errorf("missing %q in\n%s", want, p.Text)
		}
	}
	// The set keeps its slot when there are more pictures than the model takes.
	for i := range 9 {
		refs = append(refs, item(fmt.Sprint(i), domain.KindProp, fmt.Sprint("Prop ", i), "a thing", nil, "front"))
	}
	if p, _ = BuildPrompt(domain.Project{}, spec, refs); len(p.Pictures) != maxPictures || p.Pictures[maxPictures-1].Role != "set" || len(p.LeftOut) != 4 {
		t.Fatalf("%d pictures, left out %v", len(p.Pictures), p.LeftOut)
	}
}

func TestStagedClip(t *testing.T) {
	spec, refs := staged(domain.Staging{Camera: "wide", Motion: true})
	p, err := BuildPrompt(domain.Project{}, spec, refs)
	if err != nil || len(p.Pictures) != 3 || p.setPictures() != 0 || p.Layout != "clip" {
		t.Fatalf("%v %+v", err, p)
	}
	for _, want := range []string{"<Video 1> is a plain 3D blocking clip of <Subject 3>.", "<Video 1> (camera movement and blocking): fully_preserved", "reference generation + video reference"} {
		if !strings.Contains(p.Text, want) {
			t.Errorf("missing %q in\n%s", want, p.Text)
		}
	}
}

func TestStagingWithoutASetChangesNothing(t *testing.T) {
	spec, refs := staged(domain.Staging{Camera: "wide"})
	refs[0].Version.Set = json.RawMessage("null")
	with, _ := BuildPrompt(domain.Project{}, spec, refs)
	spec.Staging = nil
	without, _ := BuildPrompt(domain.Project{}, spec, refs)
	if with.Text != without.Text || with.Layout != "" {
		t.Fatal(with.Text)
	}
}

func TestSetRequestNamesWhatIsMissing(t *testing.T) {
	for says, g := range map[string]domain.Staging{
		"no camera called": {Camera: "roof"},
		"Choose a camera":  {},
		"no mark called":   {Camera: "wide", Actors: []domain.StagedActor{{ItemID: "a", Mark: "sink", Path: []string{"moon"}}}},
		"isn't pinned":     {Camera: "wide", Actors: []domain.StagedActor{{ItemID: "z", Mark: "sink"}}},
		"twice":            {Camera: "wide", Actors: []domain.StagedActor{{ItemID: "a", Mark: "sink"}, {ItemID: "a", Mark: "door"}}},
	} {
		spec, refs := staged(g)
		if _, err := setRequest(refs[0], *spec.Staging, refs); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want %q, got %v", says, err)
		}
	}
	spec, refs := staged(domain.Staging{CustomCamera: &domain.SetCamera{Lens: 35}, Actors: []domain.StagedActor{{ItemID: "a", Mark: "Sink", Facing: "b"}}})
	q, err := setRequest(refs[0], *spec.Staging, refs)
	if err != nil || q.Actors[0].Facing != "Bo" || q.Actors[0].Color != mannequins[0].color {
		t.Fatalf("%v %+v", err, q)
	}
}
