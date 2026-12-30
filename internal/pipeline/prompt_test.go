package pipeline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
)

func item(id, kind, name, desc string, parent *string, files ...string) RefItem {
	v := domain.ItemVersion{ID: "v" + id, Description: desc}
	for i, r := range files {
		m := "image/png"
		if r == "audio" {
			m = "audio/flac"
		}
		v.Files = append(v.Files, domain.AssetFile{ID: fmt.Sprint(id, i), Role: r, Mime: m})
	}
	return RefItem{domain.LibraryItem{ID: id, Kind: kind, Name: name, ParentID: parent}, v}
}

func codes(p Prompt) (s string) {
	for _, w := range p.Warnings {
		s += w.Code + " "
	}
	return
}

func TestPromptNumbersMatchTheReferences(t *testing.T) {
	c := "c"
	refs := []RefItem{
		item("k", domain.KindPlace, "Kitchen", "a small bright kitchen", nil, "front"),
		item("o", domain.KindOutfit, "Work clothes", "a waist-length navy jacket.", &c, "full"),
		item("c", domain.KindCharacter, "Vanessa", "a woman with dark wavy hair", nil, "side", "front"),
		item("v", domain.KindVoice, "Vanessa voice", "a low, husky voice", &c, "audio"),
	}
	spec := domain.ShotSpec{Action: "She looks up", Framing: "Close-up", Dialogue: []domain.DialogueLine{{SpeakerItemID: "c", Line: "You never asked me.", Manner: "says quietly"}}}
	p, err := BuildPrompt(domain.Project{Language: "English"}, spec, refs)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, f := range p.Pictures {
		ids = append(ids, f.ID)
	}
	// front before side; the outfit sits between them in the list, so the numbers in the text must follow the list
	if got := strings.Join(ids, ","); got != "c1,c0,o0,k0" {
		t.Fatalf("pictures: %s", got)
	}
	for _, want := range []string{
		"<Subject 1> is the person in Picture 1 and Picture 2: a woman with dark wavy hair, wearing a waist-length navy jacket as in Picture 3.",
		"<Subject 2> is the place in Picture 4: a small bright kitchen.",
		"<Audio 1> (audio): reference — vocal timbre and accent of <Subject 1>",
		"<Subject 1> with a low, husky voice (S1) says quietly: <d>[English] You never asked me.</d> Then the lips close",
		"non_diegetic_music:\nN/A",
	} {
		if !strings.Contains(p.Text, want) {
			t.Errorf("missing %q in\n%s", want, p.Text)
		}
	}
	if codes(p) != "" { // "never" is in the spoken line, which is fine
		t.Errorf("warnings: %v", p.Warnings)
	}
}

func TestNamesBecomeSubjects(t *testing.T) {
	refs := []RefItem{item("a", domain.KindCharacter, "Ann", "x", nil), item("b", domain.KindCharacter, "Ann Lee", "y", nil), item("k", domain.KindPlace, "Kitchen", "z", nil)}
	p, err := BuildPrompt(domain.Project{}, domain.ShotSpec{Action: "Ann hands Ann Lee's cup back in the kitchen as Annie waits", Framing: "Close-up of Ann"}, refs)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Close-up of <Subject 1>. <Subject 1> hands <Subject 2>'s cup back in <Subject 3> as Annie waits."; !strings.Contains(p.Text, want) {
		t.Fatalf("want %q in\n%s", want, p.Text)
	}
}

func TestPromptWarnings(t *testing.T) {
	refs := []RefItem{}
	for i := range 6 {
		refs = append(refs, item(fmt.Sprint(i), domain.KindProp, fmt.Sprint("Prop ", i), "a thing", nil, "front", "side"))
	}
	p, err := BuildPrompt(domain.Project{}, domain.ShotSpec{Action: "She holds back tears", Framing: "Wide"}, refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Pictures) != maxPictures || len(p.LeftOut) != 3 || codes(p) != "P-NEGATION P-REFS " {
		t.Fatalf("%d pictures, %v, %s", len(p.Pictures), p.LeftOut, codes(p))
	}
	seen := map[string]bool{}
	for _, f := range p.Pictures {
		seen[f.ID[:1]] = true
	}
	if len(seen) != 6 {
		t.Fatal("every item gets a picture before any gets two")
	}
	if _, err := BuildPrompt(domain.Project{}, domain.ShotSpec{}, nil); err == nil {
		t.Fatal("a shot without an action must not run")
	}
}

func TestFrames(t *testing.T) {
	for s, want := range map[float64]int{5: 124, 4: 107, 15: 362} {
		if got := Frames(s); got != want {
			t.Errorf("%v s: got %d, want %d", s, got, want)
		}
	}
}

func TestFixChangesOneFieldOrTheSeed(t *testing.T) {
	was := domain.ShotSpec{Action: "a", Framing: "b"}
	f := Fix{Field: "framing", Value: "Close-up"}
	if s := f.apply(was); s.Framing != "Close-up" || s.Action != "a" {
		t.Fatal(s)
	}
	for _, f := range []Fix{{Field: "framing", Value: "no hands"}, {Field: "action", Value: " "}, {Field: "dialogue", Value: "x"}, {Field: "seed"}} {
		if s := f.apply(was); s.Framing != "b" || s.Action != "a" || f.Field != "seed" {
			t.Fatal(f, s)
		}
	}
}

func TestJudge(t *testing.T) {
	r := ruleOutput{Rules: []string{"V: jacket ends at the waist", "V: hair is dark"}, Checks: []RuleCheck{{1, "a long coat", "no"}, {2, "", "cannot_tell"}}}
	f := Judge(1, Review{PeopleCount: 2, SuddenChanges: []spot{{What: "tears"}}, Malformed: []spot{{What: "buttons", CloseUp: &closeUp{Correct: true}}, {What: "watch", CloseUp: &closeUp{}}, {What: "cup"}, {What: "cup"}}}, r, adapter.Measurement{Findings: []domain.Finding{{Code: "F-TAIL", Severity: "warn", Detail: "100% late"}}})
	got := ""
	for _, x := range f {
		got += x.Code + ":" + x.Severity + " "
	}
	if got != "R-PEOPLE:fail R-MALFORMED:warn R-MALFORMED:fail R-MALFORMED:warn R-CHANGE:warn L-RULE:fail F-TAIL:warn " {
		t.Fatal(got)
	}
}

func TestOnlyLuck(t *testing.T) {
	f := func(cs ...string) (out []domain.Finding) {
		for _, c := range cs {
			code, sev, _ := strings.Cut(c, ":")
			out = append(out, domain.Finding{Code: code, Severity: sev})
		}
		return
	}
	for _, x := range []struct {
		in   []domain.Finding
		want bool
	}{{f("F-WORDS:fail", "F-VOICE:fail", "R-CHANGE:warn"), true}, {f("F-FREEZE:fail"), true}, {f("F-WORDS:fail", "F-FACE:fail"), false}, {f("F-WORDS:fail", "YOU:fail"), false}, {f("F-VOICE:warn"), false}, {nil, false}} {
		if onlyLuck(x.in) != x.want {
			t.Errorf("%v: want %v", x.in, x.want)
		}
	}
}

func TestCropBox(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1344, 768)))
	in := adapter.Blob{Mime: "image/png", Data: b.Bytes()}
	size := func(box ...float64) string {
		c, err := cropBox(in, box)
		if err != nil {
			return "error"
		}
		i, _, _ := image.DecodeConfig(bytes.NewReader(c.Data))
		return fmt.Sprintf("%dx%d", i.Width, i.Height)
	}
	for _, x := range []struct {
		box  []float64
		want string
	}{{[]float64{500, 500, 510, 510}, "224x224"}, {[]float64{0, 0, 1000, 1000}, "1344x768"}, {[]float64{9, 9}, "error"}, {[]float64{5, 5, 2, 2}, "error"}, {[]float64{5000, 5000, 6000, 6000}, "error"}} {
		if got := size(x.box...); got != x.want {
			t.Errorf("%v: got %s, want %s", x.box, got, x.want)
		}
	}
}

// The model fills an answer in the order of the schema, so what kind of change it is has to come first.
func TestChatSchemaAsksForTheKindOfChangeFirst(t *testing.T) {
	d := &desk{shots: map[string]domain.Shot{"1.1": {}}, scenes: map[string]domain.Scene{"1": {}}, items: map[string]domain.LibraryItem{"Coat": {}}}
	b := string(d.schema())
	if !json.Valid([]byte(b)) || !strings.HasPrefix(b, `{"type":"object","properties":{"reply":`) {
		t.Fatalf("schema: %.200s", b)
	}
	if n, first := strings.Count(b, `"const":`), strings.Count(b, `"properties":{"op":{"const":`); n != 10 || first != n {
		t.Errorf("%d changes, %d of them start with op", n, first)
	}
}

func TestChatChangesOneSpokenLine(t *testing.T) {
	s := domain.Shot{ID: "s", Title: "Leaving", Refs: []domain.ShotRef{{ItemID: "v"}}, Spec: domain.ShotSpec{Framing: "Wide", Dialogue: []domain.DialogueLine{{SpeakerItemID: "v", Line: "Hi.", Manner: "Flat"}, {SpeakerItemID: "v", Line: "I'm leaving."}}}}
	d := &desk{shots: map[string]domain.Shot{"1.4": s}, names: map[string]string{"v": "Vanessa"}}
	var x said
	json.Unmarshal([]byte(`{"changes":[{"op":"edit_shot","shot":"1.4","field":"line 2","value":"\"Don't follow me.\""},{"op":"edit_shot","shot":"1.4","field":"framing","value":"Wide"},{"op":"edit_shot","shot":"1.4","field":"line 9","value":"No"}]}`), &x)
	cs, already := d.changes(x, "")
	if len(cs) != 1 || cs[0].Before != "I'm leaving." || cs[0].After != "Don't follow me." || len(cs[0].Lines) != 2 || cs[0].Lines[0].Manner != "Flat" || cs[0].Lines[1].Line != "Don't follow me." || len(cs[0].ItemIDs) != 1 {
		t.Errorf("changes: %+v", cs)
	}
	if len(already) != 0 || s.Spec.Dialogue[1].Line != "I'm leaving." {
		t.Errorf("already: %v, shot: %v", already, s.Spec.Dialogue)
	}
}

func TestCutsBecomeTimedShots(t *testing.T) {
	refs := []RefItem{item("c", domain.KindCharacter, "Vanessa", "a woman", nil, "front"), item("m", domain.KindCharacter, "Tom", "a man", nil, "front")}
	spec := domain.ShotSpec{Action: "They argue", Cuts: []domain.Cut{{Seconds: 3, Framing: "Close-up", Action: "Vanessa looks at Tom"}, {Seconds: 2.5, Framing: "Close-up", Action: "Tom looks down"}, {Seconds: 2, Framing: "Wide shot", Action: "Vanessa leaves"}},
		Dialogue: []domain.DialogueLine{{SpeakerItemID: "c", Line: "Why?", Cut: 1}, {SpeakerItemID: "m", Line: "I had to.", Cut: 2}}}
	p, err := BuildPrompt(domain.Project{Language: "English"}, spec, refs)
	if err != nil {
		t.Fatal(err)
	}
	at := 0
	for _, want := range []string{"[Shot 1] Close-up. <Subject 1> looks at <Subject 2>.", "Why?", "[Shot 2] At 00:03.000, the shot cuts to: Close-up. <Subject 2> looks down.", "I had to.", "[Shot 3] At 00:05.500, the shot cuts to: Wide shot. <Subject 1> leaves."} {
		i := strings.Index(p.Text[at:], want)
		if i < 0 {
			t.Fatalf("%q is missing or in the wrong place:\n%s", want, p.Text)
		}
		at += i
	}
	if s := retime(p.Text, []float64{0, 3.75, 6.5}); !strings.Contains(s, "[Shot 2] At 00:03.750,") || !strings.Contains(s, "[Shot 3] At 00:06.500,") {
		t.Errorf("retimed: %s", s)
	}
	if spec.Cuts[0].Action != "Vanessa looks at Tom" {
		t.Error("the shot itself was changed")
	}
}

func TestSoundSpeaks(t *testing.T) {
	f := &domain.AssetFile{}
	line := domain.ShotSpec{Dialogue: []domain.DialogueLine{{Line: "It found me. Light it."}}}
	for _, c := range []struct {
		name, heard string
		k           domain.Take
		want        bool
	}{
		{"extra words", "It found me. Light it. Here I did.", domain.Take{Spec: line, Voice: f, Sound: f}, true},
		{"a number in digits", "it found me light it 10 of them", domain.Take{Spec: line, Voice: f, Sound: f}, true},
		{"a wrong line", "It found her. Light it.", domain.Take{Spec: line, Voice: f, Sound: f}, false},
		{"no speaker", "Hm yes", domain.Take{Sound: f}, true},
		{"the renderer spoke", "It found me. Light it. Here.", domain.Take{Spec: line, Sound: f}, false},
		{"no own sound", "It found me. Light it. Here.", domain.Take{Spec: line, Voice: f}, false},
	} {
		m, got := soundSpeaks(adapter.Measurement{Measured: map[string]any{"heard": c.heard}, Findings: []domain.Finding{{Code: "F-WORDS", Severity: domain.SeverityFail}}}, c.k)
		if got != c.want || (m.Findings[0].Severity == domain.SeverityWarn) != c.want {
			t.Errorf("%s: %v %+v", c.name, got, m.Findings)
		}
	}
}

func TestAgeOnlyWarnsWhenOlder(t *testing.T) {
	rl := ruleOutput{Rules: []string{"Wren: The woman is an adult in her thirties.", "Wren: She wears a green coat."}}
	for seen, want := range map[string]string{"She has wrinkles.": domain.SeverityWarn, "She looks like a teenager.": domain.SeverityFail} {
		rl.Checks = []RuleCheck{{Rule: 1, Seen: seen, Answer: "no"}, {Rule: 2, Seen: "A red coat.", Answer: "no"}}
		if got := Judge(0, Review{}, rl, adapter.Measurement{}); got[0].Severity != want || got[1].Severity != domain.SeverityFail {
			t.Errorf("%s: %+v", seen, got)
		}
	}
	if got := onlyWords("10 years, it's 40."); got != "ten years its 40" {
		t.Error(got)
	}
}

func TestTidyRuleAnswers(t *testing.T) {
	zero := tidy([]RuleCheck{{0, "a", "yes"}, {1, "b", "no"}, {2, "c", "yes"}}, 3)
	if len(zero) != 3 || zero[1].Rule != 2 || zero[1].Answer != "no" {
		t.Errorf("counted from 0: %+v", zero)
	}
	odd := tidy([]RuleCheck{{0, "?", "no"}, {1, "a", "yes"}, {1, "a", "no"}, {3, "c", "yes"}}, 3)
	if len(odd) != 3 || odd[0].Answer != "cannot_tell" || odd[1].Rule != 3 || odd[2].Rule != 2 || odd[2].Answer != "cannot_tell" {
		t.Errorf("twice and missing: %+v", odd)
	}
	if tidy([]RuleCheck{{1, "a", "yes"}}, 3) != nil {
		t.Error("one answer for three rules was accepted")
	}
}
