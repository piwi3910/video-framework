package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func (e *env) say(project string, fields map[string]string, marked []byte, want int) []domain.Message {
	e.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	if marked != nil {
		f, _ := w.CreateFormFile("marked", "marked.png")
		f.Write(marked)
	}
	w.Close()
	req, _ := http.NewRequest("POST", e.url+"/api/projects/"+project+"/chat", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if want != 201 {
		send[any](e, req, want)
		return nil
	}
	return send[[]domain.Message](e, req, want)
}

func TestTalkToAnAgentAndApplyItsChange(t *testing.T) {
	e := start(t, t.TempDir())
	p := do[domain.Project](e, "POST", "/projects", M{"name": "Talk"}, 201)
	ep := do[domain.Episode](e, "POST", "/projects/"+p.ID+"/episodes", M{"title": "One"}, 201)
	sc := do[domain.Scene](e, "POST", "/episodes/"+ep.ID+"/scenes", M{"title": "Kitchen"}, 201)
	add := func(title string) domain.Shot {
		return do[domain.Shot](e, "POST", "/scenes/"+sc.ID+"/shots", M{"title": title, "spec": M{"action": "She waits.", "framing": "Wide shot", "duration_s": 5}}, 201)
	}
	a, b := add("A"), add("B")
	ask := map[string]string{"agent": "writer", "target": "episode", "target_id": ep.ID, "text": "Closer, please"}
	thread := func(agent, target string) []domain.Message {
		return do[[]domain.Message](e, "GET", "/projects/"+p.ID+"/chat/"+agent+"/"+target, nil, 200)
	}

	if ms := e.say(p.ID, ask, nil, 201); len(ms) != 2 || ms[0].Author != "you" || ms[1].State != domain.MessageThinking {
		t.Fatalf("sent: %+v", ms)
	}
	var m domain.Message
	eventually(t, "the writer answers", func() bool { m = thread("writer", ep.ID)[1]; return m.State != domain.MessageThinking })
	if m.State != domain.MessageProposed || len(m.Changes) != 1 || m.Changes[0].Before != "Wide shot" || m.Changes[0].After != "Close-up at eye level" {
		t.Fatalf("answer: %+v", m)
	}
	if s := do[domain.Shot](e, "GET", "/shots/"+a.ID, nil, 200); s.Spec.Framing != "Wide shot" {
		t.Fatal("a proposal must not change anything by itself")
	}
	if m = do[domain.Message](e, "POST", "/messages/"+m.ID+"/apply", M{"quality": "storyboard"}, 200); m.State != domain.MessageApplied {
		t.Fatalf("applied: %+v", m)
	}
	do[any](e, "POST", "/messages/"+m.ID+"/apply", M{}, 409)
	var s domain.Shot
	eventually(t, "the storyboard is there", func() bool {
		s = do[domain.Shot](e, "GET", "/shots/"+a.ID, nil, 200)
		return s.Status == domain.ShotNeedsYou
	})
	if k := s.LatestTake; s.Spec.Framing != "Close-up at eye level" || k.Quality != domain.QualityStoryboard || k.Status != domain.TakePassed || k.Media == nil {
		t.Fatalf("shot: %+v, take %+v", s.Spec, k)
	}
	do[any](e, "POST", "/takes/"+s.LatestTake.ID+"/approve", nil, 409) // only finals can be approved

	// A marked picture reaches the model, and the user sees it again in the conversation.
	ask = map[string]string{"agent": "reviewer", "target": "shot", "target_id": a.ID, "text": "", "marks": `[{"shape":"circle","box":[100,200,300,400]}]`}
	png, _ := os.ReadFile(pngFile(t))
	e.say(p.ID, ask, png, 201)
	eventually(t, "the reviewer answers", func() bool { m = thread("reviewer", a.ID)[1]; return m.State != domain.MessageThinking })
	if !strings.HasPrefix(m.Text, "I looked at 1 pictures") || thread("reviewer", a.ID)[0].Marked == nil {
		t.Fatalf("marked: %+v", m)
	}
	if n := len(thread("writer", ep.ID)); n != 2 {
		t.Fatalf("conversations mix: %d", n)
	}
	ask["text"], ask["marks"] = "", ""
	e.say(p.ID, ask, nil, 400)
	ask["agent"], ask["text"] = "nobody", "Hi"
	e.say(p.ID, ask, nil, 400)
	other := do[domain.Project](e, "POST", "/projects", M{"name": "Other"}, 201)
	ask["agent"] = "reviewer"
	e.say(other.ID, ask, nil, 404)

	// An episode only runs what is missing.
	js := do[[]domain.Job](e, "POST", "/episodes/"+ep.ID+"/run", M{"quality": "storyboard"}, 201)
	for _, j := range js {
		if *j.ShotID != b.ID || j.Priority != 10 {
			t.Errorf("job %s for shot %s, priority %d", j.Type, *j.ShotID, j.Priority)
		}
	}
	eventually(t, "the second storyboard is there", func() bool {
		return do[domain.Shot](e, "GET", "/shots/"+b.ID, nil, 200).Status == domain.ShotNeedsYou
	})
	do[any](e, "POST", "/episodes/"+ep.ID+"/run", M{"quality": "storyboard"}, 409)
	do[any](e, "POST", "/shots/"+b.ID+"/run", M{"quality": "best"}, 400)
	do[any](e, "DELETE", "/projects/"+p.ID+"?confirm="+p.Slug, nil, 204)
}
