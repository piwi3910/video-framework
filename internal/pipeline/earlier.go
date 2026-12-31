package pipeline

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

// earlierLook is a finished comparison of shots.
type earlierLook struct {
	Takes  []string
	Breaks []Break
}

func (p *Pipeline) earlierLooks(ctx context.Context, projectID string) (out []earlierLook, err error) {
	err = p.S.Do(ctx, func(t *store.T) error {
		js, err := t.Jobs(store.JobFilter{ProjectID: projectID, Status: domain.JobSucceeded, Limit: 1000})
		if err != nil {
			return err
		}
		for _, j := range js {
			if j.Type != "continuity" {
				continue
			}
			var in continuityInput
			var got struct {
				Breaks []Break `json:"breaks"`
			}
			if json.Unmarshal(j.Input, &in) == nil && json.Unmarshal(j.Output, &got) == nil {
				out = append(out, earlierLook{in.Takes, got.Breaks})
			}
		}
		return nil
	})
	return
}

// fittedBefore tells whether the same two takes were compared earlier and found to belong together. A doorway with a
// blue night behind it passed twice and was thrown out the third time, with nothing changed: that is the model's mood
// and not a mistake in the film.
func fittedBefore(before []earlierLook, takes []string, shot, other int, b Break) bool {
	if shot < 0 || other < 0 || shot >= len(takes) || other >= len(takes) {
		return false
	}
	return slices.ContainsFunc(before, func(e earlierLook) bool {
		return slices.Contains(e.Takes, takes[shot]) && slices.Contains(e.Takes, takes[other]) &&
			!slices.ContainsFunc(e.Breaks, func(x Break) bool { return x.Shot == b.Shot && x.Kind == b.Kind && x.Sure })
	})
}
