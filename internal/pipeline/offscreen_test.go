package pipeline

import (
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestVoicesFromOutsideThePicture(t *testing.T) {
	who := func(id, name string) RefItem {
		return RefItem{Item: domain.LibraryItem{ID: id, Name: name, Kind: domain.KindCharacter}, Version: domain.ItemVersion{Description: "a person"}}
	}
	refs := []RefItem{who("e", "Elena"), who("t", "Tomas")}
	spec := domain.ShotSpec{Action: "They talk", DurationS: 8, Cuts: []domain.Cut{
		{Seconds: 4, Framing: "Close-up, Tomas is on the left", Action: "Tomas speaks"},
		{Seconds: 4, Framing: "Close-up, Elena is on the right", Action: "Elena looks at Tomas"},
	}, Dialogue: []domain.DialogueLine{{SpeakerItemID: "t", Line: "One.", Cut: 1}, {SpeakerItemID: "t", Line: "Two.", Cut: 2}}}
	if offScreen(spec, spec.Dialogue[0], refs) || !offScreen(spec, spec.Dialogue[1], refs) {
		t.Error("from the framing")
	}
	spec.Cuts[1].Seen = []string{"e", "t"}
	if offScreen(spec, spec.Dialogue[1], refs) {
		t.Error("he is in the picture")
	}
	spec.Cuts[1].Seen = []string{"e"}
	pr, err := BuildPrompt(domain.Project{Language: "English"}, spec, refs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pr.Text, "who is outside the picture, (S1)") {
		t.Error(pr.Text)
	}
}
