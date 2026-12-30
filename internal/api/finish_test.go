package api

import (
	"slices"
	"testing"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
)

func (e *env) finish(id string) domain.Finish {
	x := do[struct{ Finish *domain.Finish }](e, "GET", "/episodes/"+id+"/finish", nil, 200)
	if x.Finish == nil {
		return domain.Finish{}
	}
	return *x.Finish
}

func (e *env) untilDone(id string) domain.Finish {
	e.t.Helper()
	end := time.Now().Add(90 * time.Second)
	for time.Now().Before(end) {
		if f := e.finish(id); f.Status != domain.FinishWorking {
			// The practice story has no recorded voice, so nobody knows when to show its captions.
			f.Open = slices.DeleteFunc(f.Open, func(n domain.FinishNote) bool { return n.Shot == "The film" })
			return f
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatalf("still at %q", e.finish(id).Step)
	return domain.Finish{}
}

func TestAnEpisodeFinishesItself(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{"miss": "She takes the key", "odd_shot": "The stairs"})
	s := e.story()
	ep := s.scene.EpisodeID
	add := func(title, action string) domain.Shot {
		return do[domain.Shot](e, "POST", "/scenes/"+s.scene.ID+"/shots", M{"title": title, "item_ids": []string{s.character.ID}, "spec": M{"action": action, "framing": "Medium shot in the dark hall", "duration_s": 5}}, 201)
	}
	key, stairs := add("The key", "She takes the key"), add("The stairs", "She goes up the stairs")
	do[any](e, "POST", "/episodes/"+ep+"/finish", M{}, 201)
	do[any](e, "POST", "/episodes/"+ep+"/finish", M{}, 409)
	f := e.untilDone(ep)
	if f.Status != domain.FinishDone || len(f.Open) != 0 || f.ExportID == "" {
		t.Fatalf("%+v", f)
	}
	for _, x := range []domain.Shot{key, stairs} {
		if !slices.ContainsFunc(f.Fixed, func(n domain.FinishNote) bool { return n.ShotID == x.ID }) {
			t.Errorf("nothing was fixed in %q: %+v", x.Title, f.Fixed)
		}
		now := e.shot(x.ID)
		if now.Status != domain.ShotApproved {
			t.Errorf("%q is %s", x.Title, now.Status)
		}
		// The mistake has to show in a draft, so that only one final is made.
		finals, drafts := 0, 0
		for _, k := range e.takes(x.ID) {
			if k.Quality == domain.QualityFinal {
				finals++
			}
			if k.Quality == domain.QualityDraft {
				drafts++
			}
		}
		if finals != 1 || drafts != 2 {
			t.Errorf("%q took %d drafts and %d finals", x.Title, drafts, finals)
		}
	}
	if p := do[struct{ Posting *domain.Posting }](e, "GET", "/episodes/"+ep+"/posting", nil, 200); p.Posting == nil {
		t.Error("there is no posting kit")
	}
	do[any](e, "POST", "/episodes/"+ep+"/finish/stop", nil, 409)

	// Another go changes nothing: everything is good already.
	do[any](e, "POST", "/episodes/"+ep+"/finish", M{}, 201)
	if f := e.untilDone(ep); f.Status != domain.FinishDone || len(f.Fixed) != 0 {
		t.Errorf("%+v", f)
	}
	if n := len(e.takes(key.ID)); n != 3 {
		t.Errorf("the key has %d takes", n)
	}
	do[any](e, "DELETE", "/episodes/"+ep, nil, 204)
}

func TestFinishingSaysWhatStaysWrong(t *testing.T) {
	e := start(t, t.TempDir())
	// The reviewer always counts two people, so no final ever passes.
	e.practice(M{"people": 2})
	s := e.story()
	do[any](e, "POST", "/episodes/"+s.scene.EpisodeID+"/finish", M{}, 201)
	f := e.untilDone(s.scene.EpisodeID)
	if f.Status != domain.FinishDone || len(f.Open) != 1 || f.Open[0].ShotID != s.shot.ID {
		t.Fatalf("%+v", f)
	}
	if n := len(e.takes(s.shot.ID)); n != 1+2*3 {
		t.Errorf("%d takes", n)
	}
}

func TestFinishingLeavesApprovedShotsAlone(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{"odd_shot": "The line"})
	s := e.story()
	do[any](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	mine := e.takes(s.shot.ID)[0].ID
	do[any](e, "POST", "/takes/"+mine+"/approve", nil, 200)
	do[any](e, "POST", "/scenes/"+s.scene.ID+"/shots", M{"title": "The stairs", "item_ids": []string{s.character.ID}, "spec": M{"action": "She goes up", "framing": "Medium shot", "duration_s": 5}}, 201)
	do[any](e, "POST", "/episodes/"+s.scene.EpisodeID+"/finish", M{}, 201)
	f := e.untilDone(s.scene.EpisodeID)
	if f.Status != domain.FinishDone || len(f.Open) != 1 || *e.shot(s.shot.ID).ApprovedTakeID != mine || len(e.takes(s.shot.ID)) != 1 {
		t.Fatalf("%+v", f)
	}
}
