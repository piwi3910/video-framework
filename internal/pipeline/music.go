package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

const (
	musicLeast = 10.0 // seconds
	musicMost  = 600.0
	musicExtra = 2.0 // longer than the episode, so its own ending is cut off
	briefMost  = 2000

	musicLUFS  = -30.0 // while nobody speaks
	mixLUFS    = -16.0
	musicIn    = 0.5 // fades, in seconds
	musicOut   = 1.5
	musicCross = 2.0 // where a short track starts again
)

type musicInput struct {
	MusicID string `json:"music_id"`
}

// Compose queues a track for an episode: the text model orders it, the music model plays it.
func (p *Pipeline) Compose(t *store.T, episodeID, brief string, seconds float64, w When) (m domain.Music, err error) {
	e, err := t.Episode(episodeID)
	if err != nil {
		return
	}
	if brief = strings.TrimSpace(brief); len(brief) > briefMost {
		return m, domain.Bad("Keep the brief under %d characters.", briefMost)
	}
	if seconds == 0 {
		cues, err := episodeCues(t, episodeID)
		if err != nil {
			return m, err
		}
		if len(cues) == 0 {
			return m, domain.Busy("This episode has no shots yet, so nobody knows how long the music should be. Add shots, or give a length.")
		}
		last := cues[len(cues)-1]
		seconds = min(musicMost, max(musicLeast, math.Ceil(last.start+last.seconds+musicExtra)))
	}
	if !(seconds >= musicLeast && seconds <= musicMost) {
		return m, domain.Bad("Music lasts %g to %g seconds.", musicLeast, musicMost)
	}
	for _, x := range []struct{ role, ask string }{
		{domain.RoleComposer, "Point the Composer agent to a music model first, under Agents and models."},
		{domain.RoleChat, "Point the Chat agent to a model first, under Agents and models. It writes the order for the composer."},
	} {
		a, err := t.AgentFor(e.ProjectID, x.role)
		if err != nil {
			return m, err
		}
		if a.ModelID == nil {
			return m, domain.Busy("%s", x.ask)
		}
	}
	m = domain.Music{ID: store.NewID(), EpisodeID: e.ID, Brief: brief, Seconds: seconds}
	add := func(typ, role, title string, deps ...string) (domain.Job, error) {
		return t.Enqueue(store.NewJob{ProjectID: e.ProjectID, Type: typ, Agent: role, Title: fmt.Sprintf("%s: episode %d, %s", title, e.Number, e.Title), Priority: w.Priority, RunAfter: w.RunAfter, DependsOn: deps, Input: musicInput{m.ID}})
	}
	order, err := add("score", domain.RoleChat, "Plan music")
	if err != nil {
		return
	}
	j, err := add("music", domain.RoleComposer, "Make music", order.ID)
	if err != nil {
		return
	}
	m.JobID = j.ID
	return t.CreateMusic(m)
}

// musicChanged tells the GUI that a track's job ended or started again.
func musicChanged(t *store.T, j domain.Job) error {
	var in musicInput
	if err := json.Unmarshal(j.Input, &in); err != nil {
		return err
	}
	t.Emit("music", in.MusicID, j.ProjectID)
	return nil
}

// cue is a shot with its place in the episode. A take has its real length, a shot without one its planned length.
type cue struct {
	scene          domain.Scene
	spec           domain.ShotSpec
	start, seconds float64
}

func episodeCues(t *store.T, episodeID string) (out []cue, err error) {
	takes, err := t.EpisodeShots(episodeID)
	if err != nil {
		return
	}
	scenes, err := t.Scenes(episodeID)
	if err != nil {
		return
	}
	at := 0.0
	for _, s := range takes {
		c := cue{start: at}
		for _, sc := range scenes {
			if sc.Number == s.Scene {
				c.scene = sc
			}
		}
		if s.TakeID != "" {
			k, err := t.Take(s.TakeID)
			if err != nil {
				return nil, err
			}
			c.spec = k.Spec
		} else {
			sh, err := t.Shot(s.ShotID)
			if err != nil {
				return nil, err
			}
			c.spec = sh.Spec
		}
		c.seconds = float64(Frames(c.spec.DurationS)) / exportFPS
		at += c.seconds
		out = append(out, c)
	}
	return
}

// order is what the text model decides. Code puts the caption together, so nothing is forgotten.
type order struct {
	Style       string `json:"style"`
	Instruments string `json:"instruments"`
	BPM         int    `json:"bpm"`
	Key         string `json:"key"`
	MoodCurve   string `json:"mood_curve"`
	Mix         string `json:"mix"`
}

func (o order) caption() string {
	s := fmt.Sprintf("%s Instrumental, no vocals, no choir, %d BPM, 4/4, %s.\nInstrumentation: %s\nMood: %s\nProduction: %s Restrained underscore that stays under dialogue, soft dynamics, no lead melody in the range of the voice, no sudden hits.",
		sentence(o.Style), o.BPM, noStop(o.Key), sentence(o.Instruments), sentence(o.MoodCurve), sentence(o.Mix))
	return firstRunes(s, 3500) // the model reads 4096 characters
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	return string(r[:min(len(r), n)])
}

func (p *Pipeline) music(ctx context.Context, j domain.Job) (m domain.Music, err error) {
	var in musicInput
	if err = json.Unmarshal(j.Input, &in); err != nil {
		return
	}
	err = p.S.Do(ctx, func(t *store.T) (err error) { m, err = t.Music(in.MusicID); return })
	return
}

// score writes the order for the music model from the story and the user's brief.
func (p *Pipeline) score(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	m, err := p.music(ctx, r.Job)
	if err != nil {
		return
	}
	var q strings.Builder
	err = p.S.Do(ctx, func(t *store.T) error {
		if l.agent, err = t.AgentFor(l.project.ID, domain.RoleComposer); err != nil {
			return err
		}
		e, err := t.Episode(m.EpisodeID)
		if err != nil {
			return err
		}
		items, err := t.Items(l.project.ID, "")
		if err != nil {
			return err
		}
		names := map[string]string{}
		for _, i := range items {
			names[i.ID] = i.Name
		}
		cues, err := episodeCues(t, e.ID)
		if err != nil {
			return err
		}
		fmt.Fprintf(&q, "Project: %s\n%s\nStyle of the picture: %s\n\nEpisode %d: %s\n%s\n", l.project.Name, l.project.Description, l.project.Style, e.Number, e.Title, e.Synopsis)
		for i, c := range cues {
			if i == 0 || cues[i-1].scene.ID != c.scene.ID {
				fmt.Fprintf(&q, "\nScene %d, %s. %s\n", c.scene.Number, c.scene.Title, c.scene.Description)
			}
			fmt.Fprintf(&q, "%.0f s: %s\n", c.start, c.spec.Action)
			if s := lines(c.spec.Dialogue, names); s != "" {
				q.WriteString(s + "\n")
			}
		}
		return nil
	})
	if err != nil {
		return
	}
	fmt.Fprintf(&q, "\nThe track lasts %.0f seconds.\n", m.Seconds)
	if m.Brief != "" {
		fmt.Fprintf(&q, "Brief from the user: %s\n", m.Brief)
	}
	o, err := chat[order](ctx, l, adapter.ChatRequest{User: q.String(), Schema: inOrder{
		{"style", describe("genre and overall character in one phrase")}, {"instruments", describe("three to six instruments and how they are played")},
		{"bpm", map[string]any{"type": "integer", "minimum": 40, "maximum": 180}}, {"key", describe("such as D minor")},
		{"mood_curve", describe("how the mood moves from start to end, in order")}, {"mix", describe("space, brightness and dynamics")}}})
	if err != nil {
		return
	}
	if strings.TrimSpace(o.Style) == "" || strings.TrimSpace(o.Instruments) == "" || o.BPM < 40 || o.BPM > 180 {
		return res, errors.New("the order for the music has no style, instruments or usable tempo")
	}
	caption := o.caption()
	return queue.Result{Output: map[string]any{"caption": caption, "order": o}, Apply: func(t *store.T) error { return t.SaveMusicCaption(m.ID, caption) }}, nil
}

func describe(s string) map[string]any { return map[string]any{"type": "string", "description": s} }

// compose renders the track.
func (p *Pipeline) compose(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	m, err := p.music(ctx, r.Job)
	if err != nil {
		return
	}
	q := adapter.MediaRequest{Kind: "music", Prompt: m.Caption, Seconds: m.Seconds, Seed: seed()}
	f, err := p.media(ctx, r, l, q, "music", fmt.Sprintf("music-%d", m.Number))
	if err != nil {
		return
	}
	drop := func() { p.S.RemoveFile(f) }
	if !strings.HasPrefix(f.Mime, "audio/") {
		drop()
		return res, queue.Permanent{Err: fmt.Errorf("the music model sent %s instead of sound", f.Mime)}
	}
	sec, err := wavSeconds(p.S.Abs(f))
	if err == nil && sec < 1 {
		err = errors.New("the music model made less than a second of sound")
	}
	if err != nil {
		drop()
		return
	}
	m.Media, m.Seconds = &f, round3(sec)
	return queue.Result{Output: map[string]any{"file": f.Name, "seed": q.Seed, "seconds": m.Seconds}, Apply: func(t *store.T) error { return t.FinishMusic(m) }, Discard: drop}, nil
}

const asStereo = "aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo"

// sound runs ffmpeg on sound files and writes one WAV. in holds the options and files to read.
func sound(ctx context.Context, out, graph string, in ...string) error {
	args := append([]string{"-v", "error", "-protocol_whitelist", "file"}, in...)
	_, err := ffmpeg(ctx, func(float64) {}, append(args, "-filter_complex", graph+"[o]", "-map", "[o]", "-c:a", "pcm_f32le", "file:"+out)...)
	return err
}

// bed makes a track exactly as long as the episode. A long one is cut, and a short one plays again and again:
// its end runs into its start, so the seam can't be heard.
func bed(ctx context.Context, dir, track string, total float64) (string, error) {
	whole, out := filepath.Join(dir, "track.wav"), filepath.Join(dir, "bed.wav")
	if err := sound(ctx, whole, "[0:a:0]"+asStereo, "-i", "file:"+track); err != nil {
		return "", err
	}
	have, err := wavSeconds(whole)
	if err != nil {
		return "", err
	}
	in, from := []string{"-i", "file:" + whole}, "[0:a]"
	if have < total {
		// The loop is the track without its first x seconds, with those mixed into its end.
		x := min(musicCross, have/4)
		head, loop := []string{"-t", fmt.Sprintf("%.6f", x), "-i", "file:" + whole}, filepath.Join(dir, "loop.wav")
		if err := sound(ctx, loop, fmt.Sprintf("[0:a][1:a]acrossfade=d=%.6f:c1=qsin:c2=qsin", x), append([]string{"-ss", fmt.Sprintf("%.6f", x), "-i", "file:" + whole}, head...)...); err != nil {
			return "", err
		}
		in, from = append(head, "-stream_loop", "-1", "-i", "file:"+loop), "[0:a][1:a]concat=n=2:v=0:a=1,"
	}
	end := min(total, musicOut)
	return out, sound(ctx, out, fmt.Sprintf("%satrim=0:%.6f,asetpts=PTS-STARTPTS,apad=whole_dur=%.6f,afade=t=in:d=%g,afade=t=out:st=%.6f:d=%g", from, total, total, min(total, musicIn), total-end, end), in...)
}

// mixNote says how loud things are, for the job's output.
type mixNote struct {
	Track string   `json:"track"`
	Gain  float64  `json:"track_gain_db"`
	Dry   *float64 `json:"lufs_without_music"`
	LUFS  *float64 `json:"lufs"`
}

// duck is how the sound of shots with lines pushes the music down: about 8 dB under speech at the usual loudness.
const duck = "sidechaincompress=threshold=0.03:ratio=3:knee=4:attack=80:release=500:detection=rms:link=average"

// limit holds the peaks. It works at four times the rate, because a true peak lies between the samples,
// and leaves room for what AAC adds.
const limit = "aresample=192000,alimiter=limit=0.76:attack=5:release=50:level=0,aresample=48000"

func loudnessOf(ctx context.Context, path string) (*float64, error) {
	m, err := clip{path: path}.measure(ctx, func(float64) {})
	if err != nil {
		return nil, err
	}
	v, err := strconv.ParseFloat(m.I, 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return nil, nil // silent
	}
	return &v, nil
}

// mix puts a track under the joined sound of an episode and returns the file with the result.
// The voices set the level, not the mix: long pauses with quiet music would make the voices too loud.
func mix(ctx context.Context, dir, list, track string, x domain.Export, talks []bool) (out string, note mixNote, err error) {
	dry := filepath.Join(dir, "sound.wav")
	if err = sound(ctx, dry, "[0:a:0]"+asStereo, "-f", "concat", "-i", "file:"+list); err != nil {
		return out, note, fmt.Errorf("join the sound: %w", err)
	}
	low, err := bed(ctx, dir, track, x.DurationS)
	if err != nil {
		return out, note, fmt.Errorf("fit the music: %w", err)
	}
	if note.Dry, err = loudnessOf(ctx, dry); err != nil {
		return
	}
	is, err := loudnessOf(ctx, low)
	if err != nil {
		return
	}
	gain, want := 0.0, mixLUFS // an episode without sound of its own is carried by the music
	if note.Dry != nil && *note.Dry >= quietLUFS {
		gain, want = mixLUFS-*note.Dry, musicLUFS
	}
	if slices.Contains(talks, true) {
		gain = min(gain, 2) // the lines have their loudness already. Quiet shots around them are no reason to shout
	}
	if is != nil {
		note.Gain = round3(want - *is)
	}
	key := "" // wind or traffic in a shot without lines doesn't push the music down
	for i, s := range x.Shots {
		if !talks[i] {
			key += fmt.Sprintf("volume=0:enable='between(t,%g,%g)',", s.StartS, s.StartS+s.DurationS)
		}
	}
	out = filepath.Join(dir, "mix.wav")
	if err = sound(ctx, out, fmt.Sprintf("[0:a]volume=%gdB,asplit=2[s][k];[k]%sanull[key];[1:a]volume=%gdB[m];[m][key]%s[under];[s][under]amix=inputs=2:normalize=0:duration=first,%s", gain, key, note.Gain, duck, limit), "-i", "file:"+dry, "-i", "file:"+low); err != nil {
		return out, note, fmt.Errorf("mix the music: %w", err)
	}
	note.LUFS, err = loudnessOf(ctx, out)
	return
}
