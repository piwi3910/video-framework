package pipeline

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// The film check looks at the finished file, the one that goes online. Everything before it checks parts.

const (
	voiceAbove = 8.0 // dB that the lines have to be above everything else in their shot
	syncMost   = 0.5 // seconds between where a phrase belongs and where it is heard
	rateMost   = 20e6
	peakMost   = -0.5
)

type filmInput struct {
	EpisodeID string `json:"episode_id"`
	ExportID  string `json:"export_id"`
}

// Flaw is a mistake in the finished film. Sound says that new sound can repair it.
type Flaw struct {
	Shot  string `json:"shot"` // empty for the whole film
	What  string `json:"what"`
	Sound bool   `json:"sound"`
}

func (p *Pipeline) enqueueFilmCheck(t *store.T, x domain.Export) (domain.Job, error) {
	e, err := t.Episode(x.EpisodeID)
	if err != nil {
		return domain.Job{}, err
	}
	a, err := t.AgentFor(e.ProjectID, domain.RoleChecker)
	if err != nil {
		return domain.Job{}, err
	}
	agent := domain.RoleChecker
	if a.ModelID == nil {
		agent = "" // the file itself can be measured without a model
	}
	return t.Enqueue(store.NewJob{ProjectID: e.ProjectID, Type: "film_check", Agent: agent, Title: fmt.Sprintf("Check the film: episode %d, %s", e.Number, e.Title), Input: filmInput{e.ID, x.ID}})
}

func (p *Pipeline) filmCheck(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in filmInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var x domain.Export
	type part struct {
		take    domain.Take
		phrases []adapter.Phrase
		people  int
	}
	parts := []part{}
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if x, err = t.Export(in.ExportID); err != nil {
			return
		}
		for _, s := range x.Shots {
			var k part
			if k.take, err = t.Take(s.TakeID); err != nil {
				return
			}
			if k.phrases, err = placed(t, s.TakeID); err != nil {
				return
			}
			parts = append(parts, k)
		}
		return
	})
	if err != nil {
		return
	}
	if x.Media == nil {
		return res, queue.Permanent{Err: errors.New("this export has no video")}
	}
	flaws, notes := []Flaw{}, []map[string]any{}
	add := func(shot string, sound bool, f string, a ...any) {
		flaws = append(flaws, Flaw{shot, fmt.Sprintf(f, a...), sound})
	}
	film := p.S.Abs(*x.Media)
	w, h, err := store.ExportSize(l.project.Aspect)
	if err != nil {
		return
	}
	c, err := probe(ctx, film)
	if err != nil {
		return
	}
	if c.srcW != w || c.srcH != h {
		add("", false, "The film is %dx%d instead of %dx%d.", c.srcW, c.srcH, w, h)
	}
	if d := c.seconds() - x.DurationS; math.Abs(d) > 0.25 {
		add("", false, "The film lasts %.1f s, and its shots last %.1f s.", c.seconds(), x.DurationS)
	}
	if rate := float64(x.Media.Size) * 8 / max(x.DurationS, 1); rate > rateMost {
		add("", false, "The file has %.0f million bits per second. The apps take at most about 20.", rate/1e6)
	}
	for _, s := range x.Uncaptioned {
		add("", false, "The lines of %q have no captions.", s)
	}
	dir, err := os.MkdirTemp(filepath.Join(p.S.Root, "tmp"), "film-")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	pcm := filepath.Join(dir, "all")
	if err = run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-i", "file:"+film, "-vn", "-ac", "1", "-ar", "16000", "-f", "s16le", pcm); err != nil {
		return
	}
	raw, err := os.ReadFile(pcm)
	if err != nil {
		return
	}
	level, peak := levels(raw)
	if peak > peakMost {
		add("", false, "The sound peaks at %.1f dB and may crackle.", peak)
	}
	var checks *adapter.Checks
	if l.model.ID != "" {
		a, err := adapter.For(l.model)
		if err != nil {
			return res, queue.Permanent{Err: err}
		}
		if c, ok := a.(adapter.Checks); ok {
			checks = &c
		}
	}
	for i, s := range x.Shots {
		k := parts[i].take
		if len(k.Spec.Dialogue) == 0 {
			continue
		}
		note := map[string]any{"shot": s.Title}
		notes = append(notes, note)
		if ps := parts[i].phrases; len(ps) > 0 {
			voice, rest := split2(level, s, ps)
			note["voice_db"], note["rest_db"] = round3(voice), round3(rest)
			if voice-rest < voiceAbove {
				add(s.ShotID, true, "The lines are only %.0f dB louder than the sounds around them. They need %.0f.", voice-rest, voiceAbove)
			}
		}
		if checks == nil {
			continue
		}
		cut := filepath.Join(dir, fmt.Sprintf("%d.mp4", i))
		if err = run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-ss", fmt.Sprintf("%.3f", s.StartS), "-t", fmt.Sprintf("%.3f", s.DurationS), "-i", "file:"+film,
			"-vf", "scale=360:-2", "-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-c:a", "aac", "-b:a", "192k", cut); err != nil {
			return
		}
		b, err := os.ReadFile(cut)
		if err != nil {
			return res, err
		}
		q := adapter.MeasureRequest{Video: adapter.Blob{Mime: "video/mp4", Data: b}, Language: l.project.Language, People: []adapter.MeasurePerson{{Name: "somebody"}}}
		for _, d := range k.Spec.Dialogue {
			q.Lines = append(q.Lines, adapter.MeasureLine{Text: d.Line})
		}
		m, err := checks.Measure(ctx, l.model, q)
		if err != nil {
			return res, err
		}
		note["heard"] = m.Measured["heard"]
		for _, f := range m.Findings {
			if f.Severity == domain.SeverityFail && (f.Code == "F-WORDS" || f.Code == "F-FREEZE" || f.Code == "F-BLACK") {
				add(s.ShotID, f.Code == "F-WORDS", "%s", f.Detail)
			}
		}
		if late := offBy(m.Measured, parts[i].phrases); late > syncMost {
			add(s.ShotID, true, "A line is heard %.1f s away from where the lips say it.", late)
		}
		r.Progress(float64(i+1)/float64(len(x.Shots)), "")
	}
	return queue.Result{Output: map[string]any{"flaws": flaws, "shots": notes, "peak_db": round3(peak)}}, nil
}

const levelStep = 0.05 // seconds

// levels gives the power of a 16 kHz track in steps, and its peak in dB.
func levels(b []byte) (out []float64, peak float64) {
	n, most := int(16000*levelStep), 0.0
	for i := 0; i+2*n <= len(b); i += 2 * n {
		sum := 0.0
		for j := i; j < i+2*n; j += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(b[j:]))) / 32768
			sum += v * v
			most = max(most, math.Abs(v))
		}
		out = append(out, sum/float64(n))
	}
	return out, 20 * math.Log10(max(most, 1e-6))
}

// split2 compares the level of a shot while somebody speaks with its level the rest of the time, in dB.
func split2(level []float64, s domain.ExportShot, ps []adapter.Phrase) (voice, rest float64) {
	var a, b, na, nb float64
	for i := int(s.StartS / levelStep); i < min(len(level), int((s.StartS+s.DurationS)/levelStep)); i++ {
		at := float64(i)*levelStep - s.StartS
		in, near := false, false
		for _, p := range ps {
			end := p.To + p.End - p.Start
			in = in || at >= p.To && at < end
			near = near || at >= p.To-0.3 && at < end+0.4
		}
		if in {
			a, na = a+level[i], na+1
		} else if !near {
			b, nb = b+level[i], nb+1
		}
	}
	db := func(sum, n float64) float64 { return 10 * math.Log10(max(sum/max(n, 1), 1e-9)) }
	return db(a, na), db(b, nb)
}

// offBy is the largest distance between where a phrase belongs and the nearest word that was heard.
func offBy(measured map[string]any, ps []adapter.Phrase) float64 {
	b, _ := json.Marshal(measured["words"])
	var ws []heardWord
	if json.Unmarshal(b, &ws) != nil || len(ws) == 0 {
		return 0
	}
	most := 0.0
	for _, p := range ps {
		near := math.Inf(1)
		for _, w := range ws {
			if mid := (w.Start + w.End) / 2; mid >= p.To && mid <= p.To+p.End-p.Start {
				near = 0
			}
			near = min(near, math.Abs(w.Start-p.To), math.Abs(w.End-p.To))
		}
		most = max(most, near)
	}
	return most
}
