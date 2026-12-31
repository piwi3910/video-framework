package pipeline

import "testing"

func TestPropsOfWhichThereIsOne(t *testing.T) {
	ps := []prop{{"Folded paper page", "an old page with faded handwriting"}, {"Keys", "on a ring"}, {"Chess set", "a set of pieces"}, {"Glass", "a water glass"}}
	if got := single(ps, "She puts the page down"); len(got) != 2 || got[0].name != "Folded paper page" || got[1].name != "Glass" {
		t.Errorf("%+v", got)
	}
	if got := single(ps, "He pulls out a second page and a glass"); len(got) != 1 || got[0].name != "Glass" {
		t.Errorf("%+v", got)
	}
}
