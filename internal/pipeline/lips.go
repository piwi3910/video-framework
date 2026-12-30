package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

const phraseEdge = 0.1 // seconds of the recording that go with a phrase on both sides, if there is room

// lips asks the checker where the picture says each phrase of the recorded lines. Without a checker that can tell,
// there are no phrases, and the recording stays as it is.
func (p *Pipeline) lips(ctx context.Context, l loaded, cuts []float64) ([]adapter.Phrase, error) {
	var m domain.Model
	err := p.S.Do(ctx, func(t *store.T) error {
		a, err := t.AgentFor(l.project.ID, domain.RoleChecker)
		if err != nil || a.ModelID == nil {
			return err
		}
		m, err = t.Model(*a.ModelID)
		return err
	})
	if err != nil || m.ID == "" {
		return nil, err
	}
	a, err := adapter.For(m)
	if err != nil {
		return nil, err
	}
	c, ok := a.(adapter.Checks)
	if !ok {
		return nil, nil
	}
	b, err := p.blobs([]domain.AssetFile{*l.take.Media, *l.take.Voice})
	if err != nil {
		return nil, err
	}
	out, err := c.Lips(ctx, m, b[0], b[1], cuts)
	if err != nil {
		return nil, fmt.Errorf("compare the lines with the lips: %w", err)
	}
	return out, nil
}

func moved(ps []adapter.Phrase) bool {
	for _, p := range ps {
		if p.To != p.Start {
			return true
		}
	}
	return false
}

// moveVoice writes the recording again with every phrase where the lips say it.
func moveVoice(ctx context.Context, dir, voice string, ps []adapter.Phrase, frames int) (string, error) {
	filter, mix := fmt.Sprintf("[0:a:0]asplit=%d", len(ps)), ""
	for i := range ps {
		filter += fmt.Sprintf("[p%d]", i)
	}
	for i, p := range ps {
		before, after := min(phraseEdge, p.Start, p.To), phraseEdge
		if i > 0 {
			before = min(before, (p.Start-ps[i-1].End)/2)
		}
		if i+1 < len(ps) {
			after = min(after, (ps[i+1].Start-p.End)/2)
		}
		filter += fmt.Sprintf(";[p%d]atrim=%.4f:%.4f,asetpts=PTS-STARTPTS,afade=t=in:d=0.02,adelay=%d:all=1[m%d]", i, p.Start-before, p.End+after, int((p.To-before)*1000), i)
		mix += fmt.Sprintf("[m%d]", i)
	}
	out := filepath.Join(dir, "voice.wav")
	return out, run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-i", "file:"+voice, "-filter_complex",
		fmt.Sprintf("%s;%samix=inputs=%d:normalize=0:duration=longest,apad,atrim=end_sample=%d[o]", filter, mix, len(ps), samples(frames)),
		"-map", "[o]", "-ac", "2", "-ar", strconv.Itoa(voiceRate), "-c:a", "pcm_s16le", out)
}

// placed is where the newest sound of a take put the phrases of its lines.
func placed(t *store.T, takeID string) ([]adapter.Phrase, error) {
	for _, step := range []string{"resound", "sound"} {
		b, err := t.StepOutput(takeID, step)
		if err != nil {
			return nil, err
		}
		var out *struct {
			Phrases []adapter.Phrase `json:"phrases"`
		}
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, errors.Join(errors.New("read where the lines are"), err)
		}
		if out != nil {
			return out.Phrases, nil
		}
	}
	return nil, nil
}

// moveCaptions moves captions along with their part of the recording.
func moveCaptions(cs []phrase, ps []adapter.Phrase) []phrase {
	for i, c := range cs {
		mid := (c.start + c.end) / 2
		var by float64
		for _, p := range ps {
			if mid >= p.Start-phraseEdge { // the last phrase that has begun
				by = p.To - p.Start
			}
		}
		cs[i].start, cs[i].end = c.start+by, c.end+by
		if i > 0 {
			cs[i-1].end = min(cs[i-1].end, cs[i].start)
			cs[i].start = max(cs[i].start, cs[i-1].end)
		}
	}
	return cs
}
