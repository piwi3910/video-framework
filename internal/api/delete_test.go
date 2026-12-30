package api

import (
	"bytes"
	"database/sql"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
)

func pngFile(t *testing.T) string {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, 64, 64)))
	p := filepath.Join(t.TempDir(), "p.png")
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *env) upload(item, file string) domain.LibraryItem {
	data, _ := os.ReadFile(file)
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	w.WriteField("role", "front")
	f, _ := w.CreateFormFile("file", "x.png")
	f.Write(data)
	w.Close()
	req, _ := http.NewRequest("POST", e.url+"/api/items/"+item+"/files", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return send[domain.LibraryItem](e, req, 201)
}

// trashed reports whether the file left its place and is in the trash under the same path.
func (e *env) trashed(path string) bool {
	rel, _ := filepath.Rel(e.root, path)
	in, _ := filepath.Glob(filepath.Join(e.root, "trash", "*", rel))
	_, err := os.Stat(path)
	return os.IsNotExist(err) && len(in) == 1
}

func (e *env) refused(path, why string) {
	e.t.Helper()
	msg := do[map[string]map[string]string](e, "DELETE", path, nil, 409)["error"]["message"]
	if !strings.Contains(msg, why) {
		e.t.Errorf("DELETE %s: %q doesn't say %q", path, msg, why)
	}
}

func (e *env) count(q string) (n int) {
	e.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(e.root, "studio.db"))
	if err == nil {
		defer db.Close()
		err = db.QueryRow(q).Scan(&n)
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return
}

func TestDeleteTakes(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	first := e.takes(s.shot.ID)[0]
	file := e.path(first.Media)
	do[any](e, "DELETE", "/takes/nope", nil, 404)

	later := M{"run_after": time.Now().Add(time.Hour)}
	jobs := do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", later, 201)
	second := e.takes(s.shot.ID)[0]
	e.refused("/takes/"+second.ID, "jobs that aren't finished")
	do[domain.Job](e, "POST", "/jobs/"+jobs[0].ID+"/cancel", nil, 200)
	do[any](e, "DELETE", "/takes/"+second.ID, nil, 204)
	do[any](e, "GET", "/jobs/"+jobs[0].ID, nil, 404)

	e.approve(first.ID)
	e.refused("/takes/"+first.ID, "approved take")
	third := e.take(s.shot.ID, pngFile(t))
	e.approve(third.ID)
	do[any](e, "DELETE", "/takes/"+first.ID, nil, 204)
	if tk := e.takes(s.shot.ID); len(tk) != 1 || tk[0].ID != third.ID || e.shot(s.shot.ID).Status != domain.ShotApproved {
		t.Fatalf("takes: %+v", tk)
	}
	eventually(t, "the video is in the trash", func() bool { return e.trashed(file) })
	res, _ := http.Get(e.url + first.Media.URL)
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Errorf("the deleted video answers %d", res.StatusCode)
	}
	if js := do[[]domain.Job](e, "GET", "/jobs?shot_id="+s.shot.ID, nil, 200); len(js) != 0 {
		t.Errorf("jobs of deleted takes: %+v", js)
	}

	// Without takes there is nothing to decide on, so the shot is a draft again.
	other := e.newShot(s.scene.ID, "Other")
	do[any](e, "DELETE", "/takes/"+e.take(other.ID, pngFile(t)).ID, nil, 204)
	if st := e.shot(other.ID).Status; st != domain.ShotDraft {
		t.Errorf("a shot without takes is %s", st)
	}
}

func TestDeleteItems(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	id := s.character.ID
	x := e.upload(id, pngFile(t)) // version 2
	file := e.path(&x.Latest.Files[0])
	do[any](e, "POST", "/items/"+id+"/approve", nil, 200)
	do[any](e, "PATCH", "/items/"+id, M{"note": "same picture"}, 200) // version 3 shares the file
	e.refused("/items/"+id, "The line")
	do[any](e, "PATCH", "/shots/"+s.shot.ID, M{"spec": M{"action": "x", "duration_s": 5}, "item_ids": []string{}}, 200)

	coat := do[domain.LibraryItem](e, "POST", "/projects/"+s.project.ID+"/items", M{"kind": "outfit", "name": "Coat", "parent_id": id, "description": "red"}, 201)
	e.refused("/items/"+id, "Coat")
	j := do[domain.Job](e, "POST", "/items/"+coat.ID+"/generate", M{"role": "front", "run_after": time.Now().Add(time.Hour)}, 201)
	e.refused("/items/"+coat.ID, "jobs that aren't finished")
	do[any](e, "PATCH", "/jobs/"+j.ID, M{"run_after": nil}, 200)
	eventually(t, "the picture is made", func() bool { return do[domain.Job](e, "GET", "/jobs/"+j.ID, nil, 200).Status == domain.JobSucceeded })
	made := do[domain.LibraryItem](e, "GET", "/items/"+coat.ID, nil, 200).Latest.Files[0]
	coatFile := e.path(&made)
	do[any](e, "DELETE", "/items/"+coat.ID, nil, 204)
	do[any](e, "GET", "/jobs/"+j.ID, nil, 404)
	eventually(t, "the coat's picture is in the trash", func() bool { return e.trashed(coatFile) })

	// Dropping the file from one version leaves it for the others.
	do[any](e, "DELETE", "/items/"+id+"/files/"+x.Latest.Files[0].ID, nil, 200)
	if _, err := os.Stat(file); err != nil {
		t.Fatal("a file that version 2 uses is gone")
	}
	do[any](e, "DELETE", "/items/"+id, nil, 204)
	do[any](e, "GET", "/items/"+id, nil, 404)
	eventually(t, "the picture is in the trash", func() bool { return e.trashed(file) })
	if n := e.count(`SELECT (SELECT COUNT(*) FROM items) + (SELECT COUNT(*) FROM versions) + (SELECT COUNT(*) FROM version_files) + (SELECT COUNT(*) FROM files)`); n != 0 {
		t.Errorf("%d rows stay behind", n)
	}
}

func TestDeleteShotsScenesAndEpisodes(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	ep := s.scene.EpisodeID
	later := M{"brief": "More.", "run_after": time.Now().Add(time.Hour)}
	w := do[domain.Job](e, "POST", "/scenes/"+s.scene.ID+"/write", later, 201)
	e.refused("/scenes/"+s.scene.ID, "writer")
	e.refused("/episodes/"+ep, "writer")
	do[any](e, "POST", "/jobs/"+w.ID+"/cancel", nil, 200)
	jobs := do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", later, 201)
	for _, p := range []string{"/shots/" + s.shot.ID, "/scenes/" + s.scene.ID, "/episodes/" + ep} {
		e.refused(p, "aren't finished")
	}
	do[any](e, "PATCH", "/jobs/"+jobs[0].ID, M{"run_after": nil}, 200)
	for _, j := range jobs[1:] {
		do[any](e, "PATCH", "/jobs/"+j.ID, M{"run_after": nil}, 200)
	}
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	k := e.takes(s.shot.ID)[0]
	e.approve(k.ID)

	// Deleting one shot leaves its neighbours alone.
	extra := e.newShot(s.scene.ID, "Extra")
	extraFile := e.path(e.take(extra.ID, pngFile(t)).Media)
	do[any](e, "DELETE", "/shots/"+extra.ID, nil, 204)
	do[any](e, "GET", "/shots/"+extra.ID, nil, 404)
	eventually(t, "its take is in the trash", func() bool { return e.trashed(extraFile) })
	if sh := do[[]domain.Shot](e, "GET", "/scenes/"+s.scene.ID+"/shots", nil, 200); len(sh) != 1 || sh[0].TakeCount != 1 {
		t.Fatalf("shots: %+v", sh)
	}
	if n := len(do[[]domain.Job](e, "GET", "/jobs?shot_id="+s.shot.ID, nil, 200)); n != 7 {
		t.Fatalf("the other shot has %d jobs", n)
	}

	spare := do[domain.Scene](e, "POST", "/episodes/"+ep+"/scenes", M{"title": "Spare"}, 201)
	spareShot := e.newShot(spare.ID, "Spare shot")
	do[any](e, "DELETE", "/scenes/"+spare.ID, nil, 204)
	do[any](e, "GET", "/shots/"+spareShot.ID, nil, 404)
	do[any](e, "DELETE", "/scenes/"+spare.ID, nil, 404)

	file := e.path(k.Media)
	do[any](e, "DELETE", "/episodes/"+ep, nil, 204)
	eventually(t, "the take is in the trash", func() bool { return e.trashed(file) })
	if n := e.count(`SELECT (SELECT COUNT(*) FROM episodes) + (SELECT COUNT(*) FROM scenes) + (SELECT COUNT(*) FROM shots) + (SELECT COUNT(*) FROM shot_refs) + (SELECT COUNT(*) FROM takes) + (SELECT COUNT(*) FROM jobs) + (SELECT COUNT(*) FROM job_deps) + (SELECT COUNT(*) FROM files)`); n != 0 {
		t.Errorf("%d rows stay behind", n)
	}
	do[domain.LibraryItem](e, "GET", "/items/"+s.character.ID, nil, 200) // the library isn't part of the episode
}

func TestDeleteAnEpisodeWithAnExport(t *testing.T) {
	red := colour(t, "red", "320x192", 24, 1, 0.5)
	e := start(t, t.TempDir())
	s := e.story()
	e.approve(e.take(s.shot.ID, red).ID)
	do[domain.Export](e, "POST", "/episodes/"+s.scene.EpisodeID+"/exports", M{}, 201)
	x := e.finished(s.scene.EpisodeID)
	file := e.path(x.Media)
	do[any](e, "DELETE", "/shots/"+s.shot.ID, nil, 204) // the finished video doesn't need its shots
	if y := e.exports(s.scene.EpisodeID)[0]; y.Status != domain.ExportDone || !y.Outdated || y.Shots[0].Title != "The line" {
		t.Fatalf("export: %+v", y)
	}
	do[any](e, "DELETE", "/episodes/"+s.scene.EpisodeID, nil, 204)
	eventually(t, "the export is in the trash", func() bool { return e.trashed(file) })
	do[any](e, "GET", "/jobs/"+x.JobID, nil, 404)
}

func TestDeleteAProject(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	e.upload(s.character.ID, pngFile(t))
	do[any](e, "POST", "/projects/"+s.project.ID+"/items", M{"kind": "outfit", "name": "Coat", "parent_id": s.character.ID}, 201)
	do[any](e, "PUT", "/projects/"+s.project.ID+"/agents/writer", M{"model_id": nil, "instructions": "Short."}, 200)
	other := do[domain.Project](e, "POST", "/projects", M{"name": "Other"}, 201)
	do[any](e, "POST", "/projects/"+other.ID+"/episodes", M{"title": "Stays"}, 201)
	path := "/projects/" + s.project.ID
	do[any](e, "DELETE", path, nil, 400)
	do[any](e, "DELETE", path+"?confirm=other", nil, 400)
	jobs := do[[]domain.Job](e, "POST", "/shots/"+s.shot.ID+"/run", M{"run_after": time.Now().Add(time.Hour)}, 201)
	e.refused(path+"?confirm=the-watch-shop", "jobs that aren't finished")
	do[any](e, "POST", "/jobs/"+jobs[0].ID+"/cancel", nil, 200)
	do[any](e, "DELETE", path+"?confirm=the-watch-shop", nil, 204)
	do[any](e, "GET", path, nil, 404)
	folder := filepath.Join(e.root, "projects", "the-watch-shop")
	eventually(t, "the folder is in the trash", func() bool { return e.trashed(folder) })
	if n := e.count(`SELECT (SELECT COUNT(*) FROM items) + (SELECT COUNT(*) FROM shots) + (SELECT COUNT(*) FROM jobs) + (SELECT COUNT(*) FROM files) + (SELECT COUNT(*) FROM overrides)`); n != 0 {
		t.Errorf("%d rows stay behind", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM episodes`); n != 1 {
		t.Errorf("the other project has %d episodes", n)
	}
	// The project.json that was still due must not bring the folder back.
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(folder); err == nil {
		t.Error("the folder came back")
	}
	if p := do[domain.Project](e, "POST", "/projects", M{"name": "The Watch Shop"}, 201); p.Slug != "the-watch-shop" {
		t.Errorf("slug %q", p.Slug)
	}
}
