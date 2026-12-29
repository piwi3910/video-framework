package api

import (
	"net/http"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/pipeline"
	"github.com/piwi3910/video-framework/internal/store"
)

func (a *server) musicRoutes() {
	type R = *http.Request
	handle(a, "GET /api/episodes/{id}/music", http.StatusOK, func(t *store.T, r R) ([]domain.Music, error) {
		if _, err := t.Episode(r.PathValue("id")); err != nil {
			return nil, err
		}
		return t.MusicOf(r.PathValue("id"))
	})
	handle(a, "POST /api/episodes/{id}/music", http.StatusCreated, func(t *store.T, r R) (m domain.Music, err error) {
		var in struct {
			Brief   string  `json:"brief"`
			Seconds float64 `json:"seconds"`
			pipeline.When
		}
		if err = body(r, &in); err != nil {
			return
		}
		return a.p.Compose(t, r.PathValue("id"), in.Brief, in.Seconds, in.When)
	})
	type posting struct {
		Posting *domain.Posting `json:"posting"`
		Job     *domain.Job     `json:"job"` // the newest one
	}
	handle(a, "GET /api/episodes/{id}/posting", http.StatusOK, func(t *store.T, r R) (x posting, err error) {
		if _, err = t.Episode(r.PathValue("id")); err != nil {
			return
		}
		if x.Posting, err = t.Posting(r.PathValue("id")); err != nil {
			return
		}
		x.Job, err = t.PostingJob(r.PathValue("id"))
		return
	})
	handle(a, "POST /api/episodes/{id}/posting", http.StatusCreated, func(t *store.T, r R) (domain.Job, error) {
		var w pipeline.When
		if err := body(r, &w); err != nil {
			return domain.Job{}, err
		}
		return a.p.Posting(t, r.PathValue("id"), w)
	})
	handle(a, "POST /api/music/{id}/choose", http.StatusOK, func(t *store.T, r R) (domain.Music, error) { return t.ChooseMusic(r.PathValue("id")) })
	handle(a, "DELETE /api/music/{id}", http.StatusNoContent, func(t *store.T, r R) (struct{}, error) { return none(t.DeleteMusic(r.PathValue("id"))) })
}
