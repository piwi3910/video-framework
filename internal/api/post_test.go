package api

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

// step stores the output of a finished job of a take. A voice job also needs its recording.
func (e *env) step(k domain.Take, typ string, output any) {
	e.t.Helper()
	if err := e.s.Do(e.t.Context(), func(t *store.T) error {
		p, err := t.ShotProject(k.ShotID)
		if err != nil {
			return err
		}
		j, err := t.Enqueue(store.NewJob{ProjectID: p.ID, ShotID: k.ShotID, TakeID: k.ID, Type: typ, Title: typ, Input: M{}})
		if err != nil {
			return err
		}
		if typ == "voice" {
			k.Voice = k.Media
			if err := t.SaveTake(k); err != nil {
				return err
			}
		}
		return t.Succeed(j.ID, output)
	}); err != nil {
		e.t.Fatal(err)
	}
}

// ink counts the white pixels in a part of a frame, as x, y, width and height.
func ink(t *testing.T, file string, sec float64, crop string) int {
	t.Helper()
	b, err := exec.Command("ffmpeg", "-v", "error", "-ss", fmt.Sprint(sec), "-i", file, "-frames:v", "1", "-vf", "crop="+crop, "-f", "rawvideo", "-pix_fmt", "gray", "-").Output()
	if err != nil || len(b) == 0 {
		t.Fatalf("frame at %g: %v", sec, err)
	}
	n := 0
	for _, x := range b {
		if x > 200 {
			n++
		}
	}
	return n
}

// loudness returns the integrated loudness and the true peak of a part of a file, after a filter.
func loudness(t *testing.T, file, filter string) (lufs, peak float64) {
	t.Helper()
	b, _ := exec.Command("ffmpeg", "-hide_banner", "-nostats", "-i", file, "-af", filter+"ebur128=peak=true", "-vn", "-f", "null", "-").CombinedOutput()
	s := string(b[max(0, strings.LastIndex(string(b), "Summary:")):])
	num := func(re string) float64 {
		m := regexp.MustCompile(re).FindStringSubmatch(s)
		if m == nil {
			t.Fatalf("no loudness: %s", b)
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		return v
	}
	return num(`I:\s+(\S+) LUFS`), num(`Peak:\s+(\S+) dBFS`)
}

// levelLow is the level of the music alone.
func levelLow(t *testing.T, file string, from, to float64) float64 {
	low := clip(t, "low.wav", "-i", file, "-af", "lowpass=400:p=2,lowpass=400:p=2")
	return level(t, low, from, to)
}

func talking(who, line string) M {
	return M{"action": "x", "duration_s": 4, "dialogue": []M{{"speaker_item_id": who, "line": line}}}
}

func TestCaptionsAreBurnedInAndSaved(t *testing.T) {
	blue := colour(t, "navy", "320x576", 24, 4, 0.5)
	e := start(t, filepath.Join(t.TempDir(), `odd [dir], it's: 50%;`)) // the path goes into a filter
	s := e.story()
	p, ep := s.project.ID, s.scene.EpisodeID
	do[any](e, "PATCH", "/projects/"+p, M{"aspect": "9:16"}, 200)
	add := func(title, line string) domain.Take {
		sh := do[domain.Shot](e, "POST", "/scenes/"+s.scene.ID+"/shots", M{"title": title, "item_ids": []string{s.character.ID}, "spec": talking(s.character.ID, line)}, 201)
		k := e.take(sh.ID, blue)
		e.approve(k.ID)
		return e.takes(sh.ID)[0]
	}
	do[any](e, "DELETE", "/shots/"+s.shot.ID, nil, 204)
	e.step(add("Recorded", "I told you {\\an8} I would\ncome back."), "voice", M{"lines": []M{{"line": "I told you {\\an8} I would\ncome back.", "start_s": 1, "end_s": 3}}})
	e.step(add("Heard", "You never asked."), "check", M{"measured": M{"words": []M{{"word": "You", "start": 0.5, "end": 0.8}, {"word": "never", "start": 0.8, "end": 1.2}, {"word": "asked", "start": 1.2, "end": 1.7}}}, "findings": []any{}})
	add("Unknown", "Who knows when.")

	x := do[domain.Export](e, "POST", "/episodes/"+ep+"/exports", M{}, 201)
	if !x.Captions || x.MusicID != "" {
		t.Fatalf("queued: %+v", x)
	}
	x = e.finished(ep)
	if x.Subtitles == nil || fmt.Sprint(x.Uncaptioned) != "[Unknown]" {
		t.Fatalf("export: %+v", x)
	}
	if j := do[domain.Job](e, "GET", "/jobs/"+x.JobID, nil, 200); !strings.Contains(string(j.Output), "nothing says when the lines are spoken") {
		t.Errorf("output: %s", j.Output)
	}
	file, sub := e.path(x.Media), e.path(x.Subtitles)
	if strings.TrimSuffix(file, ".mp4") != strings.TrimSuffix(sub, ".srt") {
		t.Errorf("files: %s %s", file, sub)
	}
	text := string(read(t, sub))
	if !strings.HasPrefix(text, "1\n00:00:01,000 --> ") || !strings.Contains(text, "\n00:00:04,500 --> 00:00:06,200\nYou never asked.\n") || !strings.Contains(strings.Join(strings.Fields(text), " "), `{\an8}`) || strings.Contains(text, "Who knows") {
		t.Errorf("subtitles: %s", text)
	}
	const box, above, below = "900:220:90:1180", "1080:1180:0:0", "1080:500:0:1420"
	for _, c := range []struct {
		at   float64
		want bool
	}{{0.5, false}, {1.1, true}, {2.9, true}, {3.4, true}, {3.7, false}, {5, true}, {6.4, false}, {9.5, false}} {
		if n := ink(t, file, c.at, box); (n > 500) != c.want {
			t.Errorf("at %g s there are %d white pixels where captions go", c.at, n)
		}
		if a, b := ink(t, file, c.at, above), ink(t, file, c.at, below); a+b > 0 {
			t.Errorf("at %g s there are captions outside their place", c.at)
		}
	}

	do[any](e, "POST", "/episodes/"+ep+"/exports", M{"captions": false}, 201)
	x = e.finished(ep)
	if x.Captions || x.Subtitles != nil || len(x.Uncaptioned) != 0 || ink(t, e.path(x.Media), 2, box) > 0 {
		t.Errorf("captions were switched off: %+v", x)
	}
	do[any](e, "DELETE", "/episodes/"+ep, nil, 204)
	eventually(t, "the subtitles are gone too", func() bool { _, err := os.Stat(sub); return os.IsNotExist(err) })
}

func (e *env) music(ep string) []domain.Music {
	return do[[]domain.Music](e, "GET", "/episodes/"+ep+"/music", nil, 200)
}

func TestMusicForAnEpisode(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	ep := s.scene.EpisodeID
	empty := do[domain.Episode](e, "POST", "/projects/"+s.project.ID+"/episodes", M{"title": "Empty"}, 201)
	do[any](e, "GET", "/episodes/nope/music", nil, 404)
	do[any](e, "POST", "/episodes/"+empty.ID+"/music", M{}, 409)
	do[any](e, "POST", "/episodes/"+ep+"/music", M{"seconds": 5}, 400)
	do[any](e, "POST", "/episodes/"+ep+"/exports", M{"include_unapproved": true, "music": true}, 409)

	m := do[domain.Music](e, "POST", "/episodes/"+ep+"/music", M{"brief": "Only a cello"}, 201)
	if m.Number != 1 || m.Status != domain.MusicWorking || m.Chosen || m.Seconds != 10 {
		t.Fatalf("queued: %+v", m)
	}
	eventually(t, "the track is done", func() bool { m = e.music(ep)[0]; return m.Status == domain.MusicDone })
	if !m.Chosen || m.Media == nil || m.Media.Mime != "audio/wav" || m.Seconds != 10 || !strings.Contains(m.Caption, "no vocals") || !strings.Contains(m.Caption, "72 BPM") {
		t.Fatalf("track: %+v", m)
	}
	second := do[domain.Music](e, "POST", "/episodes/"+ep+"/music", M{"seconds": 12}, 201)
	eventually(t, "the second track is done", func() bool { second = e.music(ep)[0]; return second.Status == domain.MusicDone })
	if second.Number != 2 || second.Chosen || second.Seconds != 12 {
		t.Fatalf("track: %+v", second)
	}
	do[domain.Music](e, "POST", "/music/"+second.ID+"/choose", M{}, 200)
	if l := e.music(ep); !l[0].Chosen || l[1].Chosen {
		t.Errorf("chosen: %+v", l)
	}

	// An export follows the choice.
	e.approve(e.take(s.shot.ID, colour(t, "red", "320x192", 24, 2, 0.5)).ID)
	x := do[domain.Export](e, "POST", "/episodes/"+ep+"/exports", M{}, 201)
	if x.MusicID != second.ID {
		t.Fatalf("export: %+v", x)
	}
	if x = e.finished(ep); x.Outdated {
		t.Error("a new export is outdated")
	}
	do[domain.Music](e, "POST", "/music/"+m.ID+"/choose", M{}, 200)
	if !e.exports(ep)[0].Outdated {
		t.Error("the export doesn't say that the music changed")
	}
	at := e.path(m.Media)
	do[any](e, "DELETE", "/music/"+m.ID, nil, 204)
	eventually(t, "the track is in the trash", func() bool { return e.trashed(at) })
	left := 0
	for _, j := range do[[]domain.Job](e, "GET", "/jobs", nil, 200) {
		if j.Type == "score" || j.Type == "music" {
			left++
		}
	}
	if left != 2 { // of the second track
		t.Errorf("%d music jobs are left", left)
	}

	// A failed plan stops the track and says why, and a retry finishes it.
	do[any](e, "POST", "/queue/pause", nil, 200)
	m = do[domain.Music](e, "POST", "/episodes/"+ep+"/music", M{}, 201)
	do[any](e, "DELETE", "/music/"+m.ID, nil, 409)
	plan := do[domain.Job](e, "GET", "/jobs/"+m.JobID, nil, 200).DependsOn[0]
	do[any](e, "POST", "/jobs/"+plan+"/cancel", nil, 200)
	if m = e.music(ep)[0]; m.Status != domain.MusicError || m.Error != "Cancelled by you." {
		t.Errorf("track: %+v", m)
	}
	do[any](e, "POST", "/jobs/"+plan+"/retry", nil, 200)
	do[any](e, "POST", "/queue/resume", nil, 200)
	eventually(t, "the track is done after a retry", func() bool { return e.music(ep)[0].Status == domain.MusicDone })
	at = e.path(e.music(ep)[0].Media)
	do[any](e, "DELETE", "/episodes/"+ep, nil, 204)
	eventually(t, "the music is in the trash", func() bool { return e.trashed(at) })
}

func TestMusicStaysUnderTheVoice(t *testing.T) {
	// The voice is bursts of noise above 1 kHz and the music a chord below 400 Hz, so filters can tell them apart.
	const talk = "anoisesrc=c=pink:r=48000:a=0.6:d=10,highpass=1000:p=2,highpass=1000:p=2,tremolo=f=4:d=0.6,volume='if(between(t,3,7),1,0)':eval=frame"
	storm := clip(t, "s.mp4", "-f", "lavfi", "-i", "color=gray:s=320x576:r=24:d=4", "-f", "lavfi", "-i", "anoisesrc=c=pink:r=48000:a=0.6:d=4,highpass=1000:p=2,highpass=1000:p=2", "-pix_fmt", "yuv420p")
	video := clip(t, "v.mp4", "-f", "lavfi", "-i", "color=gray:s=320x576:r=24:d=10", "-f", "lavfi", "-i", talk, "-pix_fmt", "yuv420p")
	for _, c := range []struct {
		name string
		secs float64
	}{{"long", 14}, {"short", 5}} {
		t.Run(c.name, func(t *testing.T) {
			song := clip(t, "m.mp3", "-f", "lavfi", "-i", fmt.Sprintf("sine=f=220:r=48000:d=%g,volume=2[a];sine=f=277:r=48000:d=%g,volume=2[b];[a][b]amix", c.secs, c.secs))
			e := start(t, t.TempDir())
			e.practice(M{})
			s := e.story()
			ep := s.scene.EpisodeID
			do[any](e, "POST", "/episodes/"+ep+"/music", M{}, 201)
			eventually(t, "the track is done", func() bool { return e.music(ep)[0].Status == domain.MusicDone })
			if err := os.WriteFile(e.path(e.music(ep)[0].Media), read(t, song), 0o644); err != nil {
				t.Fatal(err)
			}
			e.approve(e.take(s.shot.ID, video).ID)
			e.approve(e.take(e.newShot(s.scene.ID, "Storm").ID, storm).ID)
			do[any](e, "POST", "/episodes/"+ep+"/exports", M{}, 201)
			x := e.finished(ep)
			file := e.path(x.Media)
			lufs, peak := loudness(t, file, "")
			if lufs < -19 || lufs > -15 || peak > -1.5 {
				t.Errorf("the episode has %g LUFS with a peak of %g dB", lufs, peak)
			}
			const low = ",lowpass=400:p=2,lowpass=400:p=2,"
			free, _ := loudness(t, file, "atrim=0.7:2.7"+low)
			under, _ := loudness(t, file, "atrim=4:6.8"+low)
			back, _ := loudness(t, file, "atrim=8.2:9.8"+low)
			wind, _ := loudness(t, file, "atrim=10.5:12.3"+low)
			t.Logf("programme %g LUFS, peak %g dB, music %g, under the voice %g, afterwards %g, in a shot without lines %g", lufs, peak, free, under, back, wind)
			if math.Abs(free+30) > 2 || free-under < 6 || free-under > 11 {
				t.Errorf("music: %g LUFS alone and %g under the voice", free, under)
			}
			if math.Abs(wind-free) > 2.5 {
				t.Errorf("music: %g LUFS alone and %g in a shot without lines", free, wind)
			}
			if l := level(t, file, 0, 0.05); l > level(t, file, 1, 2)-10 {
				t.Errorf("no fade in: %g", l)
			}
			if l := levelLow(t, file, 13.9, 14); l > levelLow(t, file, 1, 2)-15 {
				t.Errorf("no fade out: %g", l)
			}
			var out struct{ Music map[string]any }
			json.Unmarshal(do[domain.Job](e, "GET", "/jobs/"+x.JobID, nil, 200).Output, &out)
			if out.Music["track"] == nil {
				t.Errorf("output: %+v", out)
			}
			if d := x.DurationS; d != 14 {
				t.Errorf("the episode lasts %g s", d)
			}
		})
	}
}
