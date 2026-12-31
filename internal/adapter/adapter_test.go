package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
)

// comfy is a small stand-in for a ComfyUI server.
type comfy struct {
	mu      sync.Mutex
	prompts []map[string]node
	known   map[string]string // render id -> status_str, "" while it runs
	fail    string
}

func (c *comfy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	js := func(v any) { json.NewEncoder(w).Encode(v) }
	id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/object_info/"):
		js(map[string]any{id: map[string]any{"input": map[string]any{"required": map[string]any{"mystery": []any{"INT", map[string]any{"default": 7}}}}}})
	case r.URL.Path == "/api/upload/image":
		_, h, _ := r.FormFile("image")
		js(map[string]any{"name": h.Filename})
	case r.URL.Path == "/api/prompt":
		var b struct{ Prompt map[string]node }
		json.NewDecoder(r.Body).Decode(&b)
		c.prompts = append(c.prompts, b.Prompt)
		c.known["r1"] = "success"
		js(map[string]any{"prompt_id": "r1"})
	case strings.HasPrefix(r.URL.Path, "/api/history/"):
		st, ok := c.known[id]
		if !ok || st == "" {
			js(map[string]any{})
			return
		}
		if c.fail != "" {
			js(map[string]any{id: map[string]any{"status": map[string]any{"status_str": "error", "messages": []any{[]any{"execution_error", map[string]any{"node_type": "VAEDecode", "exception_message": c.fail}}}}}})
			return
		}
		js(map[string]any{id: map[string]any{"status": map[string]any{"status_str": st}, "outputs": map[string]any{"16": map[string]any{"images": []any{map[string]any{"filename": "a.mp4", "subfolder": "studio", "type": "output"}}, "animated": []any{true}}}}})
	case r.URL.Path == "/api/view":
		if r.URL.Query().Get("filename") != "a.mp4" || r.URL.Query().Get("subfolder") != "studio" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, "video")
	default:
		w.WriteHeader(404)
	}
}

func TestComfyUIReferenceVideo(t *testing.T) {
	c := &comfy{known: map[string]string{}}
	srv := httptest.NewServer(c)
	defer srv.Close()
	m := domain.Model{Name: "H3", Adapter: "comfyui", BaseURL: srv.URL, Model: "h3-reference-video"}
	var ext string
	p := func(_ float64, id string) {
		if id != "" {
			ext = id
		}
	}
	req := MediaRequest{Kind: "video", Prompt: "hello", Width: 1344, Height: 768, Frames: 124, Seed: 9,
		Images: []Blob{{Mime: "image/png", Data: []byte("1")}, {Mime: "image/png", Data: []byte("2")}}, Audio: []Blob{{Mime: "audio/flac", Data: []byte("3")}}}
	b, err := ComfyUI{}.Media(t.Context(), m, req, "", p)
	if err != nil || string(b.Data) != "video" || ext != "r1" {
		t.Fatalf("%v %q %q", err, b.Data, ext)
	}
	g := c.prompts[0]
	in := g["7"].Inputs
	if in["prompt"] != "hello" || in["length"] != 124.0 || in["mystery"] != 7.0 || g["10"].Inputs["noise_seed"] != 9.0 {
		t.Fatalf("inputs: %v", in)
	}
	link := in["ref_images.ref_image_1"].([]any)[0].(string)
	if g[link].Class != "LoadImage" || g[in["ref_audios.ref_audio_0"].([]any)[0].(string)].Class != "LoadAudio" {
		t.Fatalf("references: %v", in)
	}
	// After a restart the finished render is fetched, not rendered again.
	if _, err := (ComfyUI{}).Media(t.Context(), m, req, "r1", p); err != nil || len(c.prompts) != 1 {
		t.Fatalf("%v, %d renders", err, len(c.prompts))
	}
	c.fail = "HIP out of memory"
	if _, err = (ComfyUI{}).Media(t.Context(), m, req, "", p); err == nil || !strings.Contains(err.Error(), "VAEDecode: HIP out of memory") {
		t.Fatal(err)
	}
	var down queue.Down
	if errors.As(err, &down) {
		t.Fatal("running out of memory is not a broken card")
	}
	c.fail = "HIP error: unspecified launch failure"
	if _, err := (ComfyUI{}).Media(t.Context(), m, req, "", p); !errors.As(err, &down) {
		t.Fatalf("a lost card must be reported: %v", err)
	}
	req.Images = make([]Blob, 10)
	for i := range req.Images {
		req.Images[i] = Blob{Mime: "image/png", Data: []byte{byte(i)}}
	}
	if _, err := (ComfyUI{}).Media(t.Context(), m, req, "", p); err == nil || !strings.Contains(err.Error(), "at most 9") {
		t.Fatal(err)
	}
}

func TestOpenAI(t *testing.T) {
	t.Setenv("STUDIO_TEST_KEY", "k")
	var got map[string]any
	reply := `{"choices":[{"finish_reason":"stop","message":{"content":"<think>{hm}</think> {\"a\":1}"}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, reply)
	}))
	defer srv.Close()
	m := domain.Model{Name: "Q", BaseURL: srv.URL, Model: "q", Options: map[string]any{"api_key_env": "STUDIO_TEST_KEY", "request": map[string]any{"max_tokens": 10.0}}}
	b, err := OpenAI{}.Chat(context.Background(), m, ChatRequest{System: "s", User: "u", Images: []Blob{{Mime: "image/png", Data: []byte("x")}}, Schema: map[string]any{"type": "object"}})
	if err != nil || string(b) != `{"a":1}` || got["max_tokens"] != 10.0 {
		t.Fatalf("%v %s %v", err, b, got)
	}
	reply = `{"choices":[{"finish_reason":"length","message":{"content":"{\"a\":"}}]}`
	if _, err := (OpenAI{}).Chat(context.Background(), m, ChatRequest{}); err == nil {
		t.Fatal("a cut-off answer must be an error")
	}
	m.Options = nil
	if _, err := (OpenAI{}).Chat(context.Background(), m, ChatRequest{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal(err)
	}
}

func TestWorkflowFollowsARecordedVoice(t *testing.T) {
	w, err := loadWorkflow("h3-reference-video")
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.build(MediaRequest{Kind: "video", Frames: 124}, nil, "line.wav", "x")
	if err != nil {
		t.Fatal(err)
	}
	if g["20"].Inputs["audio"] != "line.wav" || fmt.Sprint(g["11"].Inputs["conditioning"]) != "[21 0]" || fmt.Sprint(g["15"].Inputs["audio"]) != "[20 0]" {
		t.Errorf("wiring: %v %v %v", g["20"], g["11"], g["15"])
	}
}

func TestMusicWorkflow(t *testing.T) {
	w, err := loadWorkflow("ace-music")
	if err != nil || w.Kind != "music" {
		t.Fatal(err, w.Kind)
	}
	g, err := w.build(MediaRequest{Kind: "music", Prompt: "slow piano", Seconds: 62, Seed: 9}, nil, "", "studio/x")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"6", "7"} {
		if in := g[id].Inputs; in["caption"] != "slow piano" || in["lyrics"] != "" || in["duration"] != 62.0 || in["seed"] != int64(9) {
			t.Errorf("node %s: %v", id, in)
		}
	}
	if g["10"].Inputs["seed"] != int64(9) || g[w.Save].Inputs["filename_prefix"] != "studio/x" {
		t.Errorf("sampler %v, save %v", g["10"], g[w.Save])
	}
	for id, n := range g { // every connection leads somewhere
		for k, v := range n.Inputs {
			if l, ok := v.([]any); ok {
				if _, ok := g[l[0].(string)]; !ok {
					t.Errorf("node %s: %s comes from %v", id, k, l)
				}
			}
		}
	}
}

func TestQwenImageNamesItsReferencesFromOne(t *testing.T) {
	w, err := loadWorkflow("qwen-image")
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.build(MediaRequest{Kind: "image", Prompt: "Edit : turn this into a photo. <Picture 1> is the render, <Picture 2> the board.", Width: 1152, Height: 2016}, map[string][]string{"images": {"a.png", "b.png"}}, "", "x")
	if err != nil {
		t.Fatal(err)
	}
	in := g["5"].Inputs
	if in["images.image_1"] == nil || in["images.image_2"] == nil || in["images.image_0"] != nil {
		t.Errorf("%v", in)
	}
	if in["prompt"] != "Turn this into a photo. <image1> is the render, <image2> the board." {
		t.Error(in["prompt"])
	}
	if !grows([]any{"COMFY_AUTOGROW_V3", map[string]any{"template": map[string]any{"min": float64(0)}}}) || grows([]any{"INT", map[string]any{"default": 1}}) {
		t.Error("a list that may be empty needs no value")
	}
}
