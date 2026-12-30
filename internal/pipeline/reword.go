package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// Rewording changes only the words of a shot that caused a mistake. Another seed gives the same mistake again when
// the words are the reason.

type rewordInput struct {
	Problems []string `json:"problems"`
}
type change struct {
	Cut   int    `json:"cut"`
	Field string `json:"field"`
	Value string `json:"value"`
}
type rewording struct {
	Why     string   `json:"why"`
	Changes []change `json:"changes"`
}

const rewordRules = `A video model made this shot, and the checks found mistakes in it. Change the words so that the next try gets it right.
- Change as little as possible, and only the cuts that have the mistake. Give the whole new text of each field that you change, and keep everything in it that was right.
- Say what the picture shows, in the present tense, one step after the other: where a thing is at the start, who moves it, and where it is at the end. The model only sees the words of this shot.
- One cut can hold one or two clear actions. When it asks for more, keep the one that the story needs and drop the others.
- When the model couldn't do a movement, begin after it: write the state that it leads to, for example "He already stands inside the room".
- When the light was wrong, say in the framing of every cut what the only light source is and how dark the rest is.
- Never write what must not be there, because the model draws what it reads. No feelings, no "slowly" twice, no camera words in the action.
- Never change who the people are, their lines, or how the story goes.`

func (p *Pipeline) enqueueReword(t *store.T, s domain.Shot, problems []string) (domain.Job, error) {
	proj, err := t.ShotProject(s.ID)
	if err != nil {
		return domain.Job{}, err
	}
	return t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, Type: "reword", Agent: domain.RoleRepair, Title: "Reword: " + s.Title, Input: rewordInput{problems}})
}

// askReword gets new words for a shot. What can't be used is left out, so the answer may be the same spec.
func askReword(ctx context.Context, l loaded, spec domain.ShotSpec, problems []string) (domain.ShotSpec, string, error) {
	var q strings.Builder
	fmt.Fprintf(&q, "%s\n\nThe shot: %s\n", rewordRules, spec.Action)
	if len(spec.Cuts) == 0 {
		fmt.Fprintf(&q, "It has one camera position, cut 0.\nCut 0\nframing: %s\naction: %s\n", spec.Framing, spec.Action)
	}
	for i, c := range spec.Cuts {
		fmt.Fprintf(&q, "Cut %d, %.1f seconds\nframing: %s\naction: %s\n", i+1, c.Seconds, c.Framing, c.Action)
	}
	q.WriteString("\nMistakes:\n")
	for _, x := range problems {
		fmt.Fprintf(&q, "- %s\n", x)
	}
	a, err := chat[rewording](ctx, l, adapter.ChatRequest{User: q.String(), Schema: inOrder{{"why", typ("string")},
		{"changes", arr(inOrder{{"cut", typ("integer")}, {"field", enum("framing", "action")}, {"value", typ("string")}})}}})
	if err != nil {
		return spec, "", err
	}
	out := spec
	out.Cuts = slices.Clone(spec.Cuts)
	for _, c := range a.Changes {
		v := strings.TrimSpace(c.Value)
		if len(v) < 10 || len(v) > 700 || negation.MatchString(v) {
			continue
		}
		var framing, action *string
		switch {
		case len(out.Cuts) == 0 && c.Cut <= 1:
			framing, action = &out.Framing, &out.Action
		case c.Cut >= 1 && c.Cut <= len(out.Cuts):
			framing, action = &out.Cuts[c.Cut-1].Framing, &out.Cuts[c.Cut-1].Action
		default:
			continue
		}
		if c.Field == "framing" {
			*framing = v
		} else {
			*action = v
		}
	}
	return out, a.Why, nil
}

func (p *Pipeline) reword(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in rewordInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var s domain.Shot
	if err = p.S.Do(ctx, func(t *store.T) (err error) { s, err = t.Shot(*r.Job.ShotID); return }); err != nil {
		return
	}
	spec, why, err := askReword(ctx, l, s.Spec, in.Problems)
	if err != nil {
		return
	}
	changed := !store.SameSpec(spec, s.Spec)
	return queue.Result{Output: map[string]any{"why": why, "changed": changed, "before": s.Spec, "after": spec}, Apply: func(t *store.T) error {
		if !changed {
			return nil
		}
		now, err := t.Shot(s.ID)
		if err != nil {
			return err
		}
		if !store.SameSpec(now.Spec, s.Spec) {
			return domain.Bad("The shot was changed in the meantime, so its words were left alone.")
		}
		_, err = t.UpdateShot(s.ID, store.ShotPatch{Spec: &spec})
		return err
	}}, nil
}
