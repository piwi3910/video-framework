package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// Like renders a take again with another model and nothing else changed: the same words, seed and recorded lines.
// Without that nobody can tell what a model or a setting does to speed and picture. It goes to a shot of its own, so
// that the trial doesn't get into a film; the shot needs the same library items.
func (p *Pipeline) Like(t *store.T, shotID, takeID, modelID string) ([]domain.Job, error) {
	s, err := t.Shot(shotID)
	if err != nil {
		return nil, err
	}
	if s.Status == domain.ShotWorking {
		return nil, domain.Busy("This shot is already working.")
	}
	k, err := t.Take(takeID)
	if err != nil {
		return nil, err
	}
	from, err := t.ShotProject(k.ShotID)
	if err != nil {
		return nil, err
	}
	to, err := t.ShotProject(shotID)
	if err != nil {
		return nil, err
	}
	if from.ID != to.ID {
		return nil, domain.Bad("The take is from another project.")
	}
	m, err := t.Model(modelID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(m.Capabilities, "video") || !m.Enabled {
		return nil, domain.Bad("%s can't make videos now.", m.Name)
	}
	return p.startTake(t, s, domain.Take{ShotID: s.ID, Round: MaxRounds, Seed: k.Seed, Spec: k.Spec, Quality: k.Quality, Change: fmt.Sprintf("Take %d again, with the same words, seed and voice, made by %s", k.Number, m.Name)},
		When{like: k.ID, model: m.ID})
}

// sameVoice gives a take the recording of the take that it repeats.
func (p *Pipeline) sameVoice(ctx context.Context, l loaded, from string) (res queue.Result, err error) {
	var old domain.Take
	var said json.RawMessage
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if old, err = t.Take(from); err != nil {
			return
		}
		b, err := t.StepOutput(from, "voice")
		said = b
		return
	})
	if err != nil {
		return
	}
	if old.Voice == nil || string(said) == "null" {
		return res, queue.Permanent{Err: errors.New("the take to repeat has no recorded lines")}
	}
	return queue.Result{Output: said, Apply: func(t *store.T) error {
		k, err := t.Take(l.take.ID)
		if err != nil {
			return err
		}
		k.Voice = old.Voice
		return t.SaveTake(k)
	}}, nil
}
