package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/pipeline"
	"github.com/piwi3910/video-framework/internal/store"
)

var setFile = regexp.MustCompile(`^[0-9a-f]{64}\.(png|mp4)$`)

// setRoutes adds the 3D sets of places. Those that wait for the sets service can't hold a transaction.
func (a *server) setRoutes() {
	handle(a, "POST /api/items/{id}/set/build", http.StatusCreated, func(t *store.T, r *http.Request) (x domain.Job, err error) {
		var in struct {
			Note   string `json:"note"`
			Plates bool   `json:"plates"` // then make a picture for every camera, and approve the place
			pipeline.When
		}
		if err = body(r, &in); err != nil {
			return
		}
		return a.p.BuildSet(t, r.PathValue("id"), in.Note, in.Plates, in.When)
	})
	handle(a, "POST /api/items/{id}/set/plates", http.StatusCreated, func(t *store.T, r *http.Request) (x []domain.Job, err error) {
		var in struct {
			Cameras []string `json:"cameras"`
			Note    string   `json:"note"`
			pipeline.When
		}
		if err = body(r, &in); err != nil {
			return
		}
		return a.p.Plates(t, r.PathValue("id"), in.Cameras, in.Note, in.When)
	})
	handle(a, "POST /api/shots/{id}/views", http.StatusCreated, func(t *store.T, r *http.Request) (x domain.Job, err error) {
		var in struct{ pipeline.When }
		if err = body(r, &in); err != nil {
			return
		}
		return a.p.ChooseViews(t, r.PathValue("id"), in.When)
	})
	a.mu.HandleFunc("PUT /api/items/{id}/set", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Set json.RawMessage `json:"set"`
		}
		err := body(r, &in)
		if err == nil && in.Set == nil {
			err = domain.Bad("Send the set, or null to remove it.")
		}
		var x domain.LibraryItem
		if err == nil {
			x, err = a.p.SaveSet(r.Context(), r.PathValue("id"), in.Set)
		}
		reply(w, http.StatusOK, x, unavailable(err))
	})
	a.mu.HandleFunc("POST /api/items/{id}/set/preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			VersionID string `json:"version_id"`
			Camera    string `json:"camera"`
		}
		var f domain.AssetFile
		err := body(r, &in)
		if err == nil {
			f, err = a.p.PreviewSet(r.Context(), r.PathValue("id"), in.VersionID, in.Camera)
		}
		reply(w, http.StatusOK, f, unavailable(err))
	})
	a.mu.HandleFunc("POST /api/shots/{id}/staging/preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Staging domain.Staging `json:"staging"`
		}
		var f domain.AssetFile
		err := body(r, &in)
		if err == nil {
			f, err = a.p.PreviewShot(r.Context(), r.PathValue("id"), in.Staging)
		}
		reply(w, http.StatusOK, f, unavailable(err))
	})
	a.mu.HandleFunc("GET /api/projects/{id}/set-files/{name}", func(w http.ResponseWriter, r *http.Request) {
		var p domain.Project
		err := a.s.Do(r.Context(), func(t *store.T) (err error) { p, err = t.Project(r.PathValue("id")); return })
		if err == nil && !setFile.MatchString(r.PathValue("name")) {
			err = domain.ErrNotFound
		}
		if err != nil {
			reply(w, 0, nil, err)
			return
		}
		f := a.p.SetFile(p, r.PathValue("name"))
		w.Header().Set("Content-Type", f.Mime)
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeFile(w, r, a.s.Abs(f))
	})
}

// unavailable shows why the sets service didn't answer, instead of a general failure.
func unavailable(err error) error {
	var bad domain.BadInput
	var busy domain.Conflict
	if err == nil || errors.Is(err, domain.ErrNotFound) || errors.As(err, &bad) || errors.As(err, &busy) {
		return err
	}
	slog.Warn("sets service", "err", err)
	return domain.Busy("The set could not be rendered: %v", err)
}
