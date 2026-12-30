package pipeline

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
)

func TestTheFilmIsMeasured(t *testing.T) {
	// Ten seconds: a room at -40 dB, and a voice at -14 dB from 5 to 6 s, which is 3 s into the second shot.
	b := []byte{}
	for i := range 160000 {
		at, a := float64(i)/16000, 0.0141
		if at >= 5 && at < 6 {
			a = 0.28
		}
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(a*math.Sin(float64(i)*0.3)*32767)))
	}
	level, peak := levels(b)
	if math.Abs(peak+11) > 0.3 {
		t.Errorf("peak %f", peak)
	}
	said := []adapter.Phrase{{Start: 2, End: 3, To: 3}} // moved to the lips
	voice, rest := split2(level, domain.ExportShot{StartS: 2, DurationS: 8}, said)
	if math.Abs(voice+14) > 0.5 || math.Abs(rest+40) > 0.5 {
		t.Errorf("voice %f, rest %f", voice, rest)
	}
	words := map[string]any{"words": []any{map[string]any{"word": "Light", "start": 3.1, "end": 3.4}}}
	if d := offBy(words, said); d != 0 {
		t.Errorf("on time, but %f away", d)
	}
	if d := offBy(words, []adapter.Phrase{{Start: 2, End: 2.5, To: 2}}); math.Abs(d-1.1) > 1e-9 {
		t.Errorf("late by %f", d)
	}
}

func TestTrivialFacts(t *testing.T) {
	for fact, want := range map[string]bool{
		"The wand tip hovers a hair's width above the flame without touching it.": false,
		"The flame is a tiny blue point.":                                         false,
		"Wren holds the wand in her hand.":                                        false,
		"Soren has stepped into the room.":                                        false,
		"Wren holds the wand in her right hand.":                                  true,
		"Soren is on the right side of the frame.":                                true,
		"Wren's mouth is open, mid-word.":                                         true,
		"Both face the window, their heads turned away from the table.":           true,
	} {
		if trivial.MatchString(fact) != want {
			t.Errorf("%q", fact)
		}
	}
	if !unseen.MatchString("In the last picture, there is no candle or candle flame visible.") || unseen.MatchString("The flame is large.") {
		t.Error("unseen")
	}
}
