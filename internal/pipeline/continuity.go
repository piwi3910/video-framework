package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// Continuity compares the shots of an episode with each other. Every shot can be right by itself, and still one of
// them is lit like noon between two that play at night.

const (
	groupMost  = 5 // shots looked at together; the next group starts with the last shot of this one
	groupWidth = 448
)

type continuityInput struct {
	EpisodeID string   `json:"episode_id"`
	Takes     []string `json:"takes"` // in playing order
}

// Break is a place where two shots don't belong together.
type Break struct {
	Shot    string `json:"shot"` // id of the shot to change
	Other   string `json:"other"`
	Kind    string `json:"kind"`
	Problem string `json:"problem"`
	Should  string `json:"should"` // how it has to look
	Sure    bool   `json:"sure"`   // two pictures side by side say the same
}

// Continuity queues a comparison of these takes, or of the ones an export would use.
func (p *Pipeline) Continuity(t *store.T, episodeID string, takes []string, w When) (domain.Job, error) {
	e, err := t.Episode(episodeID)
	if err != nil {
		return domain.Job{}, err
	}
	a, err := t.AgentFor(e.ProjectID, domain.RoleReviewer)
	if err != nil {
		return domain.Job{}, err
	}
	if a.ModelID == nil {
		return domain.Job{}, domain.Busy("The Reviewer agent has no model yet. Choose one under Agents and models.")
	}
	if len(takes) == 0 {
		shots, err := t.EpisodeShots(episodeID)
		if err != nil {
			return domain.Job{}, err
		}
		for _, s := range shots {
			if s.TakeID != "" {
				takes = append(takes, s.TakeID)
			}
		}
	}
	if len(takes) < 2 {
		return domain.Job{}, domain.Busy("There are no two shots with a take to compare yet.")
	}
	for _, id := range takes {
		k, err := t.Take(id)
		if err != nil {
			return domain.Job{}, err
		}
		s, err := t.Shot(k.ShotID)
		if err != nil {
			return domain.Job{}, err
		}
		if s.EpisodeID != episodeID || k.Media == nil {
			return domain.Job{}, domain.Bad("Take %d of %q can't be compared.", k.Number, s.Title)
		}
	}
	return t.Enqueue(store.NewJob{ProjectID: e.ProjectID, Type: "continuity", Agent: domain.RoleReviewer, Title: fmt.Sprintf("Compare the shots: episode %d, %s", e.Number, e.Title), Priority: w.Priority, Input: continuityInput{episodeID, takes}})
}

type still struct {
	shot     domain.Shot
	scene    domain.Scene
	cut      int
	framing  string
	blob     adapter.Blob
	position int // in the list of shots
}

const continuityAsk = `You are the script supervisor of a film. The pictures are in the order of the film. They were made separately, and they must look like one film.
Look for pictures that a viewer would not believe to be from the same story moment as their neighbours:
- light: the room is bright like day in one picture and dark or candle-lit in the ones around it, or the main light has another colour
- clothes: somebody wears something else, or a coat is open, torn or missing, without a reason
- hair or face: another person, another hair length or colour
- thing: an object has another shape or colour
- place: the room has other walls, windows or furniture
Another camera position, distance, sharpness or facial expression is normal. A change that the text of the shots explains is normal: a new scene, a door that opens, a flame that shrinks. Something that is only outside the frame is not missing.
For each problem name the picture that has to change, which is the one that differs from the others and from its text, a picture it doesn't fit to, what is wrong, and in should how the first one has to look. Leave the list empty when the pictures belong together.`

func (p *Pipeline) continuity(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in continuityInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	type entry struct {
		take   domain.Take
		shot   domain.Shot
		scene  domain.Scene
		places []string
		props  []prop
	}
	es := []entry{}
	err = p.S.Do(ctx, func(t *store.T) error {
		for _, id := range in.Takes {
			k, err := t.Take(id)
			if err != nil {
				return err
			}
			s, err := t.Shot(k.ShotID)
			if err != nil {
				return err
			}
			c, err := t.Scene(s.SceneID)
			if err != nil {
				return err
			}
			refs, err := refsOf(t, s)
			if err != nil {
				return err
			}
			es = append(es, entry{k, s, c, placesOf(refs), propsOf(refs)})
		}
		return nil
	})
	if err != nil {
		return
	}
	pics, views := []still{}, []view{}
	light := make([]float64, len(es)) // how bright each shot is
	for n, e := range es {
		if e.take.Media == nil {
			return res, queue.Permanent{Err: fmt.Errorf("the take of %q has no video any more", e.shot.Title)}
		}
		at, err := p.cutTimes(ctx, e.take)
		if err != nil {
			return res, err
		}
		for i := range len(at) - 1 {
			some, err := p.framesBetween(ctx, *e.take.Media, at[i]+0.05, at[i+1]-0.05, 4, 128)
			if err != nil {
				return res, err
			}
			light[n] += brightness(some) * (at[i+1] - at[i]) / at[len(at)-1]
			mid := (at[i] + at[i+1]) / 2
			b, err := p.framesBetween(ctx, *e.take.Media, mid, mid+0.2, 1, groupWidth)
			if err != nil {
				return res, err
			}
			x := still{shot: e.shot, scene: e.scene, cut: i + 1, framing: e.take.Spec.Framing, blob: b[0], position: n}
			if len(e.take.Spec.Cuts) > 0 {
				x.framing = e.take.Spec.Cuts[i].Framing + ". " + e.take.Spec.Cuts[i].Action
			}
			pics = append(pics, x)
			if b, err = p.framesBetween(ctx, *e.take.Media, mid, mid+0.2, 1, looseWidth); err != nil {
				return res, err
			}
			views = append(views, view{still: x, big: b[0], places: e.places, props: e.props})
		}
	}
	l.agent.Instructions = ""
	s := typ("string")
	out := []Break{}
	for from := 0; from < len(es)-1; from += groupMost - 1 {
		group := []still{}
		for _, x := range pics {
			if x.position >= from && x.position < from+groupMost {
				group = append(group, x)
			}
		}
		var q strings.Builder
		q.WriteString(continuityAsk + "\n\n")
		images := []adapter.Blob{}
		for i, x := range group {
			fmt.Fprintf(&q, "Picture %d: scene %d (%s), shot %q: %s\n", i+1, x.scene.Number, x.scene.Title, x.shot.Title, x.framing)
			images = append(images, x.blob)
		}
		got, err := chat[struct {
			Problems []struct {
				Picture int    `json:"picture"`
				Other   int    `json:"other"`
				Kind    string `json:"kind"`
				Problem string `json:"problem"`
				Should  string `json:"should"`
			} `json:"problems"`
		}](ctx, l, adapter.ChatRequest{Images: images, User: q.String(), Schema: obj(map[string]any{"problems": arr(inOrder{
			{"picture", typ("integer")}, {"other", typ("integer")}, {"kind", enum("light", "clothes", "hair", "face", "thing", "place")}, {"problem", s}, {"should", s}})})})
		if err != nil {
			return res, err
		}
		for _, b := range got.Problems {
			if b.Picture < 1 || b.Picture > len(group) || b.Other < 1 || b.Other > len(group) {
				continue
			}
			x, y := group[b.Picture-1], group[b.Other-1]
			if x.shot.ID == y.shot.ID { // the cuts of a shot come from one clip
				continue
			}
			if slices.ContainsFunc(out, func(o Break) bool { return o.Shot == x.shot.ID && o.Kind == b.Kind && o.Sure }) {
				continue
			}
			k := Break{Shot: x.shot.ID, Other: y.shot.ID, Kind: b.Kind, Problem: b.Problem, Should: b.Should}
			if k.Sure, err = p.sideBySide(ctx, l, x, y, b.Kind); err != nil {
				return res, err
			}
			out = append(out, k)
		}
		r.Progress(float64(min(from+groupMost, len(es)))/float64(len(es)), "")
	}
	before, err := p.earlierLooks(ctx, l.project.ID)
	if err != nil {
		return
	}
	for i, b := range out {
		if b.Sure && fittedBefore(before, in.Takes, slices.IndexFunc(es, func(e entry) bool { return e.shot.ID == b.Shot }), slices.IndexFunc(es, func(e entry) bool { return e.shot.ID == b.Other }), b) {
			out[i].Sure = false
		}
	}
	things, err := p.loose(ctx, l, views)
	if err != nil {
		return
	}
	out = append(out, things...)
	for n := 1; n < len(es); n++ {
		if d := light[n] - light[n-1]; d < lightJump && d > -lightJump {
			continue
		}
		odd, err := p.wrongLight(ctx, l, pics, n, light)
		if err != nil {
			return res, err
		}
		if odd < 0 {
			continue // the story explains it
		}
		other := 2*n - 1 - odd
		how := "brighter"
		if light[odd] < light[other] {
			how = "darker"
		}
		same := func(o Break) bool { return o.Shot == es[odd].shot.ID && o.Kind == "light" }
		out = append(slices.DeleteFunc(out, same), Break{Shot: es[odd].shot.ID, Other: es[other].shot.ID, Kind: "light", Sure: true,
			Problem: fmt.Sprintf("It is much %s than %q next to it: %.0f against %.0f of 100.", how, es[other].shot.Title, light[odd], light[other]),
			Should:  fmt.Sprintf("As bright as %q, with the light that its own text names.", es[other].shot.Title)})
	}
	return queue.Result{Output: map[string]any{"breaks": out, "light": light, "on_surfaces": noted(views)}}, nil
}

// lightJump is how much brighter one shot may be than the next, in percent. In our own film the shots that fit
// differed by at most 8, and one that was lit like day in the middle of the night by 13.
const lightJump = 9.5

// wrongLight finds out which of two shots has other light than its text says: n-1, n, or -1 for neither.
func (p *Pipeline) wrongLight(ctx context.Context, l loaded, pics []still, n int, light []float64) (int, error) {
	images, q, count := []adapter.Blob{}, strings.Builder{}, 0
	for side, k := range []int{n - 1, n} {
		fmt.Fprintf(&q, "\nShot %s, brightness %.0f of 100:\n", []string{"A", "B"}[side], light[k])
		for _, x := range pics {
			if x.position == k {
				count++
				fmt.Fprintf(&q, "Picture %d: %s\n", count, x.framing)
				images = append(images, x.blob)
			}
		}
	}
	a, err := chat[struct {
		A     string `json:"light_in_a"`
		AText string `json:"text_of_a"`
		AFits bool   `json:"a_fits_its_text"`
		B     string `json:"light_in_b"`
		BText string `json:"text_of_b"`
		BFits bool   `json:"b_fits_its_text"`
	}](ctx, l, adapter.ChatRequest{Images: images, User: "Two shots that follow each other in a film." + q.String() +
		"\nJudge each shot by itself. light_in: what lights the faces and walls in its pictures, how far into the room one can see, and whether it looks like day or night. text_of: what its text says should light it. fits: false when the faces or walls are lit evenly by something else than what the text names as the main light, for example a room as clear as by day around one candle.",
		Schema: inOrder{{"light_in_a", typ("string")}, {"text_of_a", typ("string")}, {"a_fits_its_text", typ("boolean")}, {"light_in_b", typ("string")}, {"text_of_b", typ("string")}, {"b_fits_its_text", typ("boolean")}}})
	if err != nil || a.AFits && a.BFits {
		return -1, err
	}
	if a.AFits != a.BFits {
		if a.BFits {
			return n - 1, nil
		}
		return n, nil
	}
	mid := slices.Sorted(slices.Values(light))[len(light)/2] // neither fits: the one that is further from the rest
	if math.Abs(light[n-1]-mid) > math.Abs(light[n]-mid) {
		return n - 1, nil
	}
	return n, nil
}

var sideAsk = map[string]string{
	"light":   "Compare only the light: how bright the room is, whether it looks like day or night, and which light source leads. The camera stands elsewhere, so shadows may fall differently.",
	"clothes": "Compare only the clothes of the same person. Parts outside the frame don't count.",
	"hair":    "Compare only the hair of the same person: length, colour, how it is worn. Wet, wind and light may differ.",
	"face":    "Compare only the faces of the same person. Is it the same person? Light, angle and expression may differ.",
	"thing":   "Compare only the objects that are in both pictures.",
	"place":   "Compare only the room: walls, windows, furniture. The camera stands elsewhere.",
}

// sideBySide shows only the two pictures and doesn't repeat the claim.
func (p *Pipeline) sideBySide(ctx context.Context, l loaded, x, y still, kind string) (bool, error) {
	ask, ok := sideAsk[kind]
	if !ok {
		return false, errors.New("unknown kind " + kind)
	}
	a, err := chat[struct {
		First  string `json:"first"`
		Second string `json:"second"`
		Fits   string `json:"fits"`
	}](ctx, l, adapter.ChatRequest{Images: []adapter.Blob{x.blob, y.blob}, User: "Two pictures from one film, a few seconds apart in the story, from different camera positions. " + ask + " Describe this in the first picture, then in the second. Then answer: would a viewer accept both as the same moment?",
		Schema: inOrder{{"first", typ("string")}, {"second", typ("string")}, {"fits", enum("yes", "with doubt", "no")}}})
	return a.Fits == "no", err
}
