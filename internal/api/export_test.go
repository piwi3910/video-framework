package api

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

// clip makes a small test file. args are ffmpeg's inputs and options.
func clip(t *testing.T, name string, args ...string) string {
	t.Helper()
	for _, x := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip(x + " is not installed")
		}
	}
	p := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("ffmpeg", append(append([]string{"-v", "error", "-y"}, args...), p)...).CombinedOutput(); err != nil {
		t.Fatalf("make %s: %v: %s", name, err, out)
	}
	return p
}

func colour(t *testing.T, c, size string, fps int, sec, volume float64) string {
	args := []string{"-f", "lavfi", "-i", fmt.Sprintf("color=%s:s=%s:r=%d:d=%g", c, size, fps, sec)}
	if volume > 0 {
		args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("sine=f=440:r=32000:d=%g,volume=%g", sec, volume))
	}
	return clip(t, "c.mp4", append(args, "-pix_fmt", "yuv420p")...)
}

func (e *env) newShot(scene, title string) domain.Shot {
	return do[domain.Shot](e, "POST", "/scenes/"+scene+"/shots", M{"title": title, "spec": M{"action": "x", "duration_s": 4}}, 201)
}

// take gives a shot a finished take without running the agents.
func (e *env) take(shot, file string) (k domain.Take) {
	e.t.Helper()
	f, err := os.Open(file)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	if err := e.s.Do(e.t.Context(), func(t *store.T) (err error) {
		s, err := t.Shot(shot)
		if err != nil {
			return err
		}
		p, err := t.ShotProject(shot)
		if err != nil {
			return err
		}
		if k, err = t.CreateTake(domain.Take{ShotID: shot, Round: 1, Spec: s.Spec}); err != nil {
			return err
		}
		m, err := e.s.WriteFile(p, "takes/"+shot, fmt.Sprintf("take-%d", k.Number), f)
		if err != nil {
			return err
		}
		if err := t.InsertFile(p.ID, m); err != nil {
			return err
		}
		k.Media, k.Status = &m, domain.TakePassed
		if err := t.SaveTake(k); err != nil {
			return err
		}
		return t.SetShotStatus(shot, domain.ShotNeedsYou, s.ApprovedTakeID)
	}); err != nil {
		e.t.Fatal(err)
	}
	return
}

func (e *env) approve(take string) { do[domain.Shot](e, "POST", "/takes/"+take+"/approve", nil, 200) }
func (e *env) exports(ep string) []domain.Export {
	return do[[]domain.Export](e, "GET", "/episodes/"+ep+"/exports", nil, 200)
}
func (e *env) finished(ep string) (x domain.Export) {
	e.t.Helper()
	eventually(e.t, "the export ends", func() bool { x = e.exports(ep)[0]; return x.Status != domain.ExportWorking })
	if x.Status != domain.ExportDone {
		e.t.Fatalf("export: %+v", x)
	}
	return
}

func (e *env) path(f *domain.AssetFile) string {
	var p string
	e.s.Do(e.t.Context(), func(t *store.T) error { x, err := t.File(f.ID); p = e.s.Abs(x); return err })
	return p
}

func pixel(t *testing.T, file string, sec float64) [3]int {
	b, err := exec.Command("ffmpeg", "-v", "error", "-ss", fmt.Sprint(sec), "-i", file, "-frames:v", "1", "-vf", "crop=2:2,scale=1:1", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil || len(b) != 3 {
		t.Fatalf("frame at %g: %v %d", sec, err, len(b))
	}
	return [3]int{int(b[0]), int(b[1]), int(b[2])}
}

// level returns the mean volume in dB of a part of the file.
func level(t *testing.T, file string, from, to float64) float64 {
	b, _ := exec.Command("ffmpeg", "-hide_banner", "-i", file, "-af", fmt.Sprintf("atrim=%g:%g,volumedetect", from, to), "-vn", "-f", "null", "-").CombinedOutput()
	m := regexp.MustCompile(`mean_volume: (\S+) dB`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("no level: %s", b)
	}
	v, _ := strconv.ParseFloat(string(m[1]), 64)
	return v
}

func TestExportJoinsShotsInOrder(t *testing.T) {
	// Different sizes, rates and sound, made in another order than they play.
	red, green, blue := colour(t, "red", "320x192", 24, 2, 0.5), colour(t, "green", "300x300", 30, 1.5, 0), colour(t, "blue", "320x192", 24, 1, 0.25)
	still := clip(t, "s.png", "-f", "lavfi", "-i", "color=yellow:s=336x192", "-frames:v", "1")
	hiss := clip(t, "h.mp4", "-f", "lavfi", "-i", "color=white:s=320x192:r=24:d=1", "-f", "lavfi", "-i", "anoisesrc=a=0.0005:d=1", "-pix_fmt", "yuv420p")
	e := start(t, t.TempDir())
	s := e.story()
	ep := s.scene.EpisodeID
	second := do[domain.Scene](e, "POST", "/episodes/"+ep+"/scenes", M{"title": "Later"}, 201)
	do[any](e, "GET", "/episodes/nope/exports", nil, 404)
	do[any](e, "POST", "/episodes/nope/exports", M{}, 404)
	if x := e.exports(ep); len(x) != 0 {
		t.Fatalf("exports: %+v", x)
	}
	c, d := e.newShot(second.ID, "Third"), e.newShot(second.ID, "Fourth")
	b, h := e.newShot(s.scene.ID, "Second"), e.newShot(second.ID, "Hiss")
	left := e.newShot(second.ID, "No video")
	e.approve(e.take(d.ID, still).ID)
	e.approve(e.take(c.ID, blue).ID)
	e.approve(e.take(s.shot.ID, red).ID)
	e.approve(e.take(h.ID, hiss).ID)
	e.take(b.ID, blue) // the newest one counts
	e.take(b.ID, green)

	msg := do[map[string]map[string]string](e, "POST", "/episodes/"+ep+"/exports", M{}, 409)["error"]["message"]
	if !strings.Contains(msg, `"Second" (scene 1, shot 2)`) || !strings.Contains(msg, "No video") || strings.Contains(msg, "Third") {
		t.Fatalf("message: %s", msg)
	}
	x := do[domain.Export](e, "POST", "/episodes/"+ep+"/exports", M{"include_unapproved": true}, 201)
	if x.Number != 1 || x.Status != domain.ExportWorking || x.Media != nil || x.JobID == "" || !slices.Equal(x.Missing, []string{"No video"}) {
		t.Fatalf("queued: %+v", x)
	}
	x = e.finished(ep)
	want := []struct {
		title       string
		start, secs float64
	}{{"The line", 0, 2}, {"Second", 2, 1.5}, {"Third", 3.5, 1}, {"Fourth", 4.5, 4}, {"Hiss", 8.5, 1}}
	if len(x.Shots) != len(want) || x.DurationS != 9.5 || x.Outdated {
		t.Fatalf("export: %+v", x)
	}
	for i, w := range want {
		if g := x.Shots[i]; g.Title != w.title || g.StartS != w.start || g.DurationS != w.secs {
			t.Errorf("shot %d: %+v, want %+v", i, g, w)
		}
	}
	file := e.path(x.Media)
	if !regexp.MustCompile(`/projects/the-watch-shop/episodes/1-pilot-v1-\w+\.mp4$`).MatchString(file) || x.Media.Mime != "video/mp4" {
		t.Fatalf("file: %s %+v", file, x.Media)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-count_packets", "-show_entries", "stream=codec_name,width,height,pix_fmt,r_frame_rate,avg_frame_rate,nb_read_packets,sample_rate,channels,duration", "-of", "json", file).Output()
	if err != nil {
		t.Fatal(err)
	}
	var p struct{ Streams []map[string]any }
	json.Unmarshal(out, &p)
	v, a := p.Streams[0], p.Streams[1]
	if v["codec_name"] != "h264" || v["width"] != 1080.0 || v["height"] != 1920.0 || v["pix_fmt"] != "yuv420p" || v["r_frame_rate"] != "24/1" || v["avg_frame_rate"] != "24/1" || v["nb_read_packets"] != "228" {
		t.Errorf("video: %v", v)
	}
	if a["codec_name"] != "aac" || a["sample_rate"] != "48000" || a["channels"] != 2.0 || !strings.HasPrefix(a["duration"].(string), "9.5") {
		t.Errorf("audio: %v", a)
	}
	// The picture changes on the exact frame.
	const f = 1.0 / 24
	for _, w := range []struct {
		at  float64
		rgb [3]int
	}{{0, [3]int{255, 0, 0}}, {2 - f, [3]int{255, 0, 0}}, {2, [3]int{0, 128, 0}}, {3.5 - f, [3]int{0, 128, 0}}, {3.5, [3]int{0, 0, 255}}, {4.5 - f, [3]int{0, 0, 255}}, {4.5, [3]int{255, 255, 0}}, {8.5 - f, [3]int{255, 255, 0}}, {8.5, [3]int{255, 255, 255}}} {
		got := pixel(t, file, w.at)
		for i := range got {
			if math.Abs(float64(got[i]-w.rgb[i])) > 40 {
				t.Errorf("at %.3f s: %v, want %v", w.at, got, w.rgb)
				break
			}
		}
	}
	// The clip without lines ends up 10 dB under the one with lines, silence stays silent and noise isn't raised.
	loud, quiet := level(t, file, 0.3, 1.7), level(t, file, 3.7, 4.3)
	if math.Abs(loud-quiet-10) > 1.5 || loud < -22 {
		t.Errorf("levels: %g and %g dB", loud, quiet)
	}
	if l := level(t, file, 2.2, 3.3); l > -80 {
		t.Errorf("a clip without sound has %g dB", l)
	}
	if l := level(t, file, 8.6, 9.4); l > -60 {
		t.Errorf("a near-silent clip was raised to %g dB", l)
	}
	if left, _ := os.ReadDir(filepath.Join(e.root, "tmp")); len(left) > 0 {
		t.Errorf("temporary files stay behind: %v", left)
	}

	// A newer take makes the newest export outdated; the next one replaces it as the newest.
	do[any](e, "DELETE", "/shots/"+left.ID, nil, 204)
	e.approve(e.take(b.ID, blue).ID)
	if x := e.exports(ep)[0]; !x.Outdated {
		t.Error("the export doesn't say that a take changed")
	}
	do[domain.Export](e, "POST", "/episodes/"+ep+"/exports", M{}, 201)
	x = e.finished(ep)
	if xs := e.exports(ep); len(xs) != 2 || x.Number != 2 || x.Outdated || xs[1].Outdated || len(x.Missing) != 0 || x.DurationS != 9 {
		t.Errorf("exports: %+v", xs)
	}
	// New drafts don't count until a take of theirs is approved.
	n := e.newShot(second.ID, "Extra")
	if e.exports(ep)[0].Outdated {
		t.Error("a draft made the export outdated")
	}
	e.approve(e.take(n.ID, blue).ID)
	if !e.exports(ep)[0].Outdated {
		t.Error("a new approved shot isn't noticed")
	}
}

func TestExportNeedsSomethingToShow(t *testing.T) {
	e := start(t, t.TempDir())
	s := e.story()
	empty := do[domain.Episode](e, "POST", "/projects/"+s.project.ID+"/episodes", M{"title": "Empty"}, 201)
	for _, ep := range []string{empty.ID, s.scene.EpisodeID} {
		do[any](e, "POST", "/episodes/"+ep+"/exports", M{}, 409)
		do[any](e, "POST", "/episodes/"+ep+"/exports", M{"include_unapproved": true}, 409)
	}
	if js := do[[]domain.Job](e, "GET", "/jobs", nil, 200); len(js) != 0 {
		t.Fatalf("a refused export left jobs: %+v", js)
	}
}

func TestCancelAndRestartAnExport(t *testing.T) {
	// Noise at a high rate keeps ffmpeg busy for a while.
	long := clip(t, "n.mp4", "-f", "lavfi", "-i", "testsrc2=s=640x384:r=24:d=60,noise=alls=60:allf=t", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	short := colour(t, "red", "320x192", 24, 1, 0.5)
	root := t.TempDir()
	e := start(t, root)
	do[any](e, "PATCH", "/agents/upscaler", M{"model_id": nil}, 200) // the export would wait for it
	s := e.story()
	ep := s.scene.EpisodeID
	e.approve(e.take(s.shot.ID, long).ID)
	running := func() bool {
		j := do[domain.Job](e, "GET", "/jobs/"+e.exports(ep)[0].JobID, nil, 200)
		return j.Status == domain.JobRunning && j.Progress > 0 && j.Progress < 1
	}
	ours := func() int { // ffmpeg processes that work in this data folder
		n := 0
		dirs, _ := filepath.Glob("/proc/[0-9]*/cmdline")
		for _, d := range dirs {
			if b, _ := os.ReadFile(d); strings.HasPrefix(string(b), "ffmpeg") && strings.Contains(string(b), root) {
				n++
			}
		}
		return n
	}
	x := do[domain.Export](e, "POST", "/episodes/"+ep+"/exports", M{}, 201)
	eventually(t, "the export reports progress", running)
	for _, p := range []string{"/takes/" + x.Shots[0].TakeID, "/shots/" + s.shot.ID, "/scenes/" + s.scene.ID, "/episodes/" + ep, "/projects/" + s.project.ID + "?confirm=the-watch-shop"} {
		do[any](e, "DELETE", p, nil, 409)
	}
	do[domain.Job](e, "POST", "/jobs/"+x.JobID+"/cancel", nil, 200)
	if x = e.exports(ep)[0]; x.Status != domain.ExportError || x.Error == "" {
		t.Fatalf("export: %+v", x)
	}
	eventually(t, "ffmpeg is gone and its files too", func() bool {
		left, _ := os.ReadDir(filepath.Join(root, "tmp"))
		return ours() == 0 && len(left) == 0
	})
	if _, err := os.Stat(filepath.Join(root, "projects", "the-watch-shop", "episodes")); err == nil {
		t.Fatal("a cancelled export left a file")
	}

	do[domain.Job](e, "POST", "/jobs/"+x.JobID+"/retry", nil, 200)
	eventually(t, "the export runs again", running)
	e.stop()
	if n := ours(); n != 0 {
		t.Fatalf("%d ffmpeg processes outlive the server", n)
	}
	e = start(t, root)
	eventually(t, "the export starts again after a restart", running)
	if x = e.exports(ep)[0]; x.Status != domain.ExportWorking || x.Number != 1 {
		t.Fatalf("export: %+v", x)
	}
	do[domain.Job](e, "POST", "/jobs/"+x.JobID+"/cancel", nil, 200)

	// A retry can't bring back a take that was deleted since.
	old := x.Shots[0].TakeID
	e.approve(e.take(s.shot.ID, short).ID)
	do[any](e, "DELETE", "/takes/"+old, nil, 204)
	do[domain.Job](e, "POST", "/jobs/"+x.JobID+"/retry", nil, 200)
	eventually(t, "the retry fails", func() bool { x = e.exports(ep)[0]; return x.Status == domain.ExportError })
	if !strings.Contains(x.Error, "was deleted") {
		t.Fatalf("error: %s", x.Error)
	}
}
