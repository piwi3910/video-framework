package adapter

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
)

// Fake is the practice model: it needs no GPU and always answers the same way.
// Its first take of a run fails review, so the repair step can be seen working.
var aboutLine = regexp.MustCompile(`lasts about (\d+) seconds`)

type Fake struct{}

func (Fake) wait(ctx context.Context, m domain.Model, p Progress) error {
	d := time.Duration(optFloat(m, "delay_ms", 0)) * time.Millisecond
	for i := range 10 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d / 10):
		}
		if p != nil && d > 0 {
			p(float64(i+1)/10, "")
		}
	}
	return nil
}

var ruleLine = regexp.MustCompile(`(?m)^(\d+)\. `)
var shotLine = regexp.MustCompile(`(?m)^Shot (\d+\.\d+) `)
var itemLine = regexp.MustCompile(`(?m)^- (\w+): (.+?)(?: — .*)?$`)

func (f Fake) Chat(ctx context.Context, m domain.Model, r ChatRequest) (json.RawMessage, error) {
	if err := f.wait(ctx, m, nil); err != nil {
		return nil, err
	}
	var out any
	switch r.Role {
	case domain.RoleWriter:
		if strings.HasPrefix(r.User, "Compare a script with its brief.") {
			out = map[string]any{"facts": []any{}, "things": []any{}}
			break
		}
		if strings.HasPrefix(r.User, "The idea was: ") {
			out = map[string]any{"viewer_understands": "A coat came back.", "weakest_moment": "none", "notes": []any{}}
			break
		}
		if strings.Contains(r.User, "\nThe idea: ") {
			var secs float64 = 60
			if m := aboutLine.FindStringSubmatch(r.User); m != nil {
				fmt.Sscan(m[1], &secs)
			}
			out = map[string]any{"what_really_happened": "Her brother left ten years ago with their mother's savings, and Mara told everybody that he had died.", "what_each_person_wants": "Mara wants nobody to find out that she lied. Her brother wants his name back.",
				"turning_points": []string{"The coat is his.", "It is still wet.", "He was in the flat a minute ago."}, "title": "The Return", "logline": "Mara finds her brother's coat on her own chair.", "hook": "Mara runs up the stairs with a coat over her arm", "ending": "Somebody knocks from inside the cupboard",
				"characters": []any{map[string]any{"name": "Mara", "look": "a woman of 34 with a narrow face, short copper hair and a small gap between her front teeth", "clothes": "a grey wool jumper, black trousers, white trainers", "voice": "a woman of 34, clear and quick, slightly hoarse"}},
				"places":     []any{map[string]any{"name": "Attic room", "look": "a low attic room of three by four metres, white boards, one round window on the left, an iron bed and a red chair"}, map[string]any{"name": "Hallway", "look": "a narrow hallway with brown floorboards, one bare lamp, a tall white cupboard and a green front door"}},
				"props":      []any{map[string]any{"name": "Old coat", "look": "a long brown coat with one missing button"}},
				"scenes": []any{map[string]any{"title": "The chair", "place": "Attic room", "characters": []string{"Mara"}, "what_happens": "She finds her dead brother's coat on her own chair. It is wet from the rain. She looks for the hole in the lining that only the two of them know, and it is there.", "what_changes": "She knows that he is back.", "seconds": secs / 2},
					map[string]any{"title": "The knock", "place": "Hallway", "characters": []string{"Mara"}, "what_happens": "She calls the police and says that somebody broke in. They ask who. She says that she does not know him. Somebody knocks from inside the cupboard, three times, the way her brother always did.", "what_changes": "She isn't alone.", "seconds": secs / 2}}}
			break
		}
		items, who := []string{}, ""
		for _, x := range itemLine.FindAllStringSubmatch(r.User, -1) {
			items = append(items, x[2])
			if x[1] == domain.KindCharacter && who == "" {
				who = x[2]
			}
		}
		shot := func(title, action, framing, line string) map[string]any {
			d := []any{}
			if who != "" && line != "" {
				d = append(d, map[string]any{"speaker": who, "line": line, "manner": "says quietly"})
			}
			return map[string]any{"title": title, "action": action, "framing": framing, "camera": "The camera holds still.", "sound": "Quiet room tone.", "duration_s": 5, "dialogue": d, "items": items}
		}
		out = map[string]any{"shots": []any{shot("Arrival", "She opens the door and steps inside.", "Wide shot at eye level", ""), shot("The line", "She stops and looks up.", "Close-up at eye level", "I told you I would come back.")}}
	case domain.RoleReviewer:
		if a, ok := practiceWatch(m, r); ok {
			out = a
			break
		}
		if r.CloseUp {
			ok, _ := m.Options["false_alarm"].(bool)
			out = map[string]any{"seen": "a hand", "correctly_formed": ok, "problem": "six fingers"}
			break
		}
		bad := []any{}
		if v, _ := m.Options["fail_first_take"].(bool); v && r.Round == 1 {
			bad = append(bad, map[string]any{"what": "left hand", "where": "lower right", "problem": "six fingers", "frame": 1, "box": []int{600, 600, 800, 800}})
		}
		n := 1
		if v, ok := m.Options["people"].(float64); ok {
			n = int(v)
		}
		out = map[string]any{"people_count": n, "people": []any{}, "clothes": "a navy jacket that ends at the waist", "readable_text": []any{}, "malformed": bad, "sudden_changes": []any{}}
	case domain.RoleRuleChecker:
		c := []any{}
		for _, x := range ruleLine.FindAllStringSubmatch(r.User, -1) {
			var n int
			fmt.Sscan(x[1], &n)
			c = append(c, map[string]any{"rule": n, "seen": "it is as described", "answer": "yes"})
		}
		out = map[string]any{"checks": c}
	case domain.RoleComposer:
		out = map[string]any{"style": "Quiet cinematic underscore", "instruments": "felt piano, soft strings, low synth pad", "bpm": 72, "key": "D minor", "mood_curve": "Starts still and uneasy, grows a little warmer, ends open.", "mix": "Soft and dark, with room for voices."}
	case domain.RoleSetBuilder:
		return json.RawMessage(practiceSet), nil
	case domain.RoleRepair:
		if strings.Contains(r.User, "\nThe author's version:\n") {
			out = map[string]any{"events": []any{}, "invented": "none"}
			break
		}
		if strings.Contains(r.User, "\nMistakes:\n") {
			at := strings.LastIndex(r.User, "\naction: ")
			old, _, _ := strings.Cut(r.User[at+9:], "\n")
			out = map[string]any{"why": "It has to be seen clearly.", "changes": []any{map[string]any{"cut": 0, "field": "action", "value": old + ", in plain sight"}, map[string]any{"cut": 0, "field": "framing", "value": "Medium shot, in plain sight by one lamp"}}}
			break
		}
		out = map[string]any{"field": "framing", "value": "Close-up at eye level, hands resting on the table", "why": "Keeps both hands still and in view."}
	case domain.RoleChat:
		if strings.Contains(r.User, "cover_frame") {
			out = map[string]any{"titles": []string{"Who sat in her chair?", "The coat is still wet", "He was here a minute ago"}, "description": "Somebody came back. What would you do?", "tiktok": "She told everybody he was dead.", "instagram": "Look at the coat.",
				"hashtags": []string{"shortdrama", "#mystery", "#brother s"}, "cover_text": "He came back", "cover_frame": len(r.Images)}
			break
		}
		c := []any{}
		if m := shotLine.FindStringSubmatch(r.User); m != nil {
			c = append(c, map[string]any{"op": "edit_shot", "shot": m[1], "field": "framing", "value": "Close-up at eye level"})
		} else if strings.Contains(r.User, "about the library item") {
			c = append(c, map[string]any{"op": "describe", "value": "A navy work jacket that ends at the waist"})
		}
		out = map[string]any{"reply": fmt.Sprintf("I looked at %d pictures. A closer view would help here.", len(r.Images)), "changes": c}
	default:
		return nil, fmt.Errorf("the practice model has no answer for %s", r.Role)
	}
	return json.Marshal(out)
}

// practiceWatch answers the script supervisor's questions. The option miss names something that a draft doesn't show
// until the wording says "in plain sight", and the option odd_shot is a shot that doesn't fit to the others until then.
func practiceWatch(m domain.Model, r ChatRequest) (any, bool) {
	miss, _ := m.Options["miss"].(string)
	odd, _ := m.Options["odd_shot"].(string)
	switch {
	case strings.Contains(r.User, "one uncut piece of film"):
		return map[string]any{"seen": "A woman looks up."}, true
	case strings.Contains(r.User, "the empty room the scene plays in"):
		return map[string]any{"behind": "a wall", "room": "a wall", "which": "same"}, true
	case strings.Contains(r.User, "surfaces: the tables"):
		return map[string]any{"surfaces": []any{}, "things": []any{}}, true
	case strings.Contains(r.User, "must be true in the last picture"):
		return map[string]any{"facts": []any{}}, true
	case strings.Contains(r.User, "\nThe plan of this piece:\n"):
		ms := []any{}
		if miss != "" && strings.Contains(r.User, miss) && !strings.Contains(r.User, "in plain sight") {
			ms = append(ms, map[string]any{"planned": miss, "seen": "nothing of it", "kind": "action", "weight": "story"})
		}
		return map[string]any{"misses": ms}, true
	case strings.Contains(r.User, "Then answer: would a viewer understand"):
		return map[string]any{"for": "", "against": "", "shown": "no"}, true
	case strings.Contains(r.User, "does a viewer who follows the story notice"):
		return map[string]any{"where": "", "looks": "", "notices": "yes"}, true
	case strings.Contains(r.User, "script supervisor of a film"):
		ps := []any{}
		for i, l := range strings.Split(r.User[strings.Index(r.User, "\n\n"):], "\n")[2:] {
			if odd != "" && strings.Contains(l, fmt.Sprintf("shot %q", odd)) && !strings.Contains(l, "in plain sight") {
				other := i // the picture before
				if i == 0 {
					other = 2
				}
				ps = append(ps, map[string]any{"picture": i + 1, "other": other, "kind": "light", "problem": "It is day.", "should": "It is night."})
			}
		}
		return map[string]any{"problems": ps}, true
	case strings.Contains(r.User, "would a viewer accept both"):
		return map[string]any{"first": "day", "second": "night", "fits": "no"}, true
	}
	return nil, false
}

func (f Fake) Media(ctx context.Context, m domain.Model, r MediaRequest, _ string, p Progress) (Blob, error) {
	if err := f.wait(ctx, m, p); err != nil {
		return Blob{}, err
	}
	switch r.Kind {
	case "sound":
		return Blob{Mime: "audio/wav", Data: tone(float64(r.Frames) / 24)}, nil
	case "upscale":
		return r.Videos[0], nil
	}
	if r.Kind == "speech" {
		return Blob{Mime: "audio/wav", Data: tone(0.3 * float64(len(strings.Fields(r.Prompt))))}, nil
	}
	if r.Kind == "music" {
		return Blob{Mime: "audio/wav", Data: chords(r.Seconds, r.Seed)}, nil
	}
	h := fnv.New32a()
	fmt.Fprint(h, r.Prompt, r.Seed)
	s := h.Sum32()
	w, ht := max(r.Width/4, 16), max(r.Height/4, 16)
	img := image.NewRGBA(image.Rect(0, 0, w, ht))
	base := color.RGBA{uint8(40 + s%80), uint8(50 + s>>8%80), uint8(80 + s>>16%100), 255}
	cx, cy, rad := w/2+int(s%40)-20, ht*2/5, ht/6
	for y := range ht {
		for x := range w {
			c := base
			dx, dy := x-cx, y-cy
			switch {
			case dx*dx+dy*dy < rad*rad: // head
				c = color.RGBA{214, 180, 156, 255}
			case y > cy+rad && dx*dx < (y-cy)*(y-cy)/2: // shoulders
				c = color.RGBA{38, 58, 96, 255}
			case y > ht*4/5:
				c = color.RGBA{base.R / 2, base.G / 2, base.B / 2, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return Blob{}, err
	}
	return Blob{Mime: "image/png", Data: b.Bytes()}, nil
}

// Measure finds nothing wrong, and reports no numbers because it measured nothing.
func (f Fake) Measure(ctx context.Context, m domain.Model, _ MeasureRequest) (Measurement, error) {
	return Measurement{Measured: map[string]any{}, Findings: []domain.Finding{}}, f.wait(ctx, m, nil)
}

func (Fake) Test(context.Context, domain.Model) (string, error) {
	return strings.TrimSpace("The practice model is ready. It makes placeholder pictures, not real renders."), nil
}

const rate = 24000

// tone is a WAV file that stands in for a spoken line.
func tone(seconds float64) []byte {
	return wav(int(seconds*rate), func(at float64) float64 { return 0.18 * math.Sin(2*math.Pi*220*at) })
}

// chords is a WAV file that stands in for music: four slow chords, again and again.
func chords(seconds float64, seed int64) []byte {
	const bar = 4.0
	up := math.Pow(2, float64(seed%5)/12) // so two tracks don't sound the same
	roots := [][]float64{{146.8, 174.6, 220}, {116.5, 146.8, 174.6}, {130.8, 164.8, 196}, {110, 138.6, 164.8}}
	return wav(int(seconds*rate), func(at float64) float64 {
		n, in := int(at/bar), math.Mod(at, bar)
		loud := min(1, in/0.4) * min(1, (bar-in)/0.6)
		sum := 0.0
		for _, f := range roots[n%len(roots)] {
			sum += math.Sin(2*math.Pi*f*up*at) + 0.3*math.Sin(4*math.Pi*f*up*at)
		}
		return 0.08 * loud * sum
	})
}

func wav(n int, sample func(at float64) float64) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF")
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	le(uint32(36 + 2*n))
	b.WriteString("WAVEfmt ")
	le(uint32(16))
	le([]uint16{1, 1})
	le([]uint32{rate, 2 * rate})
	le([]uint16{2, 16})
	b.WriteString("data")
	le(uint32(2 * n))
	for i := range n {
		le(int16(32767 * sample(float64(i)/rate)))
	}
	return b.Bytes()
}
