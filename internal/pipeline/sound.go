package pipeline

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// How loud the room is. Under speech it stays far enough down that every word is clear.
const (
	roomLUFS     = -24.0
	roomUnder    = -34.0
	roomRaise    = 12.0 // dB at most: more would only bring up noise
	upscaleShare = 0.5
	soundFrame   = 32 // the picture of a sound render is thrown away, so it is as small as it can be
)

// soundPrompt describes only what is heard besides voices. A prompt that mentions speech gets speech.
func soundPrompt(spec domain.ShotSpec) string {
	sound := sentence(spec.Sound)
	if sound == "" {
		sound = "Quiet natural room tone."
	}
	return "subject_definitions:\nN/A\n\nsummary:\ntext generation — A quiet moment, recorded close to what moves. " + sound +
		"\n\nretention_analysis:\nN/A\n\ndetailed_description:\n[Shot 1] A static close view of the things that make these sounds: " + sound +
		"\n\noverall_soundscape:\n" + sound + " Dry, close, detailed location recording.\n\nnon_diegetic_music:\nN/A"
}

// sound is the sound step: it makes the room and everything that moves audible, and lays the spoken lines over it.
// The renderer then gets the finished track, so what is seen fits what is heard.
func (p *Pipeline) sound(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	a, err := adapter.For(l.model)
	if err != nil {
		return res, queue.Permanent{Err: err}
	}
	frames := Frames(l.take.Spec.DurationS)
	if l.take.Voice != nil {
		sec, err := wavSeconds(p.S.Abs(*l.take.Voice))
		if err != nil {
			return res, err
		}
		frames = int(math.Round(sec * exportFPS))
	}
	q := adapter.MediaRequest{Kind: "sound", Prompt: soundPrompt(l.take.Spec), Width: soundFrame, Height: soundFrame, Frames: frames, Seed: l.take.Seed}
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
	raw, track := filepath.Join(dir, "raw"), filepath.Join(dir, "track.wav")
	if err = os.WriteFile(raw, b.Data, 0o644); err != nil {
		return
	}
	m, err := clip{path: raw}.measure(ctx, func(float64) {})
	if err != nil {
		return res, fmt.Errorf("measure the sound: %w", err)
	}
	aim := roomLUFS
	if l.take.Voice != nil {
		aim = roomUnder
	}
	gain := 0.0
	if i, err := strconv.ParseFloat(m.I, 64); err == nil && !math.IsInf(i, 0) && !math.IsNaN(i) {
		gain = min(aim-i, roomRaise)
	}
	args := []string{"-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-i", "file:" + raw}
	filter := fmt.Sprintf("%s,volume=%.2fdB,apad,atrim=end_sample=%d", steadySound, gain, samples(frames))
	if l.take.Voice != nil {
		args = append(args, "-i", "file:"+p.S.Abs(*l.take.Voice))
		filter += "[room];[1:a:0]aformat=sample_fmts=fltp:channel_layouts=stereo[voice];[voice][room]amix=inputs=2:normalize=0:duration=first"
	}
	// The limiter only acts on a sudden loud noise.
	if err = run(ctx, "ffmpeg", append(args, "-filter_complex", filter+",alimiter=limit=0.8:level=0[o]", "-map", "[o]", "-ac", "2", "-ar", strconv.Itoa(voiceRate), "-c:a", "pcm_s16le", track)...); err != nil {
		return
	}
	f, err := os.Open(track)
	if err != nil {
		return
	}
	defer f.Close()
	file, err := p.S.WriteFile(l.project, filepath.Join("takes", l.take.ShotID), fmt.Sprintf("take-%d-sound", l.take.Number), f)
	if err != nil {
		return
	}
	return p.keep(l, file, map[string]any{"file": file.Name, "lufs": m.I, "gain_db": round3(gain)}, func(k *domain.Take) { k.Sound = &file }), nil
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
	open, err := upscaling(t, s.ID, k.ID)
	if err != nil || len(open) > 0 {
		return err
	}
	_, err = t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, TakeID: k.ID, Type: "upscale", Agent: domain.RoleUpscaler, Title: fmt.Sprintf("Upscale: %s, take %d", s.Title, k.Number), Input: map[string]any{}})
	return err
}

// upscaling lists the unfinished upscale jobs of a take.
func upscaling(t *store.T, shotID, takeID string) ([]string, error) {
	js, err := t.Jobs(store.JobFilter{ShotID: shotID})
	out := []string{}
	for _, j := range js {
		if j.Type == "upscale" && j.TakeID != nil && *j.TakeID == takeID && j.FinishedAt == nil {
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
	// At this small a step the model draws skin and cloth too harshly, so only half of its detail is used.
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
