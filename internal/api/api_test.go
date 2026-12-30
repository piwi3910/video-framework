package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/pipeline"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

type env struct {
	t    *testing.T
	s    *store.Store
	url  string
	root string
	stop func()
}

func start(t *testing.T, root string) *env {
	t.Helper()
	s, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Do(t.Context(), (*store.T).Seed); err != nil {
		t.Fatal(err)
	}
	q := queue.New(s)
	p := pipeline.New(s, q)
	srv := httptest.NewServer(New(s, q, p, fstest.MapFS{"index.html": {Data: []byte("<title>gui</title>")}}))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	watching := make(chan struct{})
	go func() { p.Supervise(ctx, 50*time.Millisecond); close(watching) }()
	go func() { q.Start(ctx); <-watching; close(done) }()
	e := &env{t: t, s: s, url: srv.URL, root: root}
	stopped := false
	e.stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		<-done
		srv.CloseClientConnections()
		srv.Close()
		s.Close()
	}
	t.Cleanup(e.stop)
	return e
}

// do sends a request, checks the status and decodes the answer.
func do[X any](e *env, method, path string, in any, want int) X {
	e.t.Helper()
	var r io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.url+"/api"+path, r)
	return send[X](e, req, want)
}

func send[X any](e *env, req *http.Request, want int) (out X) {
	e.t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		e.t.Fatalf("%s %s: got %d, want %d: %s", req.Method, req.URL.Path, res.StatusCode, want, b)
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &out); err != nil {
			e.t.Fatalf("%s %s: %v: %s", req.Method, req.URL.Path, err, b)
		}
	}
	return
}

type M = map[string]any

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("timed out waiting until %s", what)
}

func (e *env) practice(opts M) domain.Model {
	m := do[[]domain.Model](e, "GET", "/models", nil, 200)[0]
	return do[domain.Model](e, "PATCH", "/models/"+m.ID, M{"options": opts}, 200)
}

type story struct {
	project   domain.Project
	scene     domain.Scene
	character domain.LibraryItem
	shot      domain.Shot
}

func (e *env) story() (s story) {
	s.project = do[domain.Project](e, "POST", "/projects", M{"name": "The Watch Shop"}, 201)
	s.character = do[domain.LibraryItem](e, "POST", "/projects/"+s.project.ID+"/items", M{"kind": "character", "name": "Vanessa", "description": "a woman with dark wavy hair", "rules": []string{"Her jacket ends at the waist"}}, 201)
	s.character = do[domain.LibraryItem](e, "POST", "/items/"+s.character.ID+"/approve", nil, 200)
	ep := do[domain.Episode](e, "POST", "/projects/"+s.project.ID+"/episodes", M{"title": "Pilot"}, 201)
	s.scene = do[domain.Scene](e, "POST", "/episodes/"+ep.ID+"/scenes", M{"title": "Kitchen"}, 201)
	s.shot = do[domain.Shot](e, "POST", "/scenes/"+s.scene.ID+"/shots", M{"title": "The line", "item_ids": []string{s.character.ID},
		"spec": M{"action": "She looks up", "framing": "Close-up", "duration_s": 5, "dialogue": []M{{"speaker_item_id": s.character.ID, "line": "You never asked me.", "manner": "says quietly"}}}}, 201)
	return
}

func (e *env) shot(id string) domain.Shot { return do[domain.Shot](e, "GET", "/shots/"+id, nil, 200) }
func (e *env) takes(id string) []domain.Take {
	return do[[]domain.Take](e, "GET", "/shots/"+id+"/takes", nil, 200)
}

func TestFailedReviewIsRepairedThenWaitsForAPerson(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{"fail_first_take": true})
	s := e.story()
	if jobs := do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201); len(jobs) != 7 {
		t.Fatalf("got %d jobs", len(jobs))
	}
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	tk := e.takes(s.shot.ID)
	if len(tk) != 2 || tk[1].Status != domain.TakeRejected || tk[0].Status != domain.TakePassed {
		t.Fatalf("takes: %+v", tk)
	}
	if !strings.HasPrefix(tk[0].Change, "Changed the framing") || tk[0].Seed != tk[1].Seed {
		t.Fatalf("a repair must change one thing: %q, seeds %d and %d", tk[0].Change, tk[0].Seed, tk[1].Seed)
	}
	if !strings.Contains(tk[0].Prompt, "<d>[English] You never asked me.</d>") {
		t.Fatalf("prompt lost the line: %s", tk[0].Prompt)
	}
	if got := e.shot(s.shot.ID).Spec.Framing; got != "Close-up" {
		t.Fatalf("a repair changed the shot itself: %q", got)
	}
	sh := do[domain.Shot](e, "POST", "/takes/"+tk[0].ID+"/approve", nil, 200)
	if sh.Status != domain.ShotApproved || *sh.ApprovedTakeID != tk[0].ID {
		t.Fatalf("shot: %+v", sh)
	}
}

func TestAFalseAlarmDoesNotCostARender(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{"fail_first_take": true, "false_alarm": true})
	s := e.story()
	do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	tk := e.takes(s.shot.ID)
	if len(tk) != 1 || tk[0].Status != domain.TakePassed || !slices.ContainsFunc(tk[0].Findings, func(f domain.Finding) bool { return f.Code == "R-MALFORMED" && f.Severity == domain.SeverityWarn }) {
		t.Fatalf("takes: %+v", tk)
	}
}

func TestThreeTakesAtMost(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{"people": 2}) // the reviewer always sees one person too many
	s := e.story()
	do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	tk := e.takes(s.shot.ID)
	if len(tk) != pipeline.MaxRounds {
		t.Fatalf("got %d takes", len(tk))
	}
	// The user's own rejection starts a fresh run of up to three takes.
	do[[]domain.Job](e, "POST", "/takes/"+tk[0].ID+"/reject", M{"reason": "Too dark"}, 201)
	eventually(t, "the second run ends", func() bool {
		return e.shot(s.shot.ID).Status == domain.ShotNeedsYou && len(e.takes(s.shot.ID)) == 2*pipeline.MaxRounds
	})
}

func TestLibraryVersions(t *testing.T) {
	e := start(t, t.TempDir())
	s := e.story()
	upload := func(role string, data []byte, want int) domain.LibraryItem {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		w.WriteField("role", role)
		f, _ := w.CreateFormFile("file", "../../evil.png")
		f.Write(data)
		w.Close()
		req, _ := http.NewRequest("POST", e.url+"/api/items/"+s.character.ID+"/files", &b)
		req.Header.Set("Content-Type", w.FormDataContentType())
		return send[domain.LibraryItem](e, req, want)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 600)...)
	x := upload("front", png, 201)
	if x.Latest.Number != 2 || x.Latest.Status != "draft" || x.Approved.Number != 1 || len(x.Approved.Files) != 0 || len(x.Latest.Files) != 1 {
		t.Fatalf("an approved version changed: %+v", x)
	}
	upload("audio", png, 400)
	upload("front", []byte("<svg onload=alert(1)>"), 400)
	upload("front", nil, 400)

	x = do[domain.LibraryItem](e, "POST", "/items/"+x.ID+"/approve", nil, 200)
	sh := e.shot(s.shot.ID)
	if sh.Refs[0].VersionNumber != 1 || !sh.Refs[0].Outdated {
		t.Fatalf("the shot must keep version 1 and say it is outdated: %+v", sh.Refs)
	}
	if sh = do[domain.Shot](e, "PATCH", "/shots/"+sh.ID, M{"item_ids": []string{s.character.ID}}, 200); sh.Refs[0].VersionNumber != 1 {
		t.Fatal("saving a shot moved it to a newer version")
	}
	if sh = do[domain.Shot](e, "POST", "/shots/"+sh.ID+"/update-refs", nil, 200); sh.Refs[0].VersionNumber != 2 || sh.Refs[0].Outdated {
		t.Fatalf("refs: %+v", sh.Refs)
	}
	// Removing the file from a new draft must leave version 2 and the file on disk alone.
	file := x.Latest.Files[0]
	x = do[domain.LibraryItem](e, "DELETE", "/items/"+x.ID+"/files/"+file.ID, nil, 200)
	if len(x.Latest.Files) != 0 || len(x.Approved.Files) != 1 {
		t.Fatalf("item: %+v", x)
	}
	res, err := http.Get(e.url + file.URL)
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("file: %v %v", err, res)
	}
	res.Body.Close()
	filepath.WalkDir(filepath.Join(e.root, "projects"), func(p string, _ os.DirEntry, _ error) error {
		if strings.Contains(p, "evil") || strings.Contains(p, ".in-") {
			t.Errorf("unexpected file %s", p)
		}
		return nil
	})
	draft := do[domain.LibraryItem](e, "POST", "/projects/"+s.project.ID+"/items", M{"kind": "prop", "name": "Key"}, 201)
	do[any](e, "POST", "/items/"+draft.ID+"/approve", nil, 409)
	do[any](e, "PATCH", "/shots/"+s.shot.ID, M{"item_ids": []string{s.character.ID, draft.ID}}, 400)
	do[any](e, "PATCH", "/shots/"+s.shot.ID, M{"item_ids": []string{}}, 400) // she still speaks
}

func TestAgentsPointToDifferentModels(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	pool := do[domain.Pool](e, "POST", "/pools", M{"name": "Second GPU", "slots": 1}, 201)
	add := func(name string, caps ...string) domain.Model {
		return do[domain.Model](e, "POST", "/models", M{"name": name, "adapter": "fake", "model": "x", "capabilities": caps, "pool_id": pool.ID, "enabled": true}, 201)
	}
	eyes, words := add("Eyes", "vision"), add("Words", "text")
	do[any](e, "PATCH", "/agents/reviewer", M{"model_id": words.ID}, 400)
	do[domain.Agent](e, "PATCH", "/agents/reviewer", M{"model_id": eyes.ID}, 200)
	do[any](e, "PUT", "/projects/"+s.project.ID+"/agents/rule_checker", M{"model_id": eyes.ID, "instructions": nil}, 200)
	do[any](e, "DELETE", "/models/"+eyes.ID, nil, 409)
	do[any](e, "PATCH", "/models/"+eyes.ID, M{"capabilities": []string{"text"}}, 409)
	do[any](e, "POST", "/models", M{"name": "Leaky", "adapter": "fake", "capabilities": []string{"text"}, "pool_id": pool.ID, "options": M{"api_key": "x"}}, 400)

	do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	for _, j := range do[[]domain.Job](e, "GET", "/jobs?shot_id="+s.shot.ID, nil, 200) {
		want := map[string]string{"render": "Practice model", "review": "Eyes", "watch": "Eyes", "rules": "Eyes", "check": "Practice model"}[j.Type]
		if j.ModelName != want {
			t.Errorf("%s ran on %q, want %q", j.Type, j.ModelName, want)
		}
	}
	// With its model switched off, an agent's jobs wait and say why.
	do[any](e, "PATCH", "/models/"+eyes.ID, M{"enabled": false}, 200)
	do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	waiting := func() bool {
		return slices.ContainsFunc(do[[]domain.Job](e, "GET", "/jobs?status=ready", nil, 200), func(j domain.Job) bool { return j.Type == "review" && strings.Contains(j.Error, "no enabled model") })
	}
	eventually(t, "the review waits", waiting)
	do[any](e, "PATCH", "/models/"+eyes.ID, M{"enabled": true}, 200)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
}

func TestOneModelRunsInSeveralPools(t *testing.T) {
	e := start(t, t.TempDir())
	m := e.practice(M{"delay_ms": 300})
	do[any](e, "PATCH", "/pools/"+m.PoolID, M{"slots": 1}, 200)
	more := []M{}
	for i := range 3 {
		p := do[domain.Pool](e, "POST", "/pools", M{"name": fmt.Sprint("GPU ", i), "slots": 1}, 201)
		more = append(more, M{"pool_id": p.ID})
	}
	do[any](e, "PATCH", "/models/"+m.ID, M{"replicas": append(more, M{"pool_id": m.PoolID})}, 400)
	m = do[domain.Model](e, "PATCH", "/models/"+m.ID, M{"replicas": more}, 200)
	do[any](e, "DELETE", "/pools/"+m.Replicas[2].PoolID, nil, 409)
	if x := do[M](e, "POST", "/models/"+m.ID+"/test", nil, 200); !strings.Contains(x["detail"].(string), "All 4 places") {
		t.Fatal(x)
	}
	s := e.story()
	for range 8 {
		do[domain.Job](e, "POST", "/items/"+s.character.ID+"/generate", M{"role": "front"}, 201)
	}
	most := 0
	eventually(t, "all eight are done", func() bool {
		q := do[domain.QueueState](e, "GET", "/queue", nil, 200)
		for _, p := range q.Pools {
			if p.Running > 1 {
				t.Fatalf("%d jobs in one slot", p.Running)
			}
		}
		most = max(most, q.Counts[domain.JobRunning])
		return q.Counts[domain.JobSucceeded] == 8
	})
	if most != 4 {
		t.Fatalf("%d ran at once, want 4", most)
	}
}

func TestScheduleCancelAndRetry(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{"delay_ms": 60000})
	s := e.story()
	later := time.Now().Add(time.Hour)
	jobs := do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{"run_after": later, "priority": 5}, 201)
	time.Sleep(100 * time.Millisecond)
	if j := do[domain.Job](e, "GET", "/jobs/"+jobs[0].ID, nil, 200); j.Status != domain.JobReady || j.Priority != 5 {
		t.Fatalf("a scheduled job started early: %+v", j)
	}
	do[any](e, "PATCH", "/shots/"+s.shot.ID, M{"title": "x"}, 409)
	do[any](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 409)
	for _, j := range jobs {
		do[domain.Job](e, "PATCH", "/jobs/"+j.ID, M{"run_after": nil}, 200)
	}
	job := func(i int) domain.Job { return do[domain.Job](e, "GET", "/jobs/"+jobs[i].ID, nil, 200) }
	eventually(t, "the render runs", func() bool { return job(1).Status == domain.JobRunning })
	do[domain.Job](e, "POST", "/jobs/"+jobs[1].ID+"/cancel", nil, 200)
	for i := 1; i < 6; i++ {
		if job(i).Status != domain.JobCancelled {
			t.Fatalf("job %d is %s", i, job(i).Status)
		}
	}
	if sh := e.shot(s.shot.ID); sh.Status != domain.ShotNeedsYou || sh.LatestTake.Status != domain.TakeError {
		t.Fatalf("shot: %+v", sh)
	}
	eventually(t, "the GPU slot is free", func() bool { return do[domain.QueueState](e, "GET", "/queue", nil, 200).Pools[0].Running == 0 })
	do[any](e, "POST", "/jobs/"+jobs[2].ID+"/retry", nil, 409) // the render has to come first
	e.practice(M{})
	do[domain.Job](e, "POST", "/jobs/"+jobs[1].ID+"/retry", nil, 200)
	eventually(t, "the take passes", func() bool { return e.shot(s.shot.ID).LatestTake.Status == domain.TakePassed })
	if f := e.shot(s.shot.ID).LatestTake.Findings; slices.ContainsFunc(f, func(x domain.Finding) bool { return x.Code == "JOB" }) {
		t.Fatalf("the old error is still shown: %+v", f)
	}
}

func TestRestartPicksUpInterruptedJobs(t *testing.T) {
	root := t.TempDir()
	e := start(t, root)
	e.practice(M{"delay_ms": 60000})
	s := e.story()
	jobs := do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the render runs", func() bool {
		return do[domain.Job](e, "GET", "/jobs/"+jobs[1].ID, nil, 200).Status == domain.JobRunning
	})
	e.stop()
	b, err := os.ReadFile(filepath.Join(root, "projects", "the-watch-shop", "project.json"))
	if err != nil || !strings.Contains(string(b), "Vanessa") {
		t.Fatalf("project.json: %v", err)
	}
	e = start(t, root)
	// Interrupted by a restart isn't a failed attempt, so the count stays at 1.
	eventually(t, "the job is claimed again", func() bool {
		return do[domain.Job](e, "GET", "/jobs/"+jobs[1].ID, nil, 200).Attempts == 1
	})
	if e.shot(s.shot.ID).Status != domain.ShotWorking {
		t.Fatal("the shot forgot it was working")
	}
}

func TestPoolSlotsAndPriority(t *testing.T) {
	e := start(t, t.TempDir())
	do[any](e, "POST", "/queue/pause", nil, 200)
	e.practice(M{"delay_ms": 50})
	pool := do[[]domain.Pool](e, "GET", "/pools", nil, 200)[0]
	do[any](e, "PATCH", "/pools/"+pool.ID, M{"slots": 1}, 200)
	s := e.story()
	ids := []string{}
	for i := range 4 {
		j := do[domain.Job](e, "POST", "/items/"+s.character.ID+"/generate", M{"role": "front", "priority": i % 2}, 201)
		ids = append(ids, j.ID)
	}
	do[any](e, "POST", "/queue/resume", nil, 200)
	most := 0
	eventually(t, "all four are done", func() bool {
		q := do[domain.QueueState](e, "GET", "/queue", nil, 200)
		most = max(most, q.Counts[domain.JobRunning])
		return q.Counts[domain.JobSucceeded] == 4
	})
	if most > 1 {
		t.Fatalf("%d jobs ran at once in one slot", most)
	}
	began := func(i int) time.Time { return *do[domain.Job](e, "GET", "/jobs/"+ids[i], nil, 200).StartedAt }
	if !began(1).Before(began(0)) || !began(3).Before(began(0)) || !began(0).Before(began(2)) {
		t.Fatal("priority comes first, then age")
	}
	if x := do[domain.LibraryItem](e, "GET", "/items/"+s.character.ID, nil, 200); len(x.Latest.Files) != 4 || x.Latest.Number != 2 {
		t.Fatalf("item: %+v", x.Latest)
	}
}

func TestWriterMakesShotsFromLibraryItems(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	j := do[domain.Job](e, "POST", "/scenes/"+s.scene.ID+"/write", M{"brief": "She comes home."}, 201)
	eventually(t, "the writer is done", func() bool { return do[domain.Job](e, "GET", "/jobs/"+j.ID, nil, 200).Status == domain.JobSucceeded })
	shots := do[[]domain.Shot](e, "GET", "/scenes/"+s.scene.ID+"/shots", nil, 200)
	if len(shots) != 3 || shots[2].Refs[0].ItemName != "Vanessa" || shots[2].Spec.Dialogue[0].SpeakerItemID != s.character.ID {
		t.Fatalf("shots: %+v", shots)
	}
}

func TestOtherSitesCantChangeAnything(t *testing.T) {
	e := start(t, t.TempDir())
	req, _ := http.NewRequest("POST", e.url+"/api/projects", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 403 {
		t.Fatalf("%v %v", err, res.Status)
	}
	res.Body.Close()
	do[any](e, "GET", "/nothing", nil, 404)
	do[any](e, "GET", "/projects/nope", nil, 404)
	res, _ = http.Get(e.url + "/projects/abc/library")
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "gui") {
		t.Fatal("client routes must load the GUI")
	}
	res, _ = http.Get(e.url + "/..%2f..%2fetc/passwd")
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(b), "root:") {
		t.Fatal("path escape")
	}
}

func TestEvents(t *testing.T) {
	e := start(t, t.TempDir())
	res, err := http.Get(e.url + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	p := do[domain.Project](e, "POST", "/projects", M{"name": "Live"}, 201)
	buf, got := make([]byte, 4096), ""
	for !strings.Contains(got, p.ID) {
		n, err := res.Body.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		got += string(buf[:n])
	}
	if !strings.Contains(got, fmt.Sprintf(`"project_id":%q`, p.ID)) {
		t.Fatal(got)
	}
}
