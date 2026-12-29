package api

import (
	"net/http"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/pipeline"
	"github.com/piwi3910/video-framework/internal/store"
)

// episodeRoutes adds exports and everything that deletes.
func (a *server) episodeRoutes() {
	type R = *http.Request
	handle(a, "GET /api/episodes/{id}/exports", http.StatusOK, func(t *store.T, r R) ([]domain.Export, error) {
		if _, err := t.Episode(r.PathValue("id")); err != nil {
			return nil, err
		}
		return t.Exports(r.PathValue("id"))
	})
	handle(a, "POST /api/episodes/{id}/exports", http.StatusCreated, func(t *store.T, r R) (x domain.Export, err error) {
		var in struct {
			IncludeUnapproved bool `json:"include_unapproved"`
			pipeline.When
		}
		if err = body(r, &in); err != nil {
			return
		}
		return a.p.Export(t, r.PathValue("id"), in.IncludeUnapproved, in.When)
	})
	for path, del := range map[string]func(*store.T, string) error{
		"items": (*store.T).DeleteItem, "episodes": (*store.T).DeleteEpisode, "scenes": (*store.T).DeleteScene,
		"shots": (*store.T).DeleteShot, "takes": (*store.T).DeleteTake,
	} {
		handle(a, "DELETE /api/"+path+"/{id}", http.StatusNoContent, func(t *store.T, r R) (struct{}, error) { return none(del(t, r.PathValue("id"))) })
	}
	handle(a, "DELETE /api/projects/{id}", http.StatusNoContent, func(t *store.T, r R) (struct{}, error) {
		return none(t.DeleteProject(r.PathValue("id"), r.URL.Query().Get("confirm")))
	})
}
