package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// A take costs most of an hour, so it isn't thrown away for something that nobody sees. The reviewer looks at
// enlarged stills and finds a blurry finger at the edge of a dark picture; people watch the film once.

// weigh asks about each picture mistake that would fail a take whether a viewer notices it, and turns the others
// into warnings.
func (p *Pipeline) weigh(ctx context.Context, l loaded, fs []domain.Finding) ([]domain.Finding, error) {
	out := slices.Clone(fs)
	var fr []adapter.Blob
	for i, f := range out {
		if f.Code != "R-MALFORMED" && f.Code != "L-RULE" || f.Severity != domain.SeverityFail {
			continue
		}
		if fr == nil {
			at, err := p.cutTimes(ctx, l.take)
			if err != nil {
				return nil, err
			}
			if fr, err = p.framesBetween(ctx, *l.take.Media, 0.05, at[len(at)-1]-0.05, 14, watchWidth); err != nil {
				return nil, err
			}
		}
		ask := l
		err := p.S.Do(ctx, func(t *store.T) (err error) { // the decision itself has no agent
			if ask.agent, err = t.AgentFor(l.project.ID, domain.RoleReviewer); err != nil || ask.agent.ModelID == nil {
				return
			}
			ask.model, err = t.Model(*ask.agent.ModelID)
			return
		})
		if err != nil {
			return nil, err
		}
		if ask.agent.ModelID == nil {
			return out, nil
		}
		ask.agent.Instructions = ""
		a, err := chat[struct {
			Where   string `json:"where"`
			Looks   string `json:"looks"`
			Notices string `json:"notices"`
		}](ctx, ask, adapter.ChatRequest{Images: fr, User: fmt.Sprintf("Frames of a short film clip, in order. People watch it once, on a phone, at normal speed. Somebody who looked at one enlarged frame says: %q\nSay where in the picture that is, how large and how well lit it is, and how it looks in these frames. Then answer: does a viewer who follows the story notice something wrong there? A hand that is small, dark, blurred, half hidden or at the edge of the picture isn't noticed. An extra finger, a twisted face or a melted thing in the middle of the picture is. Wrong clothes or hair are noticed. A claim that makes no sense, such as a door that isn't made of the stone of the wall, is not.", f.Detail),
			Schema: inOrder{{"where", typ("string")}, {"looks", typ("string")}, {"notices", enum("yes", "maybe", "no")}}})
		if err != nil {
			return nil, err
		}
		if a.Notices != "yes" {
			out[i].Severity = domain.SeverityWarn
			out[i].Detail += " A viewer wouldn't notice: " + sentence(a.Looks)
		}
	}
	return out, nil
}

// enqueueWeigh looks once more at a take that was refused, before another one is made.
func (p *Pipeline) enqueueWeigh(t *store.T, s domain.Shot, k domain.Take) (domain.Job, error) {
	proj, err := t.ShotProject(s.ID)
	if err != nil {
		return domain.Job{}, err
	}
	return t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, TakeID: k.ID, Type: "weigh", Agent: domain.RoleReviewer, Title: fmt.Sprintf("Look again: %s, take %d", s.Title, k.Number), Priority: quickFirst, Input: map[string]any{}})
}

// weighAgain compares the take with its plan again and weighs its mistakes. The take passes when none is left.
func (p *Pipeline) weighAgain(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	if l.take.Media == nil {
		return res, queue.Permanent{Err: errors.New("this take has no video")}
	}
	w, err := p.compare(ctx, r, l)
	if err != nil {
		return
	}
	fs := slices.DeleteFunc(slices.Clone(l.take.Findings), func(f domain.Finding) bool { return len(f.Code) > 2 && f.Code[:2] == "W-" })
	if fs, err = p.weigh(ctx, l, append(fs, watched(w)...)); err != nil {
		return
	}
	good := !slices.ContainsFunc(fs, func(f domain.Finding) bool { return f.Severity == domain.SeverityFail })
	return queue.Result{Output: map[string]any{"passed": good, "findings": fs, "watch": w}, Apply: func(t *store.T) error {
		k, err := t.Take(l.take.ID)
		if err != nil {
			return err
		}
		k.Findings = fs
		if good && k.Status == domain.TakeRejected {
			k.Status = domain.TakePassed
		}
		return t.SaveTake(k)
	}}, nil
}
