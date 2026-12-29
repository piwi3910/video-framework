package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

const setPNG = "\x89PNG\r\n\x1a\nset"

type setsStub struct {
	mu       sync.Mutex
	refuse   int // how many checks fail
	requests map[string][]string
}

func (s *setsStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests[r.URL.Path] = append(s.requests[r.URL.Path], string(b))
	switch r.URL.Path {
	case "/schema":
		io.WriteString(w, `{"type":"object"}`)
	case "/fit":
		if s.refuse > 0 {
			s.refuse--
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"The table goes through the wall."}`)
			return
		}
		var in struct{ Set json.RawMessage }
		json.Unmarshal(b, &in)
		w.Write(in.Set)
	case "/still":
		io.WriteString(w, setPNG)
	default:
		w.WriteHeader(404)
	}
}

func (e *env) jobsOf(q string) []domain.Job { return do[[]domain.Job](e, "GET", "/jobs?"+q, nil, 200) }

func TestSetFromTheBuilderToATake(t *testing.T) {
	stub := &setsStub{requests: map[string][]string{}, refuse: 1}
	srv := httptest.NewServer(stub)
	defer srv.Close()
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	place := do[domain.LibraryItem](e, "POST", "/projects/"+s.project.ID+"/items", M{"kind": "place", "name": "Kitchen", "description": "a small kitchen"}, 201)
	do[any](e, "PATCH", "/agents/set_renderer", M{"model_id": nil}, 200)
	do[any](e, "POST", "/items/"+place.ID+"/set/build", M{}, 409)
	pool := do[[]domain.Pool](e, "GET", "/pools", nil, 200)[0]
	m := do[domain.Model](e, "POST", "/models", M{"name": "Sets", "adapter": "sets", "base_url": srv.URL, "capabilities": []string{"set"}, "pool_id": pool.ID, "enabled": true}, 201)
	do[any](e, "PATCH", "/agents/set_renderer", M{"model_id": m.ID}, 200)

	// The first answer is refused, the second one is kept.
	j := do[domain.Job](e, "POST", "/items/"+place.ID+"/set/build", M{"note": "make it bright"}, 201)
	eventually(t, "the set is built", func() bool { return do[domain.Job](e, "GET", "/jobs/"+j.ID, nil, 200).Status == domain.JobSucceeded })
	place = do[domain.LibraryItem](e, "POST", "/items/"+place.ID+"/approve", nil, 200)
	if !place.Latest.HasSet() || len(stub.requests["/fit"]) != 2 {
		t.Fatalf("%s, %d tries", place.Latest.Set, len(stub.requests["/fit"]))
	}
	f := do[domain.AssetFile](e, "POST", "/items/"+place.ID+"/set/preview", M{"camera": "wide"}, 200)
	do[any](e, "POST", "/items/"+place.ID+"/set/preview", M{"camera": "wide"}, 200)
	do[any](e, "POST", "/items/"+place.ID+"/set/preview", M{"camera": "roof"}, 400)
	if n := len(stub.requests["/still"]); n != 1 {
		t.Fatalf("the same still was rendered %d times", n)
	}
	res, err := http.Get(e.url + f.URL)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != setPNG || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("%q", b)
	}
	do[any](e, "GET", "/projects/"+s.project.ID+"/set-files/..%2Fproject.json", nil, 404)

	staging := M{"camera": "wide", "actors": []M{{"item_id": s.character.ID, "mark": "door", "facing": "camera"}}}
	spec := M{"action": "She looks up", "duration_s": 5, "staging": staging}
	do[any](e, "PATCH", "/shots/"+s.shot.ID, M{"spec": spec, "item_ids": []string{s.character.ID, place.ID}}, 200)
	do[any](e, "POST", "/shots/"+s.shot.ID+"/staging/preview", M{"staging": staging}, 200)
	do[any](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	if n := slices.IndexFunc(e.jobsOf("shot_id="+s.shot.ID), func(j domain.Job) bool { return j.Type == "set_render" && j.Status == domain.JobSucceeded }); n < 0 {
		t.Fatal("the set was not rendered")
	}
	tk := e.takes(s.shot.ID)[0]
	if tk.Media == nil || !strings.Contains(tk.Prompt, "the red mannequin marks <Subject 1>") {
		t.Fatalf("%+v", tk)
	}
	last := stub.requests["/still"][len(stub.requests["/still"])-1]
	if !strings.Contains(last, `"width":768,"height":1344`) || !strings.Contains(last, `"facing":"camera"`) {
		t.Fatal(last)
	}

	// A staging that the set can't follow is refused before anything runs.
	staging["camera"] = "roof"
	do[any](e, "PATCH", "/shots/"+s.shot.ID, M{"spec": spec}, 200)
	do[any](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 400)
}

func TestEditingASetStartsADraft(t *testing.T) {
	e := start(t, t.TempDir())
	s := e.story()
	place := do[domain.LibraryItem](e, "POST", "/projects/"+s.project.ID+"/items", M{"kind": "place", "name": "Kitchen", "description": "a small kitchen"}, 201)
	set := json.RawMessage(`{"cameras":[{"name":"wide"}],"marks":[{"name":"door"}]}`)
	put := func(set any, want int) domain.LibraryItem {
		return do[domain.LibraryItem](e, "PUT", "/items/"+place.ID+"/set", M{"set": set}, want)
	}
	put(M{"cameras": []any{}}, 400)
	do[any](e, "PUT", "/items/"+place.ID+"/set", M{}, 400)
	do[any](e, "PUT", "/items/"+s.character.ID+"/set", M{"set": set}, 400)
	put(set, 200)
	do[any](e, "POST", "/items/"+place.ID+"/approve", nil, 200)
	// Other changes keep the set, and removing it leaves the approved version alone.
	x := do[domain.LibraryItem](e, "PATCH", "/items/"+place.ID, M{"description": "a big kitchen"}, 200)
	if x.Latest.Number != 2 || string(x.Latest.Set) != string(set) {
		t.Fatalf("%+v", x.Latest)
	}
	if x = put(nil, 200); x.Latest.HasSet() || !x.Approved.HasSet() || x.Latest.Number != 2 {
		t.Fatalf("%+v", x)
	}
}
