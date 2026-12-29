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
var itemLine = regexp.MustCompile(`(?m)^- (\w+): (.+)$`)

func (f Fake) Chat(ctx context.Context, m domain.Model, r ChatRequest) (json.RawMessage, error) {
	if err := f.wait(ctx, m, nil); err != nil {
		return nil, err
	}
	var out any
	switch r.Role {
	case domain.RoleWriter:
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
	case domain.RoleSetBuilder:
		return json.RawMessage(practiceSet), nil
	case domain.RoleRepair:
		out = map[string]any{"field": "framing", "value": "Close-up at eye level, hands resting on the table", "why": "Keeps both hands still and in view."}
	case domain.RoleChat:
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

func (f Fake) Media(ctx context.Context, m domain.Model, r MediaRequest, _ string, p Progress) (Blob, error) {
	if err := f.wait(ctx, m, p); err != nil {
		return Blob{}, err
	}
	switch r.Kind {
	case "sound":
		return Blob{"audio/wav", tone(float64(r.Frames) / 24)}, nil
	case "upscale":
		return r.Videos[0], nil
	}
	if r.Kind == "speech" {
		return Blob{"audio/wav", tone(0.3 * float64(len(strings.Fields(r.Prompt))))}, nil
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
	return Blob{"image/png", b.Bytes()}, nil
}

// Measure finds nothing wrong, and reports no numbers because it measured nothing.
func (f Fake) Measure(ctx context.Context, m domain.Model, _ MeasureRequest) (Measurement, error) {
	return Measurement{Measured: map[string]any{}, Findings: []domain.Finding{}}, f.wait(ctx, m, nil)
}

func (Fake) Test(context.Context, domain.Model) (string, error) {
	return strings.TrimSpace("The practice model is ready. It makes placeholder pictures, not real renders."), nil
}

// tone is a WAV file that stands in for a spoken line.
func tone(seconds float64) []byte {
	const rate = 24000
	n := int(seconds * rate)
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
		le(int16(6000 * math.Sin(2*math.Pi*220*float64(i)/rate)))
	}
	return b.Bytes()
}
