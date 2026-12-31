package pipeline

import "testing"

func TestShotsThatFittedBefore(t *testing.T) {
	b := Break{Shot: "s1", Other: "s2", Kind: "light", Sure: true}
	now := []string{"a", "b"}
	if !fittedBefore([]earlierLook{{Takes: []string{"a", "b", "c"}}}, now, 0, 1, b) {
		t.Error("the same takes passed")
	}
	if fittedBefore([]earlierLook{{Takes: []string{"a", "x"}}}, now, 0, 1, b) {
		t.Error("the other take is new")
	}
	if fittedBefore([]earlierLook{{Takes: now, Breaks: []Break{b}}}, now, 0, 1, b) {
		t.Error("it was found before too")
	}
}

func TestCutsThatBeginWithTheThingInHand(t *testing.T) {
	for _, x := range []struct {
		planned, seen string
		want          bool
	}{
		{"Tomas pulls the folded paper page from inside his jacket.", "The paper is already in his hands at the start of the sequence; the action of pulling it is not shown.", true},
		{"She takes the cup from the shelf.", "She is already holding the cup.", true},
		{"The wand lights the candle.", "The candle is already burning at the start.", false},
		{"He takes the letter from her.", "The letter stays on the table.", false},
	} {
		if got := inHand(x.planned, x.seen); got != x.want {
			t.Errorf("%s / %s: %v", x.planned, x.seen, got)
		}
	}
}
