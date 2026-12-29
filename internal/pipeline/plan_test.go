package pipeline

import (
	"encoding/json"
	"github.com/piwi3910/video-framework/internal/domain"
	"strings"
	"testing"
)

func TestTheOutlineIsChecked(t *testing.T) {
	var o outline
	json.Unmarshal([]byte(`{"hook":"","ending":"x","characters":[{"name":"Ann","look":"a woman"}],"places":[{"name":"Bar","look":"small"}],"scenes":[{"title":"a","place":"Pub","characters":["Bob"],"seconds":5}]}`), &o)
	got := strings.Join(o.problems(60, map[string]string{}), "\n")
	for _, want := range []string{"0 turning points", "what really happened", "Ann needs a full look", "Bar needs a fuller look", "hook and the ending", `"Pub", which is not among`, `"Bob", who is not among`, "needs at least 8", "last 5 seconds together"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in:\n%s", want, got)
		}
	}
	if got := o.problems(60, map[string]string{"pub": "place", "bob": "character"}); strings.Contains(strings.Join(got, ""), "not among") {
		t.Errorf("known items were refused: %v", got)
	}
}

func TestTheWritingIsCounted(t *testing.T) {
	var w written
	json.Unmarshal([]byte(`{"shots":[{"cuts":[{"seconds":3,"framing":"Close-up","action":"a","lines":[{"line":"one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty"}]},{"seconds":9,"framing":"close-up","action":"b","lines":[{"line":"yes"}]}]}]}`), &w)
	got := strings.Join(writingProblems(w, 60), "\n")
	for _, want := range []string{"has 20 words", "same framing", "Shot 1 needs about 18 seconds", "Every cut has a line", "the scene should last about 60"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in:\n%s", want, got)
		}
	}
	if sceneSeconds("Place: Bar. About 25 seconds.\nx") != 25 || sceneSeconds("x") != 0 {
		t.Error("the length of a scene isn't read")
	}
}

func TestNewerPicturesGoFirst(t *testing.T) {
	got := ""
	for _, f := range byRole([]domain.AssetFile{{Role: "front", Name: "old"}, {Role: "side", Name: "side"}, {Role: "front", Name: "new"}}) {
		got += f.Name + " "
	}
	if got != "new side old " {
		t.Fatal(got)
	}
}

func TestForgottenClothesComeAlong(t *testing.T) {
	v := &domain.ItemVersion{}
	of := func(s string) *string { return &s }
	items := []domain.LibraryItem{{ID: "wren", Kind: domain.KindCharacter}, {ID: "coat", Kind: domain.KindOutfit, ParentID: of("wren"), Approved: v},
		{ID: "soren", Kind: domain.KindCharacter}, {ID: "a", Kind: domain.KindOutfit, ParentID: of("soren"), Approved: v}, {ID: "b", Kind: domain.KindOutfit, ParentID: of("soren"), Approved: v}}
	if got := strings.Join(withClothes([]string{"wren", "soren"}, items), " "); got != "wren soren coat" {
		t.Fatal(got) // two outfits are the writer's choice
	}
}
