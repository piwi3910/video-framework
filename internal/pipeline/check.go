package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
)

// maxFaces is how many pictures of one person are compared. More take time and add little.
const maxFaces = 6

// measureRequest says what the take should show and say.
// voices are the samples the renderer got: a voice that was left out can't be expected to match.
func (p *Pipeline) measureRequest(l loaded, voices []domain.AssetFile) (q adapter.MeasureRequest, err error) {
	q.Language = l.project.Language
	index := map[string]int{}
	for _, x := range l.refs {
		if x.Item.Kind != domain.KindCharacter {
			continue
		}
		who := adapter.MeasurePerson{Name: x.Item.Name}
		faces := slices.DeleteFunc(slices.Clone(x.Version.Files), func(f domain.AssetFile) bool {
			return !strings.HasPrefix(f.Mime, "image/") || f.Role == "back" || f.Role == "detail"
		})
		slices.SortStableFunc(faces, func(a, b domain.AssetFile) int { return roleRank[a.Role] - roleRank[b.Role] })
		if who.Faces, err = p.blobs(faces[:min(len(faces), maxFaces)]); err != nil {
			return
		}
		for _, v := range l.refs {
			if v.Item.ID != x.Item.ID && (v.Item.Kind != domain.KindVoice || v.Item.ParentID == nil || *v.Item.ParentID != x.Item.ID) {
				continue
			}
			for _, f := range v.Version.Files {
				if who.Voice != nil || !slices.ContainsFunc(voices, func(o domain.AssetFile) bool { return o.ID == f.ID }) {
					continue
				}
				b, err := p.blobs([]domain.AssetFile{f})
				if err != nil {
					return q, err
				}
				who.Voice = &b[0]
			}
		}
		index[x.Item.ID] = len(q.People)
		q.People = append(q.People, who)
	}
	for _, d := range l.take.Spec.Dialogue {
		if n, ok := index[d.SpeakerItemID]; ok && strings.TrimSpace(d.Line) != "" {
			q.Lines = append(q.Lines, adapter.MeasureLine{Person: n, Text: strings.TrimSpace(d.Line)})
		}
	}
	return
}

// check measures the take. Unlike the reviewer it knows the script, because it compares and doesn't judge.
func (p *Pipeline) check(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	pr, err := BuildPrompt(l.project, l.take.Spec, l.refs)
	if err != nil {
		return
	}
	q, err := p.measureRequest(l, pr.Voices)
	if err != nil {
		return
	}
	video, err := p.blobs([]domain.AssetFile{*l.take.Media})
	if err != nil {
		return
	}
	q.Video = video[0]
	a, err := adapter.For(l.model)
	if err != nil {
		return res, queue.Permanent{Err: err}
	}
	out, err := a.Measure(ctx, l.model, q)
	if errors.Is(err, adapter.ErrUnsupported) {
		err = queue.Permanent{Err: err}
	}
	return queue.Result{Output: out}, err
}

// luck lists the failures that better wording can't fix: the shot was clear, and this take missed it.
var luck = []string{"F-WORDS", "F-VOICE", "F-FREEZE"}

// onlyLuck reports whether a new seed is the sensible repair.
func onlyLuck(fs []domain.Finding) bool {
	failed := false
	for _, f := range fs {
		if f.Severity == domain.SeverityFail {
			failed = true
			if !slices.Contains(luck, f.Code) {
				return false
			}
		}
	}
	return failed
}

// stepOutput decodes the output of a review, rules or check job.
func stepOutput(j domain.Job, v *Review, w *Watch, rl *ruleOutput, m *adapter.Measurement) error {
	switch j.Type {
	case "review":
		return json.Unmarshal(j.Output, v)
	case "watch":
		return json.Unmarshal(j.Output, w)
	case "rules":
		return json.Unmarshal(j.Output, rl)
	case "check":
		return json.Unmarshal(j.Output, m)
	}
	return nil
}
