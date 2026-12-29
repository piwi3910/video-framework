package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// What a new voice says: quiet and firm, a question and a pause, in about nine seconds. A copy only learns what it hears.
const samplePhrase = "I kept your letter. I read it again last night, slowly, and I still don't know what to say to you. Did you really think I would forget? Come in, and close the door."

type voiceInput struct {
	Says string `json:"says"`
}

func (p *Pipeline) designVoice(t *store.T, i domain.LibraryItem, says string, w When) (domain.Job, error) {
	if strings.TrimSpace(i.Latest.Description) == "" {
		return domain.Job{}, domain.Bad("Describe the voice first: age, pitch, pace, accent and how it sounds.")
	}
	a, err := t.AgentFor(i.ProjectID, domain.RoleVoiceDesign)
	if err != nil {
		return domain.Job{}, err
	}
	if a.ModelID == nil {
		return domain.Job{}, domain.Bad("The Voice designer has no model. Choose one under Agents and models, or upload a sound file.")
	}
	if says = strings.Join(strings.Fields(says), " "); says == "" {
		says = samplePhrase
	}
	if len(says) > 400 {
		return domain.Job{}, domain.Bad("A sample says at most 400 characters.")
	}
	return t.Enqueue(store.NewJob{ProjectID: i.ProjectID, ItemID: i.ID, Type: "voice_sample", Agent: domain.RoleVoiceDesign, Title: "Make voice: " + i.Name, Priority: w.Priority, RunAfter: w.RunAfter, Input: voiceInput{says}})
}

// voiceSample invents a voice from its description. The words it says go into the item, because the copy is closer with them.
func (p *Pipeline) voiceSample(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in voiceInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var item domain.LibraryItem
	if err = p.S.Do(ctx, func(t *store.T) (err error) { item, err = t.Item(*r.Job.ItemID); return }); err != nil {
		return
	}
	m := adapter.MediaRequest{Kind: "speech", Prompt: in.Says, Voice: noStop(item.Latest.Description) + ". " + l.agent.Instructions, Language: "English", Seed: seed()}
	f, err := p.media(ctx, r, l, m, filepath.Join("library", store.Slug(item.Kind+"-"+item.Name)), "audio")
	if err != nil {
		if errors.Is(err, adapter.ErrUnsupported) {
			err = queue.Permanent{Err: err}
		}
		return
	}
	return queue.Result{Output: map[string]any{"says": in.Says, "seed": m.Seed, "file": f.Name}, Apply: func(t *store.T) error {
		i, err := t.AttachFile(item.ID, "audio", f)
		if err != nil {
			return err
		}
		rules := slices.DeleteFunc(slices.Clone(i.Latest.Rules), func(s string) bool {
			return strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), sampleSays)
		})
		rules = append(rules, "The sample says: "+in.Says)
		_, err = t.UpdateItem(item.ID, store.ItemPatch{Rules: &rules})
		return err
	}}, nil
}
