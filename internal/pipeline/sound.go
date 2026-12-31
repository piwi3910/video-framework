package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// How loud the sounds of a shot are, in a take. The export levels whole shots.
const (
	roomLUFS     = -26.0
	underLUFS    = -36.0 // under spoken lines, which have about -20
	roomRaise    = 18.0  // dB at most: more would only bring up noise
	hushBefore   = 0.12  // seconds around the lines without other sound: the model mumbles along with moving lips
	hushAfter    = 0.25
	upscaleShare = 0.3
)

// even brings one loud knock closer to the quiet sounds around it, which would be lost at its level.
const even = "acompressor=threshold=0.01:ratio=2.5:attack=2:release=200:knee=4"

var subjectTag = regexp.MustCompile(`<(Subject|Picture|Audio|Video) \d+>`)

// soundPrompt asks for what can be seen making a sound. The form is the one published for H3 with a locked picture.
func soundPrompt(spec domain.ShotSpec) string {
	sound := sentence(spec.Sound)
	action := sentence(subjectTag.ReplaceAllString(spec.Action, "the person"))
	if len(spec.Cuts) > 0 { // the published form has one entry per cut of the picture
		action = ""
		for i, c := range spec.Cuts {
			if i > 0 {
				action += fmt.Sprintf("\n\nShot %d: At the cut, ", i+1)
			}
			action += sentence(c.Action)
		}
	}
	return "Generate realistic production sound synchronized to the locked source video. No dialogue and no music.\n\nShot 1: " + action +
		" Each sound starts and stops at the exact moment its cause is visible.\n\noverall_soundscape: " + strings.TrimSpace(sound+" Quiet natural room tone stays underneath.") +
		"\nnon_diegetic_music: N/A"
}

type soundInput struct {
	SameSound bool `json:"same_sound"` // make it as it was, and only take out what the check heard in it
}

// Resound makes the sound of a finished take again. The picture stays as it is.
func (p *Pipeline) Resound(t *store.T, takeID string, in soundInput) (j domain.Job, err error) {
	k, err := t.Take(takeID)
	if err != nil {
		return
	}
	s, err := t.Shot(k.ShotID)
	if err != nil {
		return
	}
	switch {
	case k.Media == nil || isPicture(k.Media) || k.Quality != domain.QualityFinal:
		return j, domain.Busy("Only a final take with a video gets its own sound.")
	case k.Status == domain.TakeGenerating || k.Status == domain.TakeReviewing:
		return j, domain.Busy("This take isn't finished yet.")
	case len(k.Spec.Dialogue) > 0 && k.Voice == nil:
		return j, domain.Busy("The renderer spoke the lines of this take, so its sound can't be replaced. Give the speakers a voice sample and render again.")
	}
	proj, err := t.ShotProject(s.ID)
	if err != nil {
		return
	}
	a, err := t.AgentFor(proj.ID, domain.RoleSound)
	if err != nil {
		return
	}
	if a.ModelID == nil {
		return j, domain.Busy("The Sound agent has no model yet. Choose one under Agents and models.")
	}
	open, err := openJobs(t, s.ID, k.ID, "resound", "upscale")
	if err != nil {
		return
	}
	if len(open) > 0 {
		return j, domain.Busy("This take is still being upscaled or getting a new sound. Wait for that first.")
	}
	return t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, TakeID: k.ID, Type: "resound", Agent: domain.RoleSound, Title: fmt.Sprintf("Make sound: %s, take %d", s.Title, k.Number), Input: in})
}

// NewSound is what the user asks for with a button: another sound.
func (p *Pipeline) NewSound(t *store.T, takeID string) (domain.Job, error) {
	return p.Resound(t, takeID, soundInput{})
}

// sound is the sound step. It watches the finished picture, so a sound starts when its cause is seen, and lays the
// recorded lines over the result.
func (p *Pipeline) sound(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	if l.take.Media == nil {
		return res, queue.Permanent{Err: errors.New("this take has no video")}
	}
	a, err := adapter.For(l.model)
	if err != nil {
		return res, queue.Permanent{Err: err}
	}
	if isPicture(l.take.Media) { // the practice model made it: there is nothing to put sound into
		return queue.Result{Output: map[string]any{"skipped": "the take is a picture"}}, nil
	}
	was, err := probe(ctx, p.S.Abs(*l.take.Media))
	if err != nil {
		return
	}
	var said struct {
		Lines []spokenLine `json:"lines"`
		Cuts  []float64    `json:"cuts"`
	}
	var words []adapter.Phrase
	if l.take.Voice != nil {
		var b json.RawMessage
		if err = p.S.Do(ctx, func(t *store.T) (err error) { b, err = t.StepOutput(l.take.ID, "voice"); return }); err != nil {
			return
		}
		if err = json.Unmarshal(b, &said); err != nil {
			return
		}
		if words, err = p.lips(ctx, l, said.Cuts); err != nil {
			return
		}
		for i, w := range words { // nobody's lips have to say what comes from outside the picture
			for n, x := range said.Lines {
				if n < len(l.take.Spec.Dialogue) && (w.Start+w.End)/2 >= x.Start && (w.Start+w.End)/2 <= x.End && offScreen(l.take.Spec, l.take.Spec.Dialogue[n], l.refs) {
					words[i].To, words[i].Off = w.Start, false
				}
			}
		}
	}
	q := adapter.MediaRequest{Kind: "sound", Prompt: soundPrompt(l.take.Spec), Frames: was.frames, Seed: l.take.Seed}
	var in soundInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	if r.Job.Type == "resound" && !in.SameSound {
		q.Seed = seed()
	}
	if extra := strings.TrimSpace(l.agent.Instructions); extra != "" {
		q.Prompt = sentence(extra) + " " + q.Prompt
	}
	if q.Width, q.Height, err = store.FrameSize(l.project.Aspect); err != nil {
		return
	}
	q.Width, q.Height = q.Width/64*32, q.Height/64*32 // half the size shows enough to hear by
	if q.Videos, err = p.blobs([]domain.AssetFile{*l.take.Media}); err != nil {
		return
	}
	b, err := a.Media(ctx, l.model, q, r.Job.ExternalID, r.Progress)
	if err != nil {
		if errors.Is(err, adapter.ErrUnsupported) {
			err = queue.Permanent{Err: err}
		}
		return
	}
	tmp := filepath.Join(p.S.Root, "tmp")
	if err = os.MkdirAll(tmp, 0o755); err != nil {
		return
	}
	dir, err := os.MkdirTemp(tmp, "sound-")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	raw, pcm, room, track := filepath.Join(dir, "raw"), filepath.Join(dir, "pcm"), filepath.Join(dir, "room.wav"), filepath.Join(dir, "track.wav")
	if err = os.WriteFile(raw, b.Data, 0o644); err != nil {
		return
	}
	if err = run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-i", "file:"+raw,
		"-filter_complex", fmt.Sprintf("%s,apad,atrim=end_sample=%d[o]", steadySound, samples(was.frames)), "-map", "[o]", "-c:a", "pcm_f32le", "-f", "f32le", pcm); err != nil {
		return
	}
	spans := make([]span, 0, len(said.Lines))
	for _, x := range words {
		spans = append(spans, span{x.To - hushBefore, x.To + x.End - x.Start + hushAfter})
	}
	if len(words) == 0 {
		for _, x := range said.Lines {
			spans = append(spans, span{x.Start - hushBefore, x.End + hushAfter})
		}
	}
	if r.Job.Type == "resound" {
		more, err := p.murmurs(ctx, l.take.ID, spans)
		if err != nil {
			return res, err
		}
		spans = append(spans, more...)
	}
	if err = hushFile(pcm, spans); err != nil {
		return
	}
	if err = run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-f", "f32le", "-ar", strconv.Itoa(voiceRate), "-ac", "2", "-i", "file:"+pcm,
		"-af", even, "-c:a", "pcm_f32le", room); err != nil {
		return
	}
	m, err := clip{path: room}.measure(ctx, func(float64) {})
	if err != nil {
		return res, fmt.Errorf("measure the sound: %w", err)
	}
	gain := 0.0
	if i, err := strconv.ParseFloat(m.I, 64); err == nil && !math.IsInf(i, 0) && !math.IsNaN(i) {
		want := roomLUFS
		if l.take.Voice != nil {
			want = underLUFS
		}
		gain = min(want-i, roomRaise)
	}
	args := []string{"-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-i", "file:" + room}
	filter := fmt.Sprintf("[0:a:0]volume=%.2fdB", gain)
	if l.take.Voice != nil {
		voice := p.S.Abs(*l.take.Voice)
		if moved(words) {
			if voice, err = moveVoice(ctx, dir, voice, words, was.frames); err != nil {
				return res, fmt.Errorf("move the lines to the lips: %w", err)
			}
		}
		args = append(args, "-i", "file:"+voice)
		filter += "[room];[1:a:0]aformat=sample_fmts=fltp:channel_layouts=stereo[voice];[voice][room]amix=inputs=2:normalize=0:duration=longest"
	}
	// The limiter only acts on a sudden loud noise.
	if err = run(ctx, "ffmpeg", append(args, "-filter_complex", fmt.Sprintf("%s,alimiter=limit=0.8:level=0,atrim=end_sample=%d[o]", filter, samples(was.frames)), "-map", "[o]", "-ac", "2", "-ar", strconv.Itoa(voiceRate), "-c:a", "pcm_s16le", track)...); err != nil {
		return
	}
	made := []domain.AssetFile{}
	drop := func() {
		for _, f := range made {
			p.S.RemoveFile(f)
		}
	}
	add := func(path, name string) (f domain.AssetFile, err error) {
		in, err := os.Open(path)
		if err != nil {
			return
		}
		defer in.Close()
		if f, err = p.S.WriteFile(l.project, filepath.Join("takes", l.take.ShotID), fmt.Sprintf("take-%d-%s", l.take.Number, name), in); err == nil {
			made = append(made, f)
		}
		return
	}
	// dub puts the track into a video without touching its picture.
	dub := func(video domain.AssetFile, name string) (f domain.AssetFile, err error) {
		out := filepath.Join(dir, name+".mp4")
		if err = run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-i", "file:"+p.S.Abs(video), "-i", "file:"+track,
			"-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-b:a", "256k", "-movflags", "+faststart", out); err != nil {
			return
		}
		return add(out, name)
	}
	snd, err := add(track, "sound")
	if err != nil {
		return
	}
	media, err := dub(*l.take.Media, "with-sound")
	if err != nil {
		drop()
		return
	}
	var up *domain.AssetFile
	if l.take.Upscaled != nil {
		f, err := dub(*l.take.Upscaled, "upscaled")
		if err != nil {
			drop()
			return res, err
		}
		up = &f
	}
	return queue.Result{Output: map[string]any{"file": snd.Name, "lufs": m.I, "gain_db": round3(gain), "phrases": words}, Discard: drop, Apply: func(t *store.T) error {
		k, err := t.Take(l.take.ID)
		if err != nil {
			return err
		}
		old := []*domain.AssetFile{k.Media, k.Sound}
		for _, f := range made {
			if err := t.InsertFile(l.project.ID, f); err != nil {
				return err
			}
		}
		k.Media, k.Sound = &media, &snd
		if up != nil {
			old = append(old, k.Upscaled)
			k.Upscaled = up
		}
		if err := t.SaveTake(k); err != nil {
			return err
		}
		return t.DropUnused(old...)
	}}, nil
}

// keep ends a step that adds a file to a take.
func (p *Pipeline) keep(l loaded, file domain.AssetFile, out any, set func(*domain.Take)) queue.Result {
	return queue.Result{Output: out, Apply: func(t *store.T) error {
		k, err := t.Take(l.take.ID)
		if err != nil {
			return err
		}
		if err := t.InsertFile(l.project.ID, file); err != nil {
			return err
		}
		set(&k)
		return t.SaveTake(k)
	}, Discard: func() { p.S.RemoveFile(file) }}
}

// enqueueUpscale brings an approved take to export size, if there is a model for it and it isn't done or under way.
func (p *Pipeline) enqueueUpscale(t *store.T, s domain.Shot, k domain.Take) error {
	if k.Upscaled != nil || isPicture(k.Media) {
		return nil
	}
	proj, err := t.ShotProject(s.ID)
	if err != nil {
		return err
	}
	a, err := t.AgentFor(proj.ID, domain.RoleUpscaler)
	if err != nil || a.ModelID == nil {
		return err
	}
	open, err := openJobs(t, s.ID, k.ID, "upscale")
	if err != nil || len(open) > 0 {
		return err
	}
	before, err := openJobs(t, s.ID, k.ID, "resound")
	if err != nil {
		return err
	}
	_, err = t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, TakeID: k.ID, Type: "upscale", Agent: domain.RoleUpscaler, Title: fmt.Sprintf("Upscale: %s, take %d", s.Title, k.Number), DependsOn: before, Input: map[string]any{}})
	return err
}

// openJobs lists the unfinished jobs of a take of these types.
func openJobs(t *store.T, shotID, takeID string, types ...string) ([]string, error) {
	js, err := t.Jobs(store.JobFilter{ShotID: shotID})
	out := []string{}
	for _, j := range js {
		if slices.Contains(types, j.Type) && j.TakeID != nil && *j.TakeID == takeID && j.FinishedAt == nil {
			out = append(out, j.ID)
		}
	}
	return out, err
}

func (p *Pipeline) upscale(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	if l.take.Media == nil {
		return res, queue.Permanent{Err: errors.New("this take has no video")}
	}
	a, err := adapter.For(l.model)
	if err != nil {
		return res, queue.Permanent{Err: err}
	}
	q := adapter.MediaRequest{Kind: "upscale", Seed: l.take.Seed}
	if q.Width, q.Height, err = store.ExportSize(l.project.Aspect); err != nil {
		return
	}
	if q.Videos, err = p.blobs([]domain.AssetFile{*l.take.Media}); err != nil {
		return
	}
	b, err := a.Media(ctx, l.model, q, r.Job.ExternalID, r.Progress)
	if err != nil {
		if errors.Is(err, adapter.ErrUnsupported) {
			err = queue.Permanent{Err: err}
		}
		return
	}
	tmp := filepath.Join(p.S.Root, "tmp")
	if err = os.MkdirAll(tmp, 0o755); err != nil {
		return
	}
	dir, err := os.MkdirTemp(tmp, "upscale-")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	raw, out := filepath.Join(dir, "raw"), filepath.Join(dir, "out.mp4")
	if err = os.WriteFile(raw, b.Data, 0o644); err != nil {
		return
	}
	was, err := probe(ctx, p.S.Abs(*l.take.Media))
	if err != nil {
		return
	}
	now, err := probe(ctx, raw)
	if err != nil {
		return
	}
	if now.frames != was.frames {
		return res, fmt.Errorf("the upscaled video has %d frames instead of %d", now.frames, was.frames)
	}
	// At this small a step the model draws skin and cloth too harshly, so only a third of its detail is used.
	// It only sees pictures: the sound comes from the take, unchanged.
	size := fmt.Sprintf("%d:%d", now.srcW, now.srcH)
	mix := fmt.Sprintf("[1:v:0]scale=%s:force_original_aspect_ratio=increase:flags=lanczos,crop=%s,setsar=1,format=yuv420p[was];[0:v:0]setsar=1,format=yuv420p[now];[now][was]blend=all_mode=normal:all_opacity=%g[v]", size, size, upscaleShare)
	if err = run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-i", "file:"+raw, "-i", "file:"+p.S.Abs(*l.take.Media),
		"-filter_complex", mix, "-map", "[v]", "-map", "1:a:0?", "-c:v", "libx264", "-preset", "medium", "-crf", "14", "-c:a", "copy", "-movflags", "+faststart", out); err != nil {
		return
	}
	f, err := os.Open(out)
	if err != nil {
		return
	}
	defer f.Close()
	file, err := p.S.WriteFile(l.project, filepath.Join("takes", l.take.ShotID), fmt.Sprintf("take-%d-upscaled", l.take.Number), f)
	if err != nil {
		return
	}
	return p.keep(l, file, map[string]any{"file": file.Name, "width": now.srcW, "height": now.srcH}, func(k *domain.Take) { k.Upscaled = &file }), nil
}
