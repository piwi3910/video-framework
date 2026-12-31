package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// Silence around the lines, in seconds, so nobody starts or stops in the middle of a word.
const (
	voiceLead = 0.8
	voiceGap  = 0.4
	voiceTail = 1.0
	voiceRate = 48000
	cutLead   = 0.3 // after a cut, before somebody speaks
	cutTail   = 0.35
)

// A rule of a voice item that starts like this holds the words of its sample. The copy is closer with it.
const sampleSays = "the sample says:"

// sampleOf finds the voice of a character: a voice item that belongs to it, or its own sound file.
func sampleOf(refs []RefItem, character string) (f *domain.AssetFile, says string) {
	for _, r := range refs {
		child := r.Item.Kind == domain.KindVoice && r.Item.ParentID != nil && *r.Item.ParentID == character
		if !child && (r.Item.ID != character || f != nil) {
			continue
		}
		for _, x := range r.Version.Files {
			if x.Role == "audio" {
				f, says = &x, ""
				for _, s := range r.Version.Rules {
					if s = strings.TrimSpace(s); strings.HasPrefix(strings.ToLower(s), sampleSays) {
						says = strings.Trim(strings.TrimSpace(s[len(sampleSays):]), `"`)
					}
				}
			}
		}
	}
	return
}

// haveSamples tells whether every speaker has a voice to copy. If one hasn't, the renderer makes all voices,
// because one take can't mix both ways.
func haveSamples(t *store.T, s domain.Shot, spec domain.ShotSpec) (bool, error) {
	refs := []RefItem{}
	for _, r := range s.Refs {
		x, err := RefItem{}, error(nil)
		if x.Item, err = t.Item(r.ItemID); err != nil {
			return false, err
		}
		if x.Version, err = t.Version(r.VersionID); err != nil {
			return false, err
		}
		refs = append(refs, x)
	}
	for _, d := range spec.Dialogue {
		if f, _ := sampleOf(refs, d.SpeakerItemID); f == nil {
			return false, nil
		}
	}
	return true, nil
}

// speech is the voice step: it speaks every line and lays them on one track that is as long as the take.
func (p *Pipeline) speech(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in struct {
		Like string `json:"like"`
	}
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	if in.Like != "" {
		return p.sameVoice(ctx, l, in.Like)
	}
	a, err := adapter.For(l.model)
	if err != nil {
		return res, queue.Permanent{Err: err}
	}
	tmp := filepath.Join(p.S.Root, "tmp")
	if err = os.MkdirAll(tmp, 0o755); err != nil {
		return
	}
	dir, err := os.MkdirTemp(tmp, "voice-")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)

	n := len(l.take.Spec.Dialogue)
	cuts := l.take.Spec.Cuts
	said := []spoken{}
	for i, d := range l.take.Spec.Dialogue {
		q := adapter.MediaRequest{Kind: "speech", Prompt: strings.TrimSpace(d.Line), Language: l.project.Language, Seed: l.take.Seed + int64(i)}
		sample, says := sampleOf(l.refs, d.SpeakerItemID)
		if sample == nil {
			return res, queue.Permanent{Err: fmt.Errorf("the speaker of %q has no voice sample. Add a voice to this character in the library, and to this shot", d.Line)}
		}
		if q.Audio, err = p.blobs([]domain.AssetFile{*sample}); err != nil {
			return
		}
		q.Says = says
		b, err := a.Media(ctx, l.model, q, "", r.Progress)
		if err != nil {
			if errors.Is(err, adapter.ErrUnsupported) {
				err = queue.Permanent{Err: err}
			}
			return res, err
		}
		raw, clean := filepath.Join(dir, fmt.Sprintf("raw%d", i)), filepath.Join(dir, fmt.Sprintf("line%d.wav", i))
		if err := os.WriteFile(raw, b.Data, 0o644); err != nil {
			return res, err
		}
		// Quiet ends go, so the pauses are ours. Then every line gets the same loudness. These are two runs because
		// loudnorm can wait forever for a silenceremove in the same chain (seen in ffmpeg 6.1).
		const trim = "silenceremove=start_periods=1:start_threshold=-50dB:start_silence=0.05"
		cut := filepath.Join(dir, fmt.Sprintf("cut%d.wav", i))
		for _, step := range [][3]string{{raw, trim + ",areverse," + trim + ",areverse", cut}, {cut, "loudnorm=I=-19:TP=-2:LRA=11", clean}} {
			if err := run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-protocol_whitelist", "file", "-i", "file:"+step[0],
				"-af", step[1], "-ac", "1", "-ar", strconv.Itoa(voiceRate), "-c:a", "pcm_s16le", step[2]); err != nil {
				return res, err
			}
		}
		sec, err := wavSeconds(clean)
		if err != nil {
			return res, err
		}
		if sec < 0.1 {
			return res, fmt.Errorf("the voice model said nothing for %q", d.Line)
		}
		said = append(said, spoken{d.Line, clean, d.Cut, sec})
		r.Progress(float64(i+1)/float64(n+1), "")
	}
	// Lines that are only just too long are said a little faster. Nobody hears it, and a refused take costs minutes.
	var g laid
	for _, tempo := range []float64{1, 1.05, 1.1, 1.15} {
		if g = lay(said, cuts, l.take.Spec.DurationS, tempo); g.frames <= Frames(15) {
			break
		}
	}
	if g.frames > Frames(15) {
		return res, queue.Permanent{Err: fmt.Errorf("the lines need %.1f s, and a shot lasts at most 15 s with room around them. Split the shot", g.need)}
	}
	args, filter, mix := []string{"-v", "error", "-nostdin"}, "", ""
	for i, x := range said {
		args = append(args, "-i", x.file)
		filter += fmt.Sprintf("[%d:a]atempo=%g,adelay=%d:all=1[a%d];", i, g.tempo, int(g.at[i]*1000), i)
		mix += fmt.Sprintf("[a%d]", i)
	}
	out, starts, frames := g.lines, g.starts, g.frames
	track := filepath.Join(dir, "track.wav")
	args = append(args, "-filter_complex", filter+mix+fmt.Sprintf("amix=inputs=%d:normalize=0:duration=longest,apad,atrim=end_sample=%d[o]", n, samples(frames)),
		"-map", "[o]", "-ac", "2", "-ar", strconv.Itoa(voiceRate), "-c:a", "pcm_s16le", "-y", track)
	if err = run(ctx, "ffmpeg", args...); err != nil {
		return
	}
	f, err := os.Open(track)
	if err != nil {
		return
	}
	defer f.Close()
	file, err := p.S.WriteFile(l.project, filepath.Join("takes", l.take.ShotID), fmt.Sprintf("take-%d-voice", l.take.Number), f)
	if err != nil {
		return
	}
	return queue.Result{Output: map[string]any{"lines": out, "cuts": starts, "seconds": round3(float64(frames) / exportFPS), "file": file.Name},
		Apply: func(t *store.T) error {
			k, err := t.Take(l.take.ID)
			if err != nil {
				return err
			}
			if err := t.InsertFile(l.project.ID, file); err != nil {
				return err
			}
			k.Voice = &file
			return t.SaveTake(k)
		},
		Discard: func() { p.S.RemoveFile(file) }}, nil
}

type spoken struct {
	line, file string
	cut        int
	seconds    float64
}

// laid is when every line is said, and when every cut begins.
type laid struct {
	lines  []map[string]any
	at     []float64
	starts []float64
	frames int
	need   float64
	tempo  float64
}

// lay puts recorded lines into the cuts of a shot. A cut lasts as long as planned, or as its lines need.
func lay(said []spoken, cuts []domain.Cut, whole, tempo float64) (g laid) {
	g.tempo, g.starts = tempo, []float64{0}
	at, end := voiceLead, 0.0
	next := func(c int) {
		for len(g.starts) < c {
			i := len(g.starts) - 1
			from := g.starts[i] + cuts[i].Seconds
			if len(g.at) > 0 {
				from = max(from, end+cutTail)
			}
			g.starts = append(g.starts, math.Round(from*exportFPS)/exportFPS)
			at = max(at, g.starts[i+1]+cutLead)
		}
	}
	for _, x := range said {
		if len(cuts) > 0 {
			next(max(x.cut, 1))
		}
		end = at + x.seconds/tempo
		g.at = append(g.at, at)
		g.lines = append(g.lines, map[string]any{"line": x.line, "start_s": round3(at), "end_s": round3(end)})
		at = end + voiceGap
	}
	if len(cuts) > 0 {
		next(len(cuts))
		whole = g.starts[len(cuts)-1] + cuts[len(cuts)-1].Seconds
	}
	g.need = max(whole, end+voiceTail)
	g.frames = Frames(g.need)
	return
}

func samples(frames int) int { return frames * voiceRate / exportFPS }

func run(ctx context.Context, name string, args ...string) error {
	var errs bytes.Buffer
	c := exec.CommandContext(ctx, name, args...)
	c.Stderr = &errs
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s: %w: %s", name, err, tail(errs.String()))
	}
	return nil
}

func wavSeconds(path string) (float64, error) {
	b, err := exec.Command("ffprobe", "-v", "error", "-protocol_whitelist", "file", "-show_entries", "format=duration", "-of", "csv=p=0", "file:"+path).Output()
	if err != nil {
		return 0, fmt.Errorf("read the length of the voice: %w", err)
	}
	return strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
}

// follow makes a render use the recorded lines instead of inventing a voice.
func (p *Pipeline) follow(q *adapter.MediaRequest, voice domain.AssetFile) error {
	b, err := p.blobs([]domain.AssetFile{voice})
	if err != nil {
		return err
	}
	sec, err := wavSeconds(p.S.Abs(voice))
	if err != nil {
		return err
	}
	q.Speech, q.Audio, q.Frames = &b[0], nil, int(math.Round(sec*exportFPS))
	q.Prompt = withoutSamples(q.Prompt)
	return nil
}

// withoutSamples drops the voice samples from a prompt: the recording itself says how it sounds.
func withoutSamples(prompt string) string {
	out := []string{}
	for _, l := range strings.Split(prompt, "\n") {
		if !strings.HasPrefix(l, "<Audio ") {
			out = append(out, l)
		}
	}
	return strings.Replace(strings.Join(out, "\n"), " + audio reference", "", 1)
}
