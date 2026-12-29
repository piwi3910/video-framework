package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/pipeline"
	"github.com/piwi3910/video-framework/internal/store"
)

func (a *server) chatRoutes() {
	type R = *http.Request
	handle(a, "GET /api/projects/{id}/chat/{agent}/{target}", http.StatusOK, func(t *store.T, r R) ([]domain.Message, error) {
		if _, err := t.Project(r.PathValue("id")); err != nil {
			return nil, err
		}
		ms, err := t.Thread(r.PathValue("agent"), r.PathValue("target"))
		if len(ms) > 0 && ms[0].ProjectID != r.PathValue("id") {
			return nil, domain.ErrNotFound
		}
		return ms, err
	})
	a.mu.HandleFunc("POST /api/projects/{id}/chat", a.say)
	handle(a, "POST /api/messages/{id}/apply", http.StatusOK, func(t *store.T, r R) (m domain.Message, err error) {
		var in struct {
			Quality string `json:"quality"`
		}
		if err = body(r, &in); err != nil {
			return
		}
		return a.p.ApplyMessage(t, r.PathValue("id"), in.Quality)
	})
	handle(a, "POST /api/episodes/{id}/run", http.StatusCreated, func(t *store.T, r R) ([]domain.Job, error) {
		var w pipeline.When
		if err := body(r, &w); err != nil {
			return nil, err
		}
		return a.p.RunEpisode(t, r.PathValue("id"), w)
	})
}

// say takes a comment as a form, because it can come with the picture the user drew on.
func (a *server) say(w http.ResponseWriter, r *http.Request) {
	files := []domain.AssetFile{}
	out, err := func() (out []domain.Message, err error) {
		r.Body = http.MaxBytesReader(w, r.Body, 40<<20)
		if err = r.ParseMultipartForm(16 << 20); err != nil {
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				return nil, err
			}
			return nil, domain.Bad("Send the comment as a form.")
		}
		defer r.MultipartForm.RemoveAll()
		m := domain.Message{ProjectID: r.PathValue("id"), Agent: r.FormValue("agent"), Target: r.FormValue("target"), TargetID: r.FormValue("target_id"), Text: r.FormValue("text")}
		if s := r.FormValue("marks"); s != "" {
			if err := json.Unmarshal([]byte(s), &m.Marks); err != nil || len(m.Marks) > 20 {
				return nil, domain.Bad("The marks can't be read.")
			}
		}
		var p domain.Project
		if err = a.s.Do(r.Context(), func(t *store.T) (err error) { p, err = t.Project(m.ProjectID); return }); err != nil {
			return
		}
		for name, to := range map[string]**domain.AssetFile{"picture": &m.Picture, "marked": &m.Marked} {
			f, _, err := r.FormFile(name)
			if errors.Is(err, http.ErrMissingFile) {
				continue
			}
			if err != nil {
				return nil, err
			}
			x, err := a.s.WriteFile(p, "chat", name, f)
			f.Close()
			if err != nil {
				return nil, err
			}
			files = append(files, x)
			if x.Mime != "image/png" && x.Mime != "image/jpeg" && x.Mime != "image/webp" {
				return nil, domain.Bad("Only pictures can be marked.")
			}
			*to = &x
		}
		err = a.s.Do(r.Context(), func(t *store.T) (err error) {
			for _, f := range files {
				if err = t.InsertFile(p.ID, f); err != nil {
					return
				}
			}
			out, err = a.p.Say(t, m)
			return
		})
		return
	}()
	if err != nil {
		for _, f := range files {
			a.s.RemoveFile(f)
		}
	}
	a.q.Wake()
	reply(w, http.StatusCreated, out, err)
}
