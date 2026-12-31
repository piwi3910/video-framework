package pipeline

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// An export makes one normalised segment per shot and joins the segments without encoding the picture again.
// Working shot by shot keeps memory flat: one filter graph would open every clip of the episode at once.
const (
	exportFPS    = 24
	exportRate   = 48000
	loudTarget   = "I=-16:TP=-1.5:LRA=20" // the wide range lets loudnorm use one steady gain where the peaks allow it
	lineLUFS     = -16.0                  // the spoken lines of a shot
	quietLUFS    = -40.0                  // below this a clip is room tone at most, and raising it only raises noise
	joinFadeS    = 0.02
	roomShotLUFS = -26.0 // a shot without lines: 10 dB under the speech
	shareSound   = 0.1   // of a clip's progress goes to measuring its sound
	shareJoined  = 0.97
)

type exportInput struct {
	ExportID string `json:"export_id"`
}

func isPicture(f *domain.AssetFile) bool { return strings.HasPrefix(f.Mime, "image/") }

// ExportOptions are the user's choices for one video. Captions and music are on unless they are switched off.
type ExportOptions struct {
	IncludeUnapproved bool  `json:"include_unapproved"`
	Captions          *bool `json:"captions"`
	Music             *bool `json:"music"`
	When
}

// Export queues one video of an episode with the takes and the music that are chosen now.
func (p *Pipeline) Export(t *store.T, episodeID string, o ExportOptions) (x domain.Export, err error) {
	unapproved, w := o.IncludeUnapproved, o.When
	e, err := t.Episode(episodeID)
	if err != nil {
		return
	}
	shots, err := t.EpisodeShots(episodeID)
	if err != nil {
		return
	}
	if len(shots) == 0 {
		return x, domain.Busy("This episode has no shots yet.")
	}
	x = domain.Export{ID: store.NewID(), EpisodeID: e.ID, IncludeUnapproved: unapproved, Shots: []domain.ExportShot{}, Missing: []string{}, Captions: o.Captions == nil || *o.Captions}
	if o.Music == nil || *o.Music {
		if x.MusicID, err = t.ChosenMusic(e.ID); err != nil {
			return
		}
		if x.MusicID == "" && o.Music != nil {
			return x, domain.Busy("This episode has no music yet. Compose a track first, or export without music.")
		}
	}
	waiting, upscales := []string{}, []string{}
	for _, s := range shots {
		if !s.Approved && !unapproved {
			waiting = append(waiting, fmt.Sprintf("%q (scene %d, shot %d)", s.Title, s.Scene, s.Number))
			continue
		}
		if s.TakeID == "" {
			x.Missing = append(x.Missing, s.Title)
			continue
		}
		k, err := t.Take(s.TakeID)
		if err != nil {
			return x, err
		}
		if k.Media == nil {
			return x, domain.Busy("The approved take of %q has no video.", s.Title)
		}
		open, err := openJobs(t, s.ShotID, k.ID, "upscale", "resound")
		if err != nil {
			return x, err
		}
		upscales = append(upscales, open...)
		d := k.Spec.DurationS // the real length is known when the clip is read
		if !isPicture(k.Media) {
			d = float64(Frames(d)) / exportFPS
		}
		x.Shots = append(x.Shots, domain.ExportShot{ShotID: s.ShotID, TakeID: s.TakeID, Title: s.Title, StartS: round3(x.DurationS), DurationS: round3(d)})
		x.DurationS += d
	}
	if len(waiting) > 0 {
		return x, domain.Busy("Approve a take of every shot first, or include unapproved shots. Not approved: %s.", store.FirstFew(waiting))
	}
	if len(x.Shots) == 0 {
		return x, domain.Busy("No shot of this episode has a video yet.")
	}
	x.DurationS = round3(x.DurationS)
	j, err := t.Enqueue(store.NewJob{ProjectID: e.ProjectID, Type: "export", Title: fmt.Sprintf("Export episode %d: %s", e.Number, e.Title), Priority: w.Priority, RunAfter: w.RunAfter, DependsOn: upscales, Input: exportInput{x.ID}})
	if err != nil {
		return x, err
	}
	x.JobID = j.ID
	return t.CreateExport(x)
}

// exportChanged tells the GUI that an export's job ended or started again.
func exportChanged(t *store.T, j domain.Job) error {
	var in exportInput
	if err := json.Unmarshal(j.Input, &in); err != nil {
		return err
	}
	t.Emit("export", in.ExportID, j.ProjectID)
	return nil
}

func round3(x float64) float64 { return math.Round(x*1000) / 1000 }

func (p *Pipeline) export(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	var in exportInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var x domain.Export
	var ep domain.Episode
	var proj domain.Project
	var media []domain.AssetFile
	var voices []*domain.AssetFile // the recorded lines alone, for shots that have them
	var track *domain.AssetFile
	talks := []bool{} // which shots have lines
	said, quiet := [][]phrase{}, []map[string]string{}
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if x, err = t.Export(in.ExportID); err != nil {
			return
		}
		x.Uncaptioned = []string{} // a retry finds them again
		if ep, err = t.Episode(x.EpisodeID); err != nil {
			return
		}
		if proj, err = t.Project(ep.ProjectID); err != nil {
			return
		}
		for _, s := range x.Shots {
			k, err := t.Take(s.TakeID)
			if errors.Is(err, domain.ErrNotFound) || err == nil && k.Media == nil {
				return queue.Permanent{Err: fmt.Errorf("The take of %q was deleted. Start a new export.", s.Title)}
			}
			if err != nil {
				return err
			}
			media = append(media, *cmp.Or(k.Upscaled, k.Media))
			voices = append(voices, k.Voice)
			talks = append(talks, len(k.Spec.Dialogue) > 0)
			if !x.Captions {
				continue
			}
			ps, missing, err := phrasesOf(t, k)
			if err != nil {
				return err
			}
			if missing != "" {
				x.Uncaptioned = append(x.Uncaptioned, s.Title)
				quiet = append(quiet, map[string]string{"title": s.Title, "reason": missing})
			}
			said = append(said, ps)
		}
		if x.MusicID != "" {
			m, err := t.Music(x.MusicID)
			if errors.Is(err, domain.ErrNotFound) || err == nil && m.Media == nil {
				return queue.Permanent{Err: errors.New("The music was deleted. Start a new export.")}
			}
			if err != nil {
				return err
			}
			track = m.Media
		}
		return
	})
	if err != nil {
		return
	}
	w, h, err := store.ExportSize(proj.Aspect)
	if err != nil {
		return
	}
	tmp := filepath.Join(p.S.Root, "tmp") // beside the media: a long episode may not fit in /tmp
	if err = os.MkdirAll(tmp, 0o755); err != nil {
		return
	}
	dir, err := os.MkdirTemp(tmp, "export-")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)

	var total, done float64
	for _, s := range x.Shots {
		total += s.DurationS
	}
	last := 0.0
	progress := func(f float64) { // ffmpeg reports twice a second for every step; the GUI needs whole percents
		if f = min(f, 1); f-last >= 0.01 {
			last = f
			r.Progress(f, "")
		}
	}
	list := "ffconcat version 1.0\n"
	frames, notes := 0, []map[string]any{}
	words := []phrase{} // of the whole episode
	for i := range x.Shots {
		s := &x.Shots[i]
		c, err := probe(ctx, p.S.Abs(media[i]))
		if err != nil {
			return res, fmt.Errorf("read the take of %q: %w", s.Title, err)
		}
		c.w, c.h = w, h
		if isPicture(&media[i]) {
			c.picture, c.frames, c.sound = true, max(1, int(math.Round(s.DurationS*exportFPS))), false
		}
		share := s.DurationS / total * shareJoined
		note := map[string]any{"title": s.Title, "sound": c.sound}
		gain := ""
		if c.sound {
			m, err := c.measure(ctx, func(sec float64) { progress(done + share*shareSound*min(1, sec/c.seconds())) })
			if err != nil {
				return res, fmt.Errorf("measure the sound of %q: %w", s.Title, err)
			}
			gain, note["lufs"] = m.filter(), m.I
			if !talks[i] && slices.Contains(talks, true) {
				gain = m.background()
			}
			if talks[i] && voices[i] != nil {
				v, err := clip{path: p.S.Abs(*voices[i])}.measure(ctx, func(float64) {})
				if err != nil {
					return res, fmt.Errorf("measure the lines of %q: %w", s.Title, err)
				}
				note["lufs_lines"] = v.I
				gain = cmp.Or(v.lines(), gain)
			}
			note["evened"] = gain != ""
		}
		if x.Captions {
			if ps := inClip(said[i], c.seconds()); len(ps) > 0 {
				if h > w {
					fs, err := c.thumbs(ctx)
					if err != nil {
						return res, err
					}
					placeWords(ps, fs, p.faces(ctx, proj.ID, media[i]), w, h)
				}
				if c.captions, err = burn(dir, fmt.Sprintf("%04d.ass", i), ps, w, h); err != nil {
					return res, err
				}
				note["captions"] = len(ps)
				at := float64(frames) / exportFPS
				for _, q := range ps {
					words = append(words, phrase{text: q.text, start: at + q.start, end: at + q.end})
				}
			}
		}
		name := fmt.Sprintf("%04d.mov", i)
		if err := c.segment(ctx, gain, filepath.Join(dir, name), func(sec float64) {
			progress(done + share*(shareSound+(1-shareSound)*min(1, sec/c.seconds())))
		}); err != nil {
			return res, fmt.Errorf("convert the take of %q: %w", s.Title, err)
		}
		done += share
		list += fmt.Sprintf("file %s\nduration %.6f\n", name, c.seconds())
		s.StartS, s.DurationS = round3(float64(frames)/exportFPS), round3(c.seconds())
		frames += c.frames
		notes = append(notes, note)
	}
	x.DurationS = round3(float64(frames) / exportFPS)

	txt, out := filepath.Join(dir, "list.txt"), filepath.Join(dir, "out.mp4")
	if err = os.WriteFile(txt, []byte(list), 0o644); err != nil {
		return
	}
	join, from := []string{"-v", "error", "-protocol_whitelist", "file", "-f", "concat", "-i", "file:" + txt}, "0:a"
	var mixed *mixNote
	if track != nil {
		file, n, err := mix(ctx, dir, txt, p.S.Abs(*track), x, talks)
		if err != nil {
			return res, err
		}
		n.Track, mixed = track.Name, &n
		join, from = append(join, "-i", "file:"+file), "1:a"
	}
	if _, err = ffmpeg(ctx, func(sec float64) { progress(shareJoined + (1-shareJoined)*sec/x.DurationS) },
		append(join, "-map", "0:v", "-map", from, "-map_metadata", "-1", "-c:v", "copy", "-c:a", "aac", "-b:a", "256k", "-movflags", "+faststart", "file:"+out)...); err != nil {
		return res, fmt.Errorf("join the shots: %w", err)
	}
	f, err := os.Open(out)
	if err != nil {
		return
	}
	defer f.Close()
	title := store.Slug(ep.Title)
	title = strings.Trim(title[:min(len(title), 32)], "-") // the file name is cut at 48, and the version must survive
	file, err := p.S.WriteFile(proj, "episodes", fmt.Sprintf("%d-%s-v%d", ep.Number, title, x.Number), f)
	if err != nil {
		return
	}
	x.Media = &file
	if len(words) > 0 {
		s, err := p.S.WriteBeside(file, ".srt", "application/x-subrip", []byte(srt(words)))
		if err != nil {
			p.S.RemoveFile(file)
			return res, err
		}
		x.Subtitles = &s
	}
	return queue.Result{
		Output: map[string]any{"file": file.Name, "duration_s": x.DurationS, "width": w, "height": h, "shots": notes, "missing": x.Missing, "without_captions": quiet, "music": mixed},
		Apply:  func(t *store.T) error { return t.FinishExport(x) },
		Discard: func() {
			p.S.RemoveFile(file)
			if x.Subtitles != nil {
				p.S.RemoveFile(*x.Subtitles)
			}
		},
	}, nil
}

// clip is one take on its way to becoming a segment.
type clip struct {
	path    string
	picture bool // a still from the practice model
	sound   bool
	matrix  string // how its colours are stored
	frames  int    // how long it lasts in the export
	w, h    int
	srcW    int
	srcH    int

	captions string // the filter that draws them, or empty
}

// fit fills the frame when the shapes nearly match: 768x1344 is a hair wider than 9:16, and black
// lines at the edge would show. Any other shape keeps its whole picture, with bars.
func (c clip) fit() string {
	if c.srcW > 0 && c.srcH > 0 {
		if r := float64(c.srcW*c.h) / float64(c.srcH*c.w); r > 0.96 && r < 1.04 {
			return "increase"
		}
	}
	return "decrease"
}

func (c clip) seconds() float64 { return float64(c.frames) / exportFPS }

func probe(ctx context.Context, path string) (c clip, err error) {
	c = clip{path: path, matrix: "auto"}
	var errs bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-show_entries", "stream=codec_type,duration,color_space,width,height:format=duration", "-of", "json", "file:"+path)
	cmd.Stderr = &errs
	b, err := cmd.Output()
	if err != nil {
		return c, fmt.Errorf("%w: %s", err, tail(errs.String()))
	}
	var got struct {
		Streams []struct {
			Type     string `json:"codec_type"`
			Duration string `json:"duration"`
			Space    string `json:"color_space"`
			W        int    `json:"width"`
			H        int    `json:"height"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err = json.Unmarshal(b, &got); err != nil {
		return
	}
	video, length := false, got.Format.Duration
	for _, s := range got.Streams {
		switch {
		case s.Type == "audio":
			c.sound = true
		case s.Type == "video" && !video:
			video = true
			c.srcW, c.srcH = s.W, s.H
			if s.Duration != "" {
				length = s.Duration
			}
			if s.Space == "" || s.Space == "unknown" {
				c.matrix = "bt709" // what browsers assume at this size, so the export looks like the take did
			}
		}
	}
	if !video {
		return c, errors.New("the file has no picture")
	}
	sec, _ := strconv.ParseFloat(length, 64)
	c.frames = max(1, int(math.Round(sec*exportFPS)))
	return
}

const steadySound = "[0:a:0]aresample=48000:async=1:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo"

type loudness struct {
	I      string `json:"input_i"`
	TP     string `json:"input_tp"`
	LRA    string `json:"input_lra"`
	Thresh string `json:"input_thresh"`
	Offset string `json:"target_offset"`
}

// filter is loudnorm's second pass, or nothing for a clip that is almost silent.
func (m loudness) filter() string {
	for _, s := range []string{m.I, m.TP, m.LRA, m.Thresh, m.Offset} {
		if v, err := strconv.ParseFloat(s, 64); err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
			return ""
		}
	}
	if i, _ := strconv.ParseFloat(m.I, 64); i < quietLUFS {
		return ""
	}
	return fmt.Sprintf(",loudnorm=%s:measured_I=%s:measured_TP=%s:measured_LRA=%s:measured_thresh=%s:offset=%s:linear=true,aresample=%d,aformat=sample_fmts=fltp:channel_layouts=stereo", loudTarget, m.I, m.TP, m.LRA, m.Thresh, m.Offset, exportRate)
}

// background is the gain of a shot in which nobody speaks. As loud as the speech, a quiet room would roar.
func (m loudness) background() string {
	i, err := strconv.ParseFloat(m.I, 64)
	if err != nil || math.IsInf(i, 0) || math.IsNaN(i) || i < quietLUFS {
		return ""
	}
	return fmt.Sprintf(",volume=%.2fdB", min(roomShotLUFS-i, roomRaise))
}

// lines is the gain of a shot by its lines alone. Measured with everything in it, a short line in a long shot
// counted for little, and the wind came up with it until it was nearly as loud as the voice.
func (m loudness) lines() string {
	i, err := strconv.ParseFloat(m.I, 64)
	if err != nil || math.IsInf(i, 0) || math.IsNaN(i) || i < quietLUFS {
		return ""
	}
	return fmt.Sprintf(",volume=%.2fdB,alimiter=limit=0.8:level=0", min(lineLUFS-i, roomRaise))
}

func (c clip) measure(ctx context.Context, progress func(float64)) (m loudness, err error) {
	out, err := ffmpeg(ctx, progress, "-v", "info", "-protocol_whitelist", "file", "-i", "file:"+c.path,
		"-filter_complex", steadySound+",loudnorm="+loudTarget+":print_format=json[a]", "-map", "[a]", "-f", "null", "-")
	if err != nil {
		return
	}
	a, b := strings.LastIndex(out, "{"), strings.LastIndex(out, "}")
	if a < 0 || b < a {
		return m, nil // no sound came through
	}
	err = json.Unmarshal([]byte(out[a:b+1]), &m)
	return
}

// Perfectly clean pictures look made. The grain is the last step of the picture, under the captions. Without the cap
// on the bit rate it made one minute 400 MB, which phones and TikTok refuse.
const filmGrain = "noise=c0s=5:c0f=t"

// segment writes the clip with exactly the same format and an exact number of frames and samples,
// so picture and sound can't drift apart however many segments follow each other.
func (c clip) segment(ctx context.Context, gain, out string, progress func(float64)) error {
	in := []string{"-v", "error"}
	if c.picture {
		in = append(in, "-f", "image2", "-pattern_type", "none") // a % in the path is not a pattern
	}
	in = append(in, "-protocol_whitelist", "file", "-i", "file:"+c.path)
	video := fmt.Sprintf("[0:v:0]fps=%d:start_time=0,scale=w=iw*sar:h=ih,setsar=1,scale=%d:%d:force_original_aspect_ratio=%s:flags=lanczos:in_color_matrix=%s:out_color_matrix=bt709:out_range=tv,"+
		"crop=min(iw\\,%d):min(ih\\,%d),pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p,setparams=range=tv:color_primaries=bt709:color_trc=bt709:colorspace=bt709,tpad=stop=-1:stop_mode=clone,trim=end_frame=%d,"+filmGrain+"%s[v]",
		exportFPS, c.w, c.h, c.fit(), c.matrix, c.w, c.h, c.w, c.h, c.frames, c.captions)
	sound := fmt.Sprintf("anullsrc=r=%d:cl=stereo", exportRate)
	if c.sound {
		sound = steadySound + gain + ",apad"
	}
	sound += fmt.Sprintf(",atrim=end_sample=%d", c.frames*exportRate/exportFPS)
	if c.sound {
		sound += fmt.Sprintf(",afade=t=in:d=%g,afade=t=out:st=%.6f:d=%g", joinFadeS, c.seconds()-joinFadeS, joinFadeS)
	}
	_, err := ffmpeg(ctx, progress, append(in, "-filter_complex", video+";"+sound+"[a]", "-map", "[v]", "-map", "[a]", "-map_metadata", "-1",
		"-c:v", "libx264", "-preset", "medium", "-crf", "16", "-maxrate", "16M", "-bufsize", "32M", "-profile:v", "high", "-r", strconv.Itoa(exportFPS), "-c:a", "pcm_s16le", "file:"+out)...)
	return err
}

// ffmpeg runs one command, reports the position in seconds, and returns its log. Ending ctx kills it.
func ffmpeg(ctx context.Context, progress func(sec float64), args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-hide_banner", "-nostdin", "-nostats", "-y", "-progress", "pipe:1"}, args...)...)
	cmd.WaitDelay = 5 * time.Second
	var log bytes.Buffer
	cmd.Stderr = &log
	cmd.Stdout = &progressLines{f: progress}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("ffmpeg: %w: %s", err, tail(log.String()))
	}
	return log.String(), nil
}

// progressLines reads the key=value lines of ffmpeg's -progress option.
type progressLines struct {
	f    func(float64)
	rest []byte
}

var _ io.Writer = (*progressLines)(nil)

func (p *progressLines) Write(b []byte) (int, error) {
	p.rest = append(p.rest, b...)
	for {
		line, rest, ok := bytes.Cut(p.rest, []byte("\n"))
		if !ok {
			return len(b), nil
		}
		p.rest = rest
		if v, ok := bytes.CutPrefix(line, []byte("out_time_us=")); ok {
			if us, err := strconv.ParseFloat(strings.TrimSpace(string(v)), 64); err == nil && us > 0 {
				p.f(us / 1e6)
			}
		}
	}
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	return s[max(0, len(s)-400):]
}
