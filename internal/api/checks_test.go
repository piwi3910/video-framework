package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

// film stands in for ComfyUI and returns a real short video, because the reviewer takes frames from it.
func film(t *testing.T) *httptest.Server {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	p := filepath.Join(t.TempDir(), "a.mp4")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=24", "-t", "1", "-pix_fmt", "yuv420p", p).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg can't make a test video: %s", out)
	}
	video, _ := os.ReadFile(p)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api") // ComfyUI serves both
		id := path[strings.LastIndex(path, "/")+1:]
		js := func(v any) { json.NewEncoder(w).Encode(v) }
		switch {
		case strings.HasPrefix(path, "/object_info/"):
			js(M{id: M{"input": M{"required": M{}}}})
		case path == "/upload/image":
			js(M{"name": "x.png"})
		case path == "/prompt":
			js(M{"prompt_id": "r1"})
		case strings.HasPrefix(path, "/history/"):
			js(M{id: M{"status": M{"status_str": "success"}, "outputs": M{"16": M{"images": []M{{"filename": "a.mp4", "subfolder": "", "type": "output"}}, "animated": []bool{true}}}}})
		case path == "/view":
			w.Write(video)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCheckerFindingsDecideATake(t *testing.T) {
	comfy := film(t)
	var mu sync.Mutex
	replies := []string{ // one for each take
		`{"measured":{"hard_cuts":0},"findings":[{"code":"F-WORDS","severity":"fail","detail":"Heard \"Hm\""}]}`,
		`{"measured":{"hard_cuts":1},"findings":[{"code":"F-WORDS","severity":"fail","detail":"x"},{"code":"F-CUT","severity":"fail","detail":"y"}]}`,
		`{"measured":{"hard_cuts":0},"findings":[{"code":"F-TAIL","severity":"warn","detail":"z"}]}`,
	}
	seen := []map[string]string{}
	fitted := atomic.Int32{}
	checks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/lips" { // the mouth says it half a second later
			io.Copy(io.Discard, r.Body)
			fitted.Add(1)
			io.WriteString(w, `{"phrases":[{"start":0.85,"end":1.2,"to":1.35,"open":0,"off":false}]}`)
			return
		}
		got := map[string]string{}
		mr, _ := r.MultipartReader()
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			got[p.FormName()] = string(b)
		}
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, got)
		io.WriteString(w, replies[len(seen)-1])
	}))
	defer checks.Close()

	e := start(t, t.TempDir())
	e.practice(M{})
	pool := do[[]domain.Pool](e, "GET", "/pools", nil, 200)[0]
	add := func(role, adapter, url, model, capability string) {
		m := do[domain.Model](e, "POST", "/models", M{"name": adapter, "adapter": adapter, "base_url": url, "model": model, "capabilities": []string{capability}, "pool_id": pool.ID, "enabled": true}, 201)
		do[any](e, "PATCH", "/agents/"+role, M{"model_id": m.ID}, 200)
	}
	add("renderer", "comfyui", comfy.URL, "h3-reference-video", "video")
	add("checker", "checks", checks.URL, "", "measure")
	s := e.story()

	upload := func(item, role string, data []byte) {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		w.WriteField("role", role)
		f, _ := w.CreateFormFile("file", "x")
		f.Write(data)
		w.Close()
		req, _ := http.NewRequest("POST", e.url+"/api/items/"+item+"/files", &b)
		req.Header.Set("Content-Type", w.FormDataContentType())
		send[any](e, req, 201)
	}
	png := func(x byte) []byte { return append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{x}, 600)...) }
	wav := append([]byte("RIFF\x00\x00\x00\x00WAVEfmt "), make([]byte, 600)...)
	upload(s.character.ID, "back", png(1))
	upload(s.character.ID, "side", png(2))
	upload(s.character.ID, "front", png(3))
	voice := do[domain.LibraryItem](e, "POST", "/projects/"+s.project.ID+"/items", M{"kind": "voice", "name": "Low", "description": "low", "parent_id": s.character.ID}, 201)
	upload(voice.ID, "audio", wav)
	for _, id := range []string{s.character.ID, voice.ID} {
		do[any](e, "POST", "/items/"+id+"/approve", nil, 200)
	}
	do[any](e, "PATCH", "/shots/"+s.shot.ID, M{"item_ids": []string{s.character.ID, voice.ID}}, 200)
	do[any](e, "POST", "/shots/"+s.shot.ID+"/update-refs", nil, 200)

	do[any](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	tk := e.takes(s.shot.ID)
	if len(tk) != 3 {
		t.Fatalf("takes: %+v", tk)
	}
	if n := fitted.Load(); n != 3 {
		t.Errorf("%d takes were compared with the lips", n)
	}
	var phrases bool
	for _, j := range do[[]domain.Job](e, "GET", "/jobs?shot_id="+s.shot.ID, nil, 200) {
		phrases = phrases || j.Type == "sound" && strings.Contains(string(j.Output), `"to":1.35`)
	}
	if !phrases {
		t.Error("the sound step doesn't say where the line went")
	}
	slices.Reverse(tk)
	if f := tk[0].Findings; tk[0].Status != domain.TakeRejected || len(f) != 1 || f[0].Code != "F-WORDS" || f[0].Source != "checker" {
		t.Fatalf("first take: %+v", tk[0])
	}
	// Words alone: another seed. Words and a cut: ask the repair agent.
	if !strings.HasPrefix(tk[1].Change, "New seed") || tk[1].Seed == tk[0].Seed {
		t.Fatalf("second take: %q", tk[1].Change)
	}
	if !strings.HasPrefix(tk[2].Change, "Changed the framing") || tk[2].Seed != tk[1].Seed || tk[2].Status != domain.TakePassed {
		t.Fatalf("third take: %+v", tk[2])
	}
	asked := []string{}
	for _, j := range do[[]domain.Job](e, "GET", "/jobs?shot_id="+s.shot.ID, nil, 200) {
		if j.Type == "repair" {
			asked = append(asked, j.ModelName)
		}
		if j.Type == "check" && !strings.Contains(string(j.Output), "hard_cuts") {
			t.Errorf("the numbers are missing: %s", j.Output)
		}
	}
	if !slices.Equal(asked, []string{"Practice model", ""}) {
		t.Errorf("repairs ran on %q", asked)
	}
	q := seen[0]
	if want := `{"language":"English","lines":[{"person":0,"text":"You never asked me."}],"people":[{"name":"Vanessa","faces":2,"voice":true}]}`; q["spec"] != want {
		t.Errorf("spec: %s", q["spec"])
	}
	if q["face_0_0"] != string(png(3)) || q["face_0_1"] != string(png(2)) || q["voice_0"] != string(wav) || !strings.Contains(q["video"], "ftyp") || len(q) != 5 {
		t.Error("the wrong files were sent")
	}
}

func TestWithoutACheckerNothingIsMeasured(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	do[any](e, "PATCH", "/agents/checker", M{"model_id": nil}, 200)
	s := e.story()
	jobs := do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	if len(jobs) != 5 || slices.ContainsFunc(jobs, func(j domain.Job) bool { return j.Type == "check" }) {
		t.Fatalf("jobs: %+v", jobs)
	}
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	if tk := e.takes(s.shot.ID); tk[0].Status != domain.TakePassed {
		t.Fatalf("take: %+v", tk[0])
	}
	// One project can still have its own checker.
	m := do[[]domain.Model](e, "GET", "/models", nil, 200)[0]
	do[any](e, "PUT", "/projects/"+s.project.ID+"/agents/checker", M{"model_id": m.ID, "instructions": nil}, 200)
	if jobs := do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201); len(jobs) != 6 {
		t.Fatalf("got %d jobs", len(jobs))
	}
}
