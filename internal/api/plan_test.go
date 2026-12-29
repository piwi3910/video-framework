package api

import (
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestAnIdeaBecomesScenesAndLibraryDrafts(t *testing.T) {
	e := start(t, t.TempDir())
	p := do[domain.Project](e, "POST", "/projects", M{"name": "Ideas"}, 201)
	ep := do[domain.Episode](e, "POST", "/projects/"+p.ID+"/episodes", M{"title": "One"}, 201)
	do[any](e, "POST", "/episodes/"+ep.ID+"/plan", M{"idea": " "}, 400)
	do[any](e, "POST", "/episodes/"+ep.ID+"/plan", M{"idea": "A coat comes back", "seconds": 600}, 400)
	do[domain.Job](e, "POST", "/episodes/"+ep.ID+"/plan", M{"idea": "A coat comes back", "seconds": 40}, 201)
	scenes := func() []domain.Scene {
		return do[[]domain.Scene](e, "GET", "/episodes/"+ep.ID+"/scenes", nil, 200)
	}
	eventually(t, "the scenes are there", func() bool { return len(scenes()) == 2 })
	ss := scenes()
	if !strings.Contains(ss[0].Description, "Place: Attic room") || !strings.Contains(ss[0].Description, "opens with") || !strings.Contains(ss[1].Description, "ends with") {
		t.Errorf("scenes: %+v", ss)
	}
	kinds, mara := map[string]domain.LibraryItem{}, ""
	for _, i := range do[[]domain.LibraryItem](e, "GET", "/projects/"+p.ID+"/items", nil, 200) {
		kinds[i.Kind] = i
		if i.Kind == domain.KindCharacter {
			mara = i.ID
		}
	}
	for _, k := range []string{domain.KindOutfit, domain.KindVoice} {
		if i := kinds[k]; i.ParentID == nil || *i.ParentID != mara || i.Approved != nil {
			t.Errorf("%s: %+v", k, i)
		}
	}
	eventually(t, "the place has a picture", func() bool {
		return len(do[domain.LibraryItem](e, "GET", "/items/"+kinds[domain.KindPlace].ID, nil, 200).Latest.Files) == 1
	})
	do[any](e, "POST", "/episodes/"+ep.ID+"/plan", M{"idea": "Again"}, 409)
}
