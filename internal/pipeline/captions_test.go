package pipeline

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func texts(ps []phrase) string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.text)
	}
	return strings.Join(out, "|")
}

func check(t *testing.T, ps []phrase, seconds float64) {
	t.Helper()
	for i, p := range ps {
		if p.end-p.start < phraseLeast-1e-6 || p.start < 0 || p.end > seconds+1e-6 || i > 0 && p.start < ps[i-1].end-1e-6 {
			t.Errorf("phrase %d: %+v in %+v", i, p, ps)
		}
	}
}

func TestSplit(t *testing.T) {
	for line, want := range map[string]string{
		"I told you I would come back.":                      "I told you I|would come back.",
		"No. Not here, not now, not like this!":              "No.|Not here,|not now,|not like this!",
		"Incomprehensibilities notwithstanding, we go":       "Incomprehensibilities|notwithstanding, we go",
		`He said "stop." Then he left`:                       `He said "stop."|Then he left`,
		"one two three four five":                            "one two three four|five",
		"Donaudampfschifffahrtsgesellschaft is a long word.": "Donaudampfschifffahrtsgesellschaft|is a long word.",
	} {
		got := split(line)
		if strings.Join(got, "|") != want {
			t.Errorf("%q: %q", line, got)
		}
		for _, s := range got {
			if strings.Contains(s, " ") && utf8.RuneCountInString(s) > phraseChars {
				t.Errorf("too long: %q", s)
			}
		}
	}
}

func TestLineTimes(t *testing.T) {
	ps := spokenLine{"I told you I would come back.", 0.8, 2.8}.phrases()
	if len(ps) != 2 || ps[0].start != 0.8 || ps[1].end != 2.8 || ps[0].end != ps[1].start || ps[0].end < 1.6 || ps[0].end > 1.9 {
		t.Errorf("phrases: %+v", ps)
	}
	check(t, ps, 4)
	// Fast speech gives fewer, longer phrases instead of flashes.
	ps = spokenLine{"No. No. No. Get out of my house right now.", 1, 2.2}.phrases()
	check(t, ps, 4)
	if ps[0].start != 1 || ps[len(ps)-1].end != 2.2 || strings.ReplaceAll(texts(ps), "|", " ") != "No. No. No. Get out of my house right now." {
		t.Errorf("phrases: %+v", ps)
	}
	// Lines that are too short on their own stay a little longer, inside the clip and in order.
	for _, x := range [][]phrase{
		{{"No.", 1, 1.1, 0}, {"Yes.", 1.2, 1.3, 0}},
		{{"No.", 3.9, 4, 0}},
		{{"Go.", 3.5, 3.8, 0}, {"Now.", 3.85, 3.95, 0}},
		{{"Late", 3.9, 4.6, 0}, {"gone", 4.6, 5, 0}},
	} {
		check(t, inClip(x, 4), 4)
	}
	if got := inClip([]phrase{{"Go.", 3.5, 3.8, 0}, {"Now.", 3.85, 3.95, 0}}, 4); texts(got) != "Go. Now." {
		t.Errorf("no word may get lost: %+v", got)
	}
}

func TestHeardWords(t *testing.T) {
	heard := []heardWord{{"I", 1, 1.2}, {"told", 1.2, 1.5}, {"you", 1.5, 1.7}, {"Ava.", 1.7, 2.2}, {"You", 3, 3.2}, {"never", 3.2, 3.6}, {"asked.", 3.6, 4.1}}
	// The checker spells a name another way, and the captions show the script.
	ps := fromWords([]string{"I told you, Eva.", "You never asked."}, heard)
	check(t, ps, 5)
	if texts(ps) != "I told you,|Eva.|You never asked." || ps[0].start != 1 || ps[1].start != 1.7 || ps[1].end != 2.2 || ps[2].start != 3 || ps[2].end != 4.1 {
		t.Errorf("phrases: %+v", ps)
	}
}

func TestSubtitleFiles(t *testing.T) {
	ps := []phrase{{clean("a {\\b1}\nb \\N c"), 3661.234, 3662, 0}}
	if s := ass(ps, 1080, 1920); !strings.Contains(s, "Dialogue: 0,1:01:01.23,1:01:02.00,Line,,0,0,0,,a \\{\\\u2060b1\\} b \\\u2060N c\n") {
		t.Error(s)
	}
	if s := srt(ps); s != "1\n01:01:01,234 --> 01:01:02,000\na {\\b1} b \\N c\n\n" {
		t.Errorf("%q", s)
	}
	if canShow("你好") || canShow("مرحبا") || !canShow("Où ça? Привет, Γειά: 5 €!") {
		t.Error("scripts")
	}
}
