package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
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
	Kind     string `json:"kind"` // action | light | look
	Serious  bool   `json:"serious"`
	Cut      int    `json:"cut"`      // from 1; 0 in a shot without cuts
	Repeated bool   `json:"repeated"` // a second look says the same
}
type Watch struct {
	Seen   []string `json:"seen"` // per cut
	Misses []Miss   `json:"misses"`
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
	watchAsk = `You compare film with its plan, like a script supervisor on set. You see frames of one uncut piece, in order.
List under misses what the plan says and these frames don't show, or show otherwise:
- kind "action": something a person does or something that happens to a thing. An action that happens in part, or a bit differently, is fine as long as the viewer understands it. The frames are half a second apart, so a blink, a swallow, a breath or a trembling can be missing in them: never list those.
- kind "light": the time of day, or which light source is the main one, is clearly another than planned. Only say this when the plan names it.
- kind "look": clothes, hair or things clearly differ from the plan.
serious is true only when a viewer would misunderstand the story or notice a mistake at once.
Never list feelings, sounds, camera moves, framing or taste. When everything important is there, misses is empty.`
)

func (p *Pipeline) watch(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	if l.take.Media == nil {
		return res, queue.Permanent{Err: errors.New("this take has no video")}
	}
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
		ask := func(more string) ([]Miss, error) {
			got, err := chat[struct {
				Misses []Miss `json:"misses"`
			}](ctx, ll, adapter.ChatRequest{Images: fr, User: fmt.Sprintf("%s\n\nThe plan:\npicture: %s\naction: %s\n\nSomebody who didn't know the plan saw this:\n%s%s", watchAsk, c.Framing, c.Action, seen.Seen, more),
				Schema: inOrder{{"misses", arr(inOrder{{"planned", s}, {"seen", s}, {"kind", enum("action", "light", "look")}, {"serious", typ("boolean")}})}}})
			return got.Misses, err
		}
		ms, err := ask("")
		if err != nil {
			return res, err
		}
		for _, m := range ms {
			m.Cut = 0
			if len(l.take.Spec.Cuts) > 0 {
				m.Cut = i + 1
			}
			if m.Serious { // a second, separate look at this one thing
				m.Repeated, err = p.lookAgain(ctx, ll, fr, m)
				if err != nil {
					return res, err
				}
			}
			out.Misses = append(out.Misses, m)
		}
		r.Progress(float64(i+1)/float64(len(cuts)), "")
	}
	return queue.Result{Output: out}, nil
}

// lookAgain asks one question about one claim, and wants to hear what speaks for the take first.
func (p *Pipeline) lookAgain(ctx context.Context, l loaded, fr []adapter.Blob, m Miss) (bool, error) {
	x, err := chat[struct {
		For     string `json:"for"`
		Against string `json:"against"`
		Shown   string `json:"shown"`
	}](ctx, l, adapter.ChatRequest{Images: fr, User: fmt.Sprintf("Frames of one piece of film, in order. The plan: %q. First say what in the frames fits it, then what speaks against it. Then answer: would a viewer understand that this is shown?", m.Planned),
		Schema: inOrder{{"for", typ("string")}, {"against", typ("string")}, {"shown", enum("yes", "partly", "no")}}})
	return x.Shown == "no", err
}

// watched turns the misses into findings.
func watched(w Watch) []domain.Finding {
	out := []domain.Finding{}
	for _, m := range w.Misses {
		sev, where := domain.SeverityWarn, ""
		if m.Serious && m.Repeated {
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
