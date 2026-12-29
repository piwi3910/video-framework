package api

import (
	"bytes"
	"encoding/json"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestLinesAreSpokenBeforeTheRender(t *testing.T) {
	e := start(t, t.TempDir())
	p := do[domain.Project](e, "POST", "/projects", M{"name": "Voices"}, 201)
	who := do[domain.LibraryItem](e, "POST", "/projects/"+p.ID+"/items", M{"kind": "character", "name": "Vanessa", "description": "a woman"}, 201)
	voice := do[domain.LibraryItem](e, "POST", "/projects/"+p.ID+"/items", M{"kind": "voice", "name": "Her voice", "parent_id": who.ID, "description": "low", "rules": []string{"The sample says: The keys are yours."}}, 201)
	wav := filepath.Join(t.TempDir(), "v.wav")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=1", wav).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	w.WriteField("role", "audio")
	f, _ := w.CreateFormFile("file", "v.wav")
	f.Write(read(t, wav))
	w.Close()
	req, _ := http.NewRequest("POST", e.url+"/api/items/"+voice.ID+"/files", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	send[any](e, req, 201)
	do[any](e, "POST", "/items/"+who.ID+"/approve", nil, 200)
	do[any](e, "POST", "/items/"+voice.ID+"/approve", nil, 200)
	ep := do[domain.Episode](e, "POST", "/projects/"+p.ID+"/episodes", M{"title": "One"}, 201)
	sc := do[domain.Scene](e, "POST", "/episodes/"+ep.ID+"/scenes", M{"title": "Kitchen"}, 201)
	long := strings.TrimSpace(strings.Repeat("word ", 20)) // 6 s in the practice voice, longer than the shot
	s := do[domain.Shot](e, "POST", "/scenes/"+sc.ID+"/shots", M{"title": "Talk", "item_ids": []string{who.ID, voice.ID},
		"spec": M{"action": "She talks.", "duration_s": 4, "dialogue": []M{{"speaker_item_id": who.ID, "line": long}, {"speaker_item_id": who.ID, "line": "Yes."}}}}, 201)

	do[any](e, "POST", "/shots/"+s.ID+"/run", M{"quality": "draft"}, 201)
	eventually(t, "the draft is there", func() bool {
		s = do[domain.Shot](e, "GET", "/shots/"+s.ID, nil, 200)
		for _, j := range do[[]domain.Job](e, "GET", "/jobs?shot_id="+s.ID, nil, 200) {
			if j.Error != "" {
				t.Fatalf("%s: %s", j.Type, j.Error)
			}
		}
		return s.Status == domain.ShotNeedsYou
	})
	k := s.LatestTake
	if k.Voice == nil || k.Media == nil {
		t.Fatalf("take: %+v", k)
	}
	var said struct {
		Lines []struct {
			Start float64 `json:"start_s"`
			End   float64 `json:"end_s"`
		} `json:"lines"`
		Seconds float64 `json:"seconds"`
	}
	for _, j := range do[[]domain.Job](e, "GET", "/jobs?shot_id="+s.ID, nil, 200) {
		if j.Type == "voice" {
			json.Unmarshal(j.Output, &said)
		}
	}
	if len(said.Lines) != 2 || said.Lines[0].Start != 0.8 || math.Abs(said.Lines[0].End-6.8) > 0.1 || math.Abs(said.Lines[1].Start-said.Lines[0].End-0.4) > 0.01 {
		t.Errorf("lines: %+v", said.Lines)
	}
	out, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", e.path(k.Voice)).Output()
	sec, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if n := sec * 24; math.Abs(n-math.Round(n)) > 0.001 || int(math.Round(n)-5)%17 != 0 || sec < said.Lines[1].End+1 {
		t.Errorf("the track is %g s, which is no valid clip length", sec)
	}

	// The recording goes away with the take.
	at := e.path(k.Voice)
	do[any](e, "DELETE", "/takes/"+k.ID, nil, 204)
	eventually(t, "the recording is in the trash", func() bool { return e.trashed(at) })
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAFinishedTakeGetsANewSound(t *testing.T) {
	e := start(t, t.TempDir())
	s := e.story()
	quiet := e.newShot(s.scene.ID, "Quiet")
	k := e.take(quiet.ID, colour(t, "red", "320x576", 24, 2, 0.5))
	at, frames := e.path(k.Media), pixel(t, e.path(k.Media), 1)
	do[domain.Job](e, "POST", "/takes/"+k.ID+"/sound", nil, 201)
	eventually(t, "the take has its sound", func() bool { k = e.takes(quiet.ID)[0]; return k.Sound != nil })
	if e.path(k.Media) == at || k.Status != domain.TakePassed || e.shot(quiet.ID).Status != domain.ShotNeedsYou {
		t.Errorf("take: %+v", k)
	}
	eventually(t, "the video without it is in the trash", func() bool { return e.trashed(at) })
	if got := pixel(t, e.path(k.Media), 1); got != frames {
		t.Errorf("the picture changed: %v, was %v", got, frames)
	}
	out, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type,duration", "-of", "csv=p=0", e.path(k.Media)).Output()
	if !strings.Contains(string(out), "video,2.0") || !strings.Contains(string(out), "audio,2.0") {
		t.Errorf("streams: %s", out)
	}
	// Lines without a recording come from the renderer, and a new sound would lose them.
	do[any](e, "POST", "/takes/"+e.take(s.shot.ID, colour(t, "red", "320x576", 24, 1, 0.5)).ID+"/sound", nil, 409)
}
