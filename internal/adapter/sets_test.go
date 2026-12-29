package adapter

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestSets(t *testing.T) {
	var got string
	status, reply := 200, "\x89PNG"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(b)
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	defer srv.Close()
	m := domain.Model{Name: "S", BaseURL: srv.URL}
	q := SetRequest{Action: SetStill, Set: json.RawMessage(`{"a":1}`), Camera: "wide", Width: 64, Height: 64, Actors: []SetActor{{Name: "Ann", Mark: "door", Color: "#ffffff"}}}
	b, err := Sets{}.Set(t.Context(), m, q)
	if want := `POST /still {"set":{"a":1},"camera":"wide","width":64,"height":64,"actors":[{"name":"Ann","mark":"door","color":"#ffffff"}]}`; err != nil || got != want || b.Mime != "image/png" {
		t.Fatalf("%v %v\n%s", err, b.Mime, got)
	}
	status, reply = 400, `{"error":"The table goes through the wall."}`
	var bad domain.BadInput
	if _, err = (Sets{}).Set(t.Context(), m, q); !errors.As(err, &bad) || bad.Msg != "The table goes through the wall." {
		t.Fatal(err)
	}
	status = 500
	if _, err = (Sets{}).Set(t.Context(), m, q); err == nil || errors.As(err, &bad) {
		t.Fatal(err)
	}
}

func TestReferenceClipIsTakenApart(t *testing.T) {
	w, err := loadWorkflow("h3-reference-video")
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.build(MediaRequest{Prompt: "p"}, map[string][]string{"images": {"a.png"}, "videos": {"a.mp4"}}, "", "x")
	if err != nil {
		t.Fatal(err)
	}
	link := g["7"].Inputs["ref_videos.ref_video_0"].([]any)[0].(string)
	frames := g[link]
	from, _ := frames.Inputs["video"].([]any)
	if frames.Class != "GetVideoComponents" || g[from[0].(string)].Class != "LoadVideo" || g[from[0].(string)].Inputs["file"] != "a.mp4" {
		t.Fatalf("%+v", g)
	}
	if _, err := w.build(MediaRequest{}, map[string][]string{"videos": {"1", "2", "3", "4"}}, "", "x"); err == nil || !strings.Contains(err.Error(), "at most 3") {
		t.Fatal(err)
	}
}
