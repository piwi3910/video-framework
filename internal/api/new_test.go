package api

import (
	"image"
	_ "image/jpeg"
	"os"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/pipeline"
)

func (e *env) quiet(project string) bool {
	for _, j := range e.jobsOf("project_id=" + project + "&limit=100") {
		switch j.Status {
		case domain.JobFailed:
			e.t.Fatalf("%s: %s", j.Title, j.Error)
		case domain.JobSucceeded, domain.JobCancelled:
		default:
			return false
		}
	}
	return true
}

func TestAVoiceIsMadeFromItsDescription(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	p := do[domain.Project](e, "POST", "/projects", M{"name": "Voices"}, 201)
	v := do[domain.LibraryItem](e, "POST", "/projects/"+p.ID+"/items", M{"kind": "voice", "name": "Soren's voice", "rules": []string{"He is calm", "The sample says: old words"}}, 201)
	do[any](e, "POST", "/items/"+v.ID+"/generate", M{"role": "audio"}, 400) // nobody said how it sounds
	do[any](e, "PATCH", "/items/"+v.ID, M{"description": "a man of 35, low and dry"}, 200)
	do[any](e, "POST", "/items/"+v.ID+"/generate", M{"role": "audio", "prompt": "Come in. Sit down."}, 201)
	eventually(t, "the voice is made", func() bool { return e.quiet(p.ID) })
	v = do[domain.LibraryItem](e, "GET", "/items/"+v.ID, nil, 200)
	if len(v.Latest.Files) != 1 || v.Latest.Files[0].Role != "audio" {
		t.Fatalf("files: %+v", v.Latest.Files)
	}
	if got := strings.Join(v.Latest.Rules, "|"); got != "He is calm|The sample says: Come in. Sit down." {
		t.Fatal(got)
	}
	do[any](e, "POST", "/items/"+v.ID+"/generate", M{"role": "front"}, 400)
}

func TestASheetMakesTheMissingViewsInOrder(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	p := do[domain.Project](e, "POST", "/projects", M{"name": "Sheets"}, 201)
	i := do[domain.LibraryItem](e, "POST", "/projects/"+p.ID+"/items", M{"kind": "character", "name": "Wren", "description": "a woman"}, 201)
	jobs := do[[]domain.Job](e, "POST", "/items/"+i.ID+"/sheet", M{}, 201)
	if len(jobs) != 3 || len(jobs[1].DependsOn) != 1 || jobs[1].DependsOn[0] != jobs[0].ID {
		t.Fatalf("%+v", jobs)
	}
	eventually(t, "the sheet is made", func() bool { return e.quiet(p.ID) })
	roles := ""
	for _, f := range do[domain.LibraryItem](e, "GET", "/items/"+i.ID, nil, 200).Latest.Files {
		roles += f.Role + " "
	}
	if roles != "front side back " {
		t.Fatal(roles)
	}
	do[any](e, "POST", "/items/"+i.ID+"/sheet", M{}, 400) // nothing is missing
}

func TestThePostingKit(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	ep := s.scene.EpisodeID
	type state struct {
		Posting *domain.Posting
		Job     *domain.Job
	}
	do[any](e, "POST", "/episodes/"+ep+"/posting", M{}, 409) // no picture yet
	e.take(s.shot.ID, clip(t, "v.mp4", "-f", "lavfi", "-i", "testsrc=s=320x576:r=24:d=3", "-pix_fmt", "yuv420p"))
	make := func() domain.Posting {
		do[any](e, "POST", "/episodes/"+ep+"/posting", M{}, 201)
		var x state
		eventually(t, "the kit is made", func() bool {
			x = do[state](e, "GET", "/episodes/"+ep+"/posting", nil, 200)
			if x.Job.Status == domain.JobFailed {
				t.Fatal(x.Job.Error)
			}
			return x.Job.Status == domain.JobSucceeded
		})
		return *x.Posting
	}
	k := make()
	if len(k.Titles) != 3 || k.Hashtags[0] != "#shortdrama" || k.Hashtags[2] != "#brothers" || k.Cover == nil || k.Titled == nil {
		t.Fatalf("%+v", k)
	}
	for _, f := range []*domain.AssetFile{k.Cover, k.Titled} {
		r, err := os.Open(e.path(f))
		if err != nil {
			t.Fatal(err)
		}
		c, _, err := image.DecodeConfig(r)
		r.Close()
		if err != nil || c.Width*c.Height < 1080*1080 {
			t.Fatalf("cover %+v %v", c, err)
		}
	}
	if k.Cover.SHA256 == k.Titled.SHA256 {
		t.Fatal("the words are missing on the cover")
	}
	old := e.path(k.Cover)
	make()
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the old cover must go to the trash")
	}
	do[any](e, "DELETE", "/shots/"+s.shot.ID, nil, 204)
	do[any](e, "DELETE", "/episodes/"+ep, nil, 204)
}

func TestMovesAndBackupAnswer(t *testing.T) {
	e := start(t, t.TempDir())
	if m := do[[]pipeline.Move](e, "GET", "/moves", nil, 200); len(m) < 20 {
		t.Fatal(len(m))
	}
	if b := do[domain.Backup](e, "GET", "/backup", nil, 200); b.On {
		t.Fatal("no folder, no backup")
	}
	do[any](e, "POST", "/backup", M{}, 409)
	do[any](e, "GET", "/backup/db", nil, 404)
}

func TestSeveralTakesToChooseFrom(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{"fail_first_take": true})
	s := e.story()
	do[any](e, "POST", "/shots/"+s.shot.ID+"/run", M{"takes": 5}, 400)
	do[any](e, "POST", "/shots/"+s.shot.ID+"/run", M{"takes": 3}, 201)
	seen := false
	eventually(t, "all takes are made", func() bool {
		done := 0
		st := e.shot(s.shot.ID).Status // before the takes: another one can end between the two requests
		ks := e.takes(s.shot.ID)
		for _, k := range ks {
			if k.Status == domain.TakePassed || k.Status == domain.TakeRejected {
				done++
			}
		}
		if done > 0 && done < 3 && st == domain.ShotWorking {
			seen = true
		}
		if done < 3 && st == domain.ShotNeedsYou {
			t.Fatalf("the shot must not come back with %d of 3 takes", done)
		}
		return done == 3 && st == domain.ShotNeedsYou
	})
	_ = seen
	ks := e.takes(s.shot.ID)
	if len(ks) != 3 || ks[0].Seed == ks[1].Seed || ks[1].Seed == ks[2].Seed {
		t.Fatalf("%d takes", len(ks))
	}
	e.approve(ks[1].ID)
}
