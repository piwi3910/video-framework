package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// The watch step asks whether a take shows what was planned. The reviewer looks for things that are built wrong and
// isn't told the plan, so a take in which the hand never picks up the wand passed it.

const (
	watchWidth = 512
	watchMost  = 10 // frames of one cut
)

// Miss is something that the plan says and the picture doesn't show, or shows otherwise.
type Miss struct {
	Planned  string `json:"planned"`
	Seen     string `json:"seen"`
	Kind     string `json:"kind"`     // action | light | look
	Weight   string `json:"weight"`   // story | small
	Cut      int    `json:"cut"`      // from 1; 0 in a shot without cuts
	Repeated bool   `json:"repeated"` // a second look says the same
}
type Watch struct {
	Seen   []string  `json:"seen"`  // per cut
	Light  []float64 `json:"light"` // how bright each cut is, from 0 to 100
	Misses []Miss    `json:"misses"`
}

// framesBetween takes n stills, evenly spread over a part of a video.
func (p *Pipeline) framesBetween(ctx context.Context, f domain.AssetFile, from, to float64, n, width int) ([]adapter.Blob, error) {
	if isPicture(&f) {
		return p.blobs([]domain.AssetFile{f})
	}
	dir, err := os.MkdirTemp("", "studio-watch-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	d := max(to-from, 0.1)
	if err := run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file", "-ss", fmt.Sprintf("%.3f", from), "-t", fmt.Sprintf("%.3f", d), "-i", "file:"+p.S.Abs(f),
		"-vf", fmt.Sprintf("fps=%.4f:round=up,scale='min(%d,iw)':-2", float64(n)/d, width), "-frames:v", fmt.Sprint(n), "-q:v", "3", filepath.Join(dir, "%03d.jpg")); err != nil {
		return nil, fmt.Errorf("take frames from the video: %w", err)
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*.jpg"))
	slices.Sort(names)
	out := []adapter.Blob{}
	for _, x := range names {
		b, err := os.ReadFile(x)
		if err != nil {
			return nil, err
		}
		out = append(out, adapter.Blob{Mime: "image/jpeg", Data: b})
	}
	if len(out) == 0 {
		return nil, errors.New("the video has no frames there")
	}
	return out, nil
}

// cutTimes lists when each cut of a take starts, and at the end how long the take is. The recorded lines can move cuts.
func (p *Pipeline) cutTimes(ctx context.Context, k domain.Take) ([]float64, error) {
	b, err := p.stepOutput(ctx, k.ID, "voice")
	if err != nil {
		return nil, err
	}
	var said struct {
		Cuts []float64 `json:"cuts"`
	}
	if err := json.Unmarshal(b, &said); err != nil {
		return nil, err
	}
	end := k.Spec.DurationS
	if !isPicture(k.Media) {
		c, err := probe(ctx, p.S.Abs(*k.Media))
		if err != nil {
			return nil, err
		}
		end = c.seconds()
	}
	at := said.Cuts
	if len(at) != max(1, len(k.Spec.Cuts)) {
		at = []float64{0}
		for i, sum := 0, 0.0; i+1 < len(k.Spec.Cuts); i++ {
			sum += k.Spec.Cuts[i].Seconds
			at = append(at, sum)
		}
	}
	return append(slices.Clone(at), end), nil
}

const (
	watchSee = "You see frames of one uncut piece of film, in order. Say in three to six plain sentences what happens in it. Name every hand you see and what it does, everything that is picked up, put down, held, opened or closed, where people look, and what differs between the first and the last frame. Then say where the light comes from, and whether it looks like day or night. Describe only what is in the frames."
	watchAsk = `You compare film with its plan, like a script supervisor on set. You see frames of one uncut piece, in order. They are half a second apart, and the piece is part of a longer shot.
List under misses what the plan says and these frames don't show, or show otherwise:
- kind "action": something a person does or something that happens to a thing.
- kind "light": the time of day, or which light source is the main one, is clearly another than planned. Only say this when the plan names it.
- kind "look": clothes, hair or things clearly differ from the plan.
weight is "story" only when the rest of the shot builds on it: who comes in or leaves, who takes, gives, holds or puts down an important thing, what opens, closes, breaks, lights up or goes out, who touches whom.
weight is "small" for everything else: sitting or standing, how fast, how carefully, with which hand, in which direction, where eyes look, a blink, a swallow, a sigh, a trembling, and everything that may happen outside the frame. An action that happens in part or a bit differently is small too, as long as its result is there. So is a state that the plan has from the start and that is only reached in the course of the piece.
Never list feelings, sounds, camera moves, framing or taste. When everything is there, misses is empty.`
)

func (p *Pipeline) watch(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	if l.take.Media == nil {
		return res, queue.Permanent{Err: errors.New("this take has no video")}
	}
	out, err := p.compare(ctx, r, l)
	return queue.Result{Output: out}, err
}

// compare looks at every cut of a take with its plan at hand.
func (p *Pipeline) compare(ctx context.Context, r queue.Run, l loaded) (res Watch, err error) {
	at, err := p.cutTimes(ctx, l.take)
	if err != nil {
		return
	}
	cuts := l.take.Spec.Cuts
	if len(cuts) == 0 {
		cuts = []domain.Cut{{Framing: l.take.Spec.Framing, Action: l.take.Spec.Action}}
	}
	s := typ("string")
	out := Watch{Seen: []string{}, Misses: []Miss{}}
	for i, c := range cuts {
		from, to := at[i]+0.05, at[i+1]-0.05
		fr, err := p.framesBetween(ctx, *l.take.Media, from, to, min(watchMost, max(4, int(math.Ceil((to-from)*2)))), watchWidth)
		if err != nil {
			return res, err
		}
		// First without the plan: told what to expect, a model sees it.
		ll := l
		ll.agent.Instructions = "You watch film closely and describe it plainly."
		seen, err := chat[struct {
			Seen string `json:"seen"`
		}](ctx, ll, adapter.ChatRequest{Images: fr, User: watchSee, Schema: obj(map[string]any{"seen": s})})
		if err != nil {
			return res, err
		}
		out.Seen = append(out.Seen, seen.Seen)
		out.Light = append(out.Light, brightness(fr))
		got, err := chat[struct {
			Misses []Miss `json:"misses"`
		}](ctx, ll, adapter.ChatRequest{Images: fr, User: fmt.Sprintf("%s\n\nThe whole shot, only so that you know the story: %s\nThe rest of it happens in other pieces. Never list something from it that the plan of this piece doesn't say.\n\nThe plan of this piece:\npicture: %s\naction: %s\n\nSomebody who didn't know the plan saw this:\n%s", watchAsk, l.take.Spec.Action, c.Framing, c.Action, seen.Seen),
			Schema: inOrder{{"misses", arr(inOrder{{"planned", s}, {"seen", s}, {"kind", enum("action", "light", "look")}, {"weight", enum("story", "small")}})}}})
		if err != nil {
			return res, err
		}
		wrong, err := p.facts(ctx, ll, fr, l.take.Spec.Action, c)
		if err != nil {
			return res, err
		}
		for _, m := range append(got.Misses, wrong...) {
			m.Cut = 0
			if len(l.take.Spec.Cuts) > 0 {
				m.Cut = i + 1
			}
			if m.Weight == "story" && !m.Repeated { // a second, separate look at this one thing
				m.Repeated, err = p.lookAgain(ctx, ll, fr, m)
				if err != nil {
					return res, err
				}
			}
			out.Misses = append(out.Misses, m)
		}
		r.Progress(float64(i+1)/float64(len(cuts)), "")
	}
	return out, nil
}

// facts takes the plan of a cut apart and checks each thing by itself. Asked about "the wand hovers above the tiny
// blue flame" as a whole, the model saw a wand and a flame and was content, while the flame was large and yellow.
func (p *Pipeline) facts(ctx context.Context, l loaded, fr []adapter.Blob, shot string, c domain.Cut) (out []Miss, err error) {
	s := typ("string")
	plan, err := chat[struct {
		Facts []struct {
			Fact     string `json:"fact"`
			Opposite string `json:"opposite"`
		} `json:"facts"`
	}](ctx, l, adapter.ChatRequest{User: fmt.Sprintf("The plan of one piece of a film shot.\nThe whole shot, only so that you know the story: %s\nThis piece, picture: %s\nThis piece, action: %s\n\nWhat must be true in the last picture of this piece for the story to work? Use only what the action of this piece says, because the rest of the shot happens in other pieces. Write one to four facts about people and things, the most important first. Each fact is one short sentence about one property that a still picture can show: where a person or thing is, who holds it, whether it touches something, whether it is open, lit, broken, large or tiny, and its colour when the plan names it. Split what the plan says in one breath: \"the wand hovers above the tiny blue flame\" is three facts. For each one give the opposite, the picture that would tell another story. Leave out light in the room, faces, looks, small gestures, camera and framing.", shot, c.Framing, c.Action),
		Schema: inOrder{{"facts", arr(inOrder{{"fact", s}, {"opposite", s}})}}})
	if err != nil || len(plan.Facts) == 0 {
		return nil, err
	}
	fs := plan.Facts[:min(4, len(plan.Facts))]
	last := fr[max(0, len(fr)-3):]
	q := strings.Builder{}
	for i, f := range fs {
		fmt.Fprintf(&q, "%d. A: %s B: %s\n", i+1, sentence(f.Fact), sentence(f.Opposite))
	}
	type answer struct {
		Number int    `json:"number"`
		Seen   string `json:"seen"`
		Which  string `json:"which"`
	}
	ask := func() (map[int]answer, error) {
		got, err := chat[struct {
			Answers []answer `json:"answers"`
		}](ctx, l, adapter.ChatRequest{Images: last, User: "The last pictures of a piece of film, about half a second apart. For each number, describe that person or thing as it is in the last picture: its place, size and colour. Then say which sentence fits the last picture better: A, B, or \"unclear\" when it is outside the picture, too small or in between.\n" + q.String(),
			Schema: inOrder{{"answers", arr(inOrder{{"number", typ("integer")}, {"seen", s}, {"which", enum("A", "B", "unclear")}})}}})
		m := map[int]answer{}
		for _, a := range got.Answers {
			m[a.Number] = a
		}
		return m, err
	}
	first, err := ask()
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(slices.Collect(maps.Values(first)), func(a answer) bool { return a.Which == "B" }) {
		return nil, nil
	}
	second, err := ask() // one answer in four changed when the same take was asked about again
	if err != nil {
		return nil, err
	}
	for n := range len(fs) {
		a := first[n+1]
		if a.Which != "B" || second[n+1].Which != "B" {
			continue
		}
		f := fs[a.Number-1]
		m := Miss{Planned: "At the end: " + f.Fact, Seen: a.Seen, Kind: "action", Weight: "story", Repeated: true}
		if len(a.Seen) < 5 { // it only names the letter
			m.Seen = f.Opposite
		}
		if trivial.MatchString(f.Fact) || unseen.MatchString(a.Seen) {
			m.Weight, m.Repeated = "small", false
		}
		out = append(out, m)
	}
	return
}

// The model is told to leave these out and lists them anyway. No film is made again for them.
var (
	trivial = regexp.MustCompile(`(?i)\b((right|left|other) hand|(right|left) side|side of the frame|mouth|lips|gaze|looks?|looking|eyes?|faces|facing|heads?|chin|shoulders?|expression|points (at|to|toward|towards|away)|pointing|stands?|standing|sits?|sitting|light|lighting|candlelight)\b`)
	unseen  = regexp.MustCompile(`(?i)\b(not visible|no \w+( \w+){0,4} (is )?visible|isn't visible|out of (the )?(frame|picture)|outside the (frame|picture))\b`)
)

// lookAgain asks one question about one claim, and wants to hear what speaks for the take first.
func (p *Pipeline) lookAgain(ctx context.Context, l loaded, fr []adapter.Blob, m Miss) (bool, error) {
	x, err := chat[struct {
		For     string `json:"for"`
		Against string `json:"against"`
		Shown   string `json:"shown"`
	}](ctx, l, adapter.ChatRequest{Images: fr, User: fmt.Sprintf("Frames of one piece of film, in order. The plan: %q. First say what in the frames fits it, then what speaks against it. Then answer: would a viewer understand that this is shown? What counts is the result: a door that ends up open was opened, also when nobody touches its bolt. Looking at something outside the frame is shown when the eyes move there. A state that is reached in the course of the piece is shown, also when the plan has it from the start. Answer no only when neither the action nor its result can be seen in any frame.", m.Planned),
		Schema: inOrder{{"for", typ("string")}, {"against", typ("string")}, {"shown", enum("yes", "partly", "no")}}})
	return x.Shown == "no", err
}

// brightness is how bright pictures are on average, from 0 to 100. A model asked whether shots fit together didn't
// notice that one was lit like day. In the same film, neighbours that fit differed by 3 to 7, and this one by 12.
func brightness(bs []adapter.Blob) float64 {
	sum, n := 0.0, 0.0
	for _, b := range bs {
		img, _, err := image.Decode(bytes.NewReader(b.Data))
		if err != nil {
			continue
		}
		r := img.Bounds()
		for y := r.Min.Y; y < r.Max.Y; y += 4 {
			for x := r.Min.X; x < r.Max.X; x += 4 {
				g := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
				sum, n = sum+float64(g.Y)/2.55, n+1
			}
		}
	}
	if n == 0 {
		return 0
	}
	return math.Round(sum/n*10) / 10
}

// watched turns the misses into findings.
func watched(w Watch) []domain.Finding {
	out := []domain.Finding{}
	for _, m := range w.Misses {
		sev, where := domain.SeverityWarn, ""
		if m.Weight == "story" && m.Repeated && m.Kind != "light" {
			sev = domain.SeverityFail
		}
		if m.Cut > 0 {
			where = fmt.Sprintf("Cut %d. ", m.Cut)
		}
		out = append(out, domain.Finding{Code: "W-" + strings.ToUpper(m.Kind), Severity: sev, Source: "script supervisor", Detail: fmt.Sprintf("%sPlanned: %s Seen: %s", where, sentence(m.Planned), sentence(m.Seen))})
	}
	return out
}

// CheckAgain compares a finished take with its plan once more, without changing anything.
func (p *Pipeline) CheckAgain(t *store.T, takeID string) (domain.Job, error) {
	k, err := t.Take(takeID)
	if err != nil {
		return domain.Job{}, err
	}
	if k.Media == nil {
		return domain.Job{}, domain.Busy("This take has no video.")
	}
	s, err := t.Shot(k.ShotID)
	if err != nil {
		return domain.Job{}, err
	}
	proj, err := t.ShotProject(s.ID)
	if err != nil {
		return domain.Job{}, err
	}
	a, err := t.AgentFor(proj.ID, domain.RoleReviewer)
	if err != nil {
		return domain.Job{}, err
	}
	if a.ModelID == nil {
		return domain.Job{}, domain.Busy("The Reviewer agent has no model yet. Choose one under Agents and models.")
	}
	return t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, TakeID: k.ID, Type: "watch", Agent: domain.RoleReviewer, Title: fmt.Sprintf("Compare with the plan: %s, take %d", s.Title, k.Number), Priority: quickFirst, Input: map[string]any{"again": true}})
}
