package adapter

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestChecks(t *testing.T) {
	reply, status := `{"measured":{"hard_cuts":1},"findings":[{"code":"F-CUT","severity":"fail","detail":"x"}]}`, 200
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			io.WriteString(w, `{"ok":true,"checks":["faces","words"]}`)
			return
		}
		if r.ContentLength <= 0 {
			t.Error("the service needs a length")
		}
		mr, _ := r.MultipartReader()
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			got[p.FormName()] = string(b)
		}
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	defer srv.Close()
	m := domain.Model{Name: "Checks", Adapter: "checks", BaseURL: srv.URL}
	a, err := For(m)
	if err != nil {
		t.Fatal(err)
	}
	req := MeasureRequest{Video: Blob{Mime: "video/mp4", Data: []byte("film")}, Language: "English", Lines: []MeasureLine{{1, "Hi."}},
		People: []MeasurePerson{{Name: "Ann"}, {Name: "Bea", Faces: []Blob{{Mime: "image/png", Data: []byte("a")}, {Mime: "image/png", Data: []byte("b")}}, Voice: &Blob{Mime: "audio/wav", Data: []byte("v")}}}}
	out, err := a.Measure(t.Context(), m, req)
	if err != nil || out.Measured["hard_cuts"] != 1.0 || len(out.Findings) != 1 || out.Findings[0].Code != "F-CUT" {
		t.Fatalf("%v %+v", err, out)
	}
	spec := `{"language":"English","lines":[{"person":1,"text":"Hi."}],"people":[{"name":"Ann","faces":0,"voice":false},{"name":"Bea","faces":2,"voice":true}]}`
	if got["spec"] != spec || got["video"] != "film" || got["face_1_0"] != "a" || got["face_1_1"] != "b" || got["voice_1"] != "v" || len(got) != 5 {
		t.Fatalf("%v", got)
	}
	if s, err := a.Test(t.Context(), m); err != nil || !strings.Contains(s, "faces, words") {
		t.Fatal(s, err)
	}
	for _, bad := range []string{`{}`, `{"measured":{},"findings":[{"code":"F-CUT","severity":"terrible"}]}`} {
		if reply = bad; true {
			if _, err := a.Measure(t.Context(), m, req); err == nil {
				t.Errorf("accepted %s", bad)
			}
		}
	}
	reply, status = `{"error":"The video is damaged."}`, 422
	if _, err := a.Measure(t.Context(), m, req); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatal(err)
	}
	// The practice model's stills are not sent.
	req.Video.Mime = "image/png"
	if out, err := a.Measure(t.Context(), m, req); err != nil || out.Findings[0].Code != "F-MEDIA" || out.Findings[0].Severity != domain.SeverityWarn {
		t.Fatalf("%v %+v", err, out)
	}
	for _, other := range []Adapter{OpenAI{}, ComfyUI{}} {
		if _, err := other.Measure(t.Context(), m, req); !errors.Is(err, ErrUnsupported) {
			t.Fatal(err)
		}
	}
}
