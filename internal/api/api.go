// Package api is the HTTP layer. docs/API.md describes it.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/pipeline"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

const (
	maxBody   = 2 << 20
	maxUpload = 200 << 20
)

type server struct {
	s  *store.Store
	q  *queue.Queue
	p  *pipeline.Pipeline
	mu *http.ServeMux
}

// handle runs f in one transaction and sends its result.
func handle[X any](a *server, pattern string, status int, f func(*store.T, *http.Request) (X, error)) {
	a.mu.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var out X
		err := a.s.Do(r.Context(), func(t *store.T) (err error) { out, err = f(t, r); return })
		a.q.Wake()
		reply(w, status, out, err)
	})
}

func reply(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		var bad domain.BadInput
		var busy domain.Conflict
		var big *http.MaxBytesError
		code, msg := "internal", "Something went wrong on the server. Its log has the details."
		status = http.StatusInternalServerError
		switch {
		case errors.Is(err, domain.ErrNotFound):
			status, code, msg = http.StatusNotFound, "not_found", "That doesn't exist, or no longer does."
		case errors.As(err, &bad):
			status, code, msg = http.StatusBadRequest, "bad_input", bad.Msg
		case errors.As(err, &busy):
			status, code, msg = http.StatusConflict, "conflict", busy.Msg
		case errors.As(err, &big):
			status, code, msg = http.StatusRequestEntityTooLarge, "too_large", "That file is too large. The limit is 200 MB."
		default:
			slog.Error("request failed", "err", err)
		}
		v = map[string]any{"error": map[string]string{"code": code, "message": msg}}
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// body reads JSON onto v, so a PATCH keeps the fields that weren't sent.
func body(r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBody))
	if err := d.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return domain.Bad("The request isn't valid JSON: %v", err)
	}
	return nil
}

func none(err error) (struct{}, error) { return struct{}{}, err }

func New(s *store.Store, q *queue.Queue, p *pipeline.Pipeline, web fs.FS) http.Handler {
	a := &server{s, q, p, http.NewServeMux()}
	const ok, made, gone = http.StatusOK, http.StatusCreated, http.StatusNoContent
	type R = *http.Request
	id := func(r R) string { return r.PathValue("id") }

	handle(a, "GET /api/projects", ok, func(t *store.T, r R) ([]domain.Project, error) { return t.Projects() })
	handle(a, "POST /api/projects", made, func(t *store.T, r R) (x domain.Project, err error) {
		if err = body(r, &x); err != nil {
			return
		}
		return t.CreateProject(x)
	})
	handle(a, "GET /api/projects/{id}", ok, func(t *store.T, r R) (domain.Project, error) { return t.Project(id(r)) })
	handle(a, "PATCH /api/projects/{id}", ok, func(t *store.T, r R) (x domain.Project, err error) {
		if x, err = t.Project(id(r)); err != nil {
			return
		}
		if err = body(r, &x); err != nil {
			return
		}
		x.ID = id(r)
		return t.UpdateProject(x)
	})

	handle(a, "GET /api/projects/{id}/items", ok, func(t *store.T, r R) ([]domain.LibraryItem, error) {
		return t.Items(id(r), r.URL.Query().Get("kind"))
	})
	handle(a, "POST /api/projects/{id}/items", made, func(t *store.T, r R) (x domain.LibraryItem, err error) {
		var in struct {
			Kind        string   `json:"kind"`
			Name        string   `json:"name"`
			ParentID    *string  `json:"parent_id"`
			Description string   `json:"description"`
			Rules       []string `json:"rules"`
		}
		if err = body(r, &in); err != nil {
			return
		}
		return t.CreateItem(id(r), in.Kind, in.Name, in.ParentID, in.Description, in.Rules)
	})
	handle(a, "GET /api/items/{id}", ok, func(t *store.T, r R) (domain.LibraryItem, error) { return t.Item(id(r)) })
	handle(a, "PATCH /api/items/{id}", ok, func(t *store.T, r R) (x domain.LibraryItem, err error) {
		var in store.ItemPatch
		if err = body(r, &in); err != nil {
			return
		}
		return t.UpdateItem(id(r), in)
	})
	handle(a, "GET /api/items/{id}/versions", ok, func(t *store.T, r R) ([]domain.ItemVersion, error) {
		if _, err := t.Item(id(r)); err != nil {
			return nil, err
		}
		return t.Versions(id(r))
	})
	a.mu.HandleFunc("POST /api/items/{id}/files", a.upload)
	handle(a, "DELETE /api/items/{id}/files/{file}", ok, func(t *store.T, r R) (domain.LibraryItem, error) {
		return t.DetachFile(id(r), r.PathValue("file"))
	})
	handle(a, "POST /api/items/{id}/approve", ok, func(t *store.T, r R) (domain.LibraryItem, error) { return t.ApproveItem(id(r)) })
	handle(a, "POST /api/items/{id}/generate", made, func(t *store.T, r R) (x domain.Job, err error) {
		var in struct {
			Role   string `json:"role"`
			Prompt string `json:"prompt"`
			pipeline.When
		}
		if err = body(r, &in); err != nil {
			return
		}
		return p.Generate(t, id(r), in.Role, in.Prompt, in.When)
	})

	handle(a, "POST /api/items/{id}/files/{file}/edit", made, func(t *store.T, r R) (x domain.Job, err error) {
		var in struct {
			Note  string        `json:"note"`
			Marks []domain.Mark `json:"marks"`
			pipeline.When
		}
		if err = body(r, &in); err != nil {
			return
		}
		return p.EditPicture(t, id(r), r.PathValue("file"), in.Note, in.Marks, in.When)
	})

	handle(a, "GET /api/moves", ok, func(t *store.T, r R) ([]pipeline.Move, error) { return pipeline.Moves, nil })
	handle(a, "POST /api/items/{id}/sheet", made, func(t *store.T, r R) ([]domain.Job, error) {
		var w pipeline.When
		if err := body(r, &w); err != nil {
			return nil, err
		}
		return p.Sheet(t, id(r), w)
	})

	handle(a, "GET /api/projects/{id}/episodes", ok, func(t *store.T, r R) ([]domain.Episode, error) { return t.Episodes(id(r)) })
	handle(a, "POST /api/projects/{id}/episodes", made, func(t *store.T, r R) (x domain.Episode, err error) {
		if err = body(r, &x); err != nil {
			return
		}
		x.ID, x.ProjectID = "", id(r)
		return t.SaveEpisode(x)
	})
	handle(a, "GET /api/episodes/{id}", ok, func(t *store.T, r R) (domain.Episode, error) { return t.Episode(id(r)) })
	handle(a, "PATCH /api/episodes/{id}", ok, func(t *store.T, r R) (x domain.Episode, err error) {
		old, err := t.Episode(id(r))
		if err != nil {
			return
		}
		x = old
		if err = body(r, &x); err != nil {
			return
		}
		x.ID, x.ProjectID, x.Number = old.ID, old.ProjectID, old.Number
		return t.SaveEpisode(x)
	})
	handle(a, "GET /api/episodes/{id}/scenes", ok, func(t *store.T, r R) ([]domain.Scene, error) { return t.Scenes(id(r)) })
	handle(a, "POST /api/episodes/{id}/scenes", made, func(t *store.T, r R) (x domain.Scene, err error) {
		if err = body(r, &x); err != nil {
			return
		}
		x.ID, x.EpisodeID = "", id(r)
		return t.SaveScene(x)
	})
	handle(a, "GET /api/scenes/{id}", ok, func(t *store.T, r R) (domain.Scene, error) { return t.Scene(id(r)) })
	handle(a, "PATCH /api/scenes/{id}", ok, func(t *store.T, r R) (x domain.Scene, err error) {
		old, err := t.Scene(id(r))
		if err != nil {
			return
		}
		x = old
		if err = body(r, &x); err != nil {
			return
		}
		x.ID, x.EpisodeID, x.Number = old.ID, old.EpisodeID, old.Number
		return t.SaveScene(x)
	})
	handle(a, "POST /api/episodes/{id}/plan", made, func(t *store.T, r R) (x domain.Job, err error) {
		var in struct {
			Idea    string  `json:"idea"`
			Seconds float64 `json:"seconds"`
			pipeline.When
		}
		if err = body(r, &in); err != nil {
			return
		}
		return p.Plan(t, id(r), in.Idea, in.Seconds, in.When)
	})
	handle(a, "POST /api/scenes/{id}/write", made, func(t *store.T, r R) (x domain.Job, err error) {
		var in struct {
			Brief string `json:"brief"`
			Shots int    `json:"shots"`
			pipeline.When
		}
		if err = body(r, &in); err != nil {
			return
		}
		return p.Write(t, id(r), in.Brief, in.Shots, in.When)
	})
	handle(a, "GET /api/scenes/{id}/shots", ok, func(t *store.T, r R) ([]domain.Shot, error) { return t.Shots(id(r)) })
	handle(a, "POST /api/scenes/{id}/shots", made, func(t *store.T, r R) (x domain.Shot, err error) {
		var in struct {
			Title   string          `json:"title"`
			Spec    domain.ShotSpec `json:"spec"`
			ItemIDs []string        `json:"item_ids"`
		}
		if err = body(r, &in); err != nil {
			return
		}
		return t.CreateShot(id(r), in.Title, in.Spec, in.ItemIDs)
	})
	handle(a, "POST /api/scenes/{id}/run", made, func(t *store.T, r R) ([]domain.Job, error) {
		var w pipeline.When
		if err := body(r, &w); err != nil {
			return nil, err
		}
		shots, err := t.Shots(id(r))
		if err != nil {
			return nil, err
		}
		out := []domain.Job{}
		for _, s := range shots {
			if s.Status != domain.ShotDraft && s.Status != domain.ShotNeedsYou {
				continue
			}
			js, err := p.RunShot(t, s.ID, w)
			if err != nil {
				return nil, err
			}
			out = append(out, js...)
		}
		if len(out) == 0 {
			return nil, domain.Busy("No shot in this scene is waiting to run.")
		}
		return out, nil
	})

	handle(a, "GET /api/shots/{id}", ok, func(t *store.T, r R) (domain.Shot, error) { return t.Shot(id(r)) })
	handle(a, "PATCH /api/shots/{id}", ok, func(t *store.T, r R) (x domain.Shot, err error) {
		var in store.ShotPatch
		if err = body(r, &in); err != nil {
			return
		}
		return t.UpdateShot(id(r), in)
	})
	handle(a, "POST /api/shots/{id}/update-refs", ok, func(t *store.T, r R) (x domain.Shot, err error) {
		if x, err = t.Shot(id(r)); err != nil {
			return
		}
		ids := []string{}
		for _, f := range x.Refs {
			ids = append(ids, f.ItemID)
		}
		return t.UpdateShot(x.ID, store.ShotPatch{ItemIDs: &ids, Newest: true})
	})
	handle(a, "POST /api/shots/{id}/run", made, func(t *store.T, r R) ([]domain.Job, error) {
		var w pipeline.When
		if err := body(r, &w); err != nil {
			return nil, err
		}
		return p.RunShot(t, id(r), w)
	})
	handle(a, "POST /api/shots/{id}/like", made, func(t *store.T, r R) ([]domain.Job, error) {
		var in struct {
			TakeID  string `json:"take_id"`
			ModelID string `json:"model_id"`
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return p.Like(t, id(r), in.TakeID, in.ModelID)
	})
	handle(a, "GET /api/shots/{id}/takes", ok, func(t *store.T, r R) ([]domain.Take, error) { return t.Takes(id(r)) })
	handle(a, "POST /api/takes/{id}/approve", ok, func(t *store.T, r R) (domain.Shot, error) { return p.Approve(t, id(r)) })
	handle(a, "POST /api/takes/{id}/sound", made, func(t *store.T, r R) (domain.Job, error) { return p.NewSound(t, id(r)) })
	handle(a, "POST /api/takes/{id}/watch", made, func(t *store.T, r R) (domain.Job, error) { return p.CheckAgain(t, id(r)) })
	handle(a, "GET /api/episodes/{id}/finish", ok, func(t *store.T, r R) (x struct {
		Finish *domain.Finish `json:"finish"`
	}, err error) {
		if _, err = t.Episode(id(r)); err != nil {
			return
		}
		var f domain.Finish
		found, err := t.Finish(id(r), &f)
		if found {
			x.Finish = &f
		}
		return x, err
	})
	handle(a, "POST /api/episodes/{id}/finish", made, func(t *store.T, r R) (domain.Finish, error) {
		var in struct {
			Replace bool `json:"replace_approved"`
		}
		if err := body(r, &in); err != nil {
			return domain.Finish{}, err
		}
		return p.Finish(t, id(r), in.Replace)
	})
	handle(a, "POST /api/episodes/{id}/finish/stop", ok, func(t *store.T, r R) (domain.Finish, error) { return p.StopFinish(t, id(r)) })
	handle(a, "POST /api/episodes/{id}/continuity", made, func(t *store.T, r R) (domain.Job, error) {
		var in struct {
			Takes []string `json:"takes"`
		}
		if err := body(r, &in); err != nil {
			return domain.Job{}, err
		}
		return p.Continuity(t, id(r), in.Takes, pipeline.When{})
	})
	handle(a, "POST /api/takes/{id}/reject", made, func(t *store.T, r R) ([]domain.Job, error) {
		var in struct {
			Reason string `json:"reason"`
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return p.Reject(t, id(r), in.Reason)
	})

	handle(a, "GET /api/jobs", ok, func(t *store.T, r R) ([]domain.Job, error) {
		v := r.URL.Query()
		n, _ := strconv.Atoi(v.Get("limit"))
		return t.Jobs(store.JobFilter{ProjectID: v.Get("project_id"), ShotID: v.Get("shot_id"), ItemID: v.Get("item_id"), Status: v.Get("status"), Limit: n})
	})
	handle(a, "GET /api/jobs/{id}", ok, func(t *store.T, r R) (domain.Job, error) { return t.Job(id(r)) })
	handle(a, "PATCH /api/jobs/{id}", ok, func(t *store.T, r R) (x domain.Job, err error) {
		var in store.JobPatch
		if err = body(r, &in); err != nil {
			return
		}
		return t.PatchJob(id(r), in)
	})
	handle(a, "POST /api/jobs/{id}/pause", ok, func(t *store.T, r R) (domain.Job, error) { return t.PauseJob(id(r)) })
	handle(a, "POST /api/jobs/{id}/resume", ok, func(t *store.T, r R) (domain.Job, error) { return t.ResumeJob(id(r)) })
	handle(a, "POST /api/jobs/{id}/retry", ok, func(t *store.T, r R) (x domain.Job, err error) {
		if x, err = t.RetryJob(id(r)); err != nil {
			return
		}
		return x, p.Resumed(t, x)
	})
	a.mu.HandleFunc("POST /api/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		j, err := q.Cancel(r.Context(), id(r))
		reply(w, ok, j, err)
	})
	handle(a, "GET /api/queue", ok, func(t *store.T, r R) (domain.QueueState, error) { return t.QueueState() })
	for verb, paused := range map[string]bool{"pause": true, "resume": false} {
		handle(a, "POST /api/queue/"+verb, ok, func(t *store.T, r R) (x domain.QueueState, err error) {
			if err = t.SetQueuePaused(paused); err != nil {
				return
			}
			return t.QueueState()
		})
	}

	handle(a, "GET /api/pools", ok, func(t *store.T, r R) ([]domain.Pool, error) { return t.Pools() })
	handle(a, "POST /api/pools", made, func(t *store.T, r R) (x domain.Pool, err error) {
		if err = body(r, &x); err != nil {
			return
		}
		x.ID = ""
		return t.SavePool(x)
	})
	handle(a, "PATCH /api/pools/{id}", ok, func(t *store.T, r R) (x domain.Pool, err error) {
		if x, err = t.Pool(id(r)); err != nil {
			return
		}
		if err = body(r, &x); err != nil {
			return
		}
		x.ID = id(r)
		return t.SavePool(x)
	})
	handle(a, "DELETE /api/pools/{id}", gone, func(t *store.T, r R) (struct{}, error) { return none(t.DeletePool(id(r))) })

	saveModel := func(t *store.T, r R, m domain.Model, mid string) (domain.Model, error) {
		if err := body(r, &m); err != nil {
			return m, err
		}
		m.ID = mid
		if !adapter.Valid(m.Adapter) {
			return m, domain.Bad("The adapter must be openai, comfyui, checks, sets or fake.")
		}
		return t.SaveModel(m)
	}
	handle(a, "GET /api/models", ok, func(t *store.T, r R) ([]domain.Model, error) { return t.Models() })
	handle(a, "POST /api/models", made, func(t *store.T, r R) (domain.Model, error) { return saveModel(t, r, domain.Model{Enabled: true}, "") })
	handle(a, "PATCH /api/models/{id}", ok, func(t *store.T, r R) (domain.Model, error) {
		m, err := t.Model(id(r))
		if err != nil {
			return m, err
		}
		opts := m.Options
		m.Options = nil // options are replaced as a whole, not merged key by key
		m.Capabilities, m.Replicas = slices.Clone(m.Capabilities), slices.Clone(m.Replicas)
		var probe struct {
			Options *map[string]any `json:"options"`
		}
		b, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxBody))
		if err != nil {
			return m, domain.Bad("The request is too large.")
		}
		if json.Unmarshal(b, &probe) == nil && probe.Options == nil {
			m.Options = opts
		}
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		return saveModel(t, r, m, m.ID)
	})
	handle(a, "DELETE /api/models/{id}", gone, func(t *store.T, r R) (struct{}, error) { return none(t.DeleteModel(id(r))) })
	a.mu.HandleFunc("POST /api/models/{id}/test", a.testModel)

	handle(a, "GET /api/agents", ok, func(t *store.T, r R) ([]domain.Agent, error) { return t.Agents() })
	handle(a, "PATCH /api/agents/{role}", ok, func(t *store.T, r R) (x domain.Agent, err error) {
		if x, err = t.Agent(r.PathValue("role")); err != nil {
			return
		}
		role := x.Role
		if err = body(r, &x); err != nil {
			return
		}
		x.Role = role
		return t.SaveAgent(x)
	})
	handle(a, "GET /api/projects/{id}/agents", ok, func(t *store.T, r R) ([]domain.AgentOverride, error) { return t.Overrides(id(r)) })
	handle(a, "PUT /api/projects/{id}/agents/{role}", ok, func(t *store.T, r R) (x domain.AgentOverride, err error) {
		if err = body(r, &x); err != nil {
			return
		}
		x.Role = r.PathValue("role")
		return x, t.SaveOverride(id(r), x)
	})

	a.episodeRoutes()
	a.musicRoutes()
	a.chatRoutes()
	a.setRoutes()
	a.mu.HandleFunc("GET /api/files/{id}", a.file)
	a.backupRoutes()
	a.mu.HandleFunc("GET /api/events", a.events)
	a.mu.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { reply(w, 0, nil, domain.ErrNotFound) })
	a.mu.Handle("/", spa(web))
	// Other websites open in the same browser must not be able to change anything here.
	return http.NewCrossOriginProtection().Handler(headers(a.mu))
}

func headers(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

func (a *server) upload(w http.ResponseWriter, r *http.Request) {
	x, err := func() (x domain.LibraryItem, err error) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
		if err = r.ParseMultipartForm(16 << 20); err != nil {
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				return x, err
			}
			return x, domain.Bad("Send the file as a form with the fields file and role.")
		}
		defer r.MultipartForm.RemoveAll()
		f, _, err := r.FormFile("file")
		if err != nil {
			return x, domain.Bad("Choose a file to upload.")
		}
		defer f.Close()
		var p domain.Project
		if err = a.s.Do(r.Context(), func(t *store.T) (err error) {
			if x, err = t.Item(r.PathValue("id")); err != nil {
				return
			}
			p, err = t.Project(x.ProjectID)
			return
		}); err != nil {
			return
		}
		role := r.FormValue("role")
		file, err := a.s.WriteFile(p, path.Join("library", store.Slug(x.Kind+"-"+x.Name)), role, f)
		if err != nil {
			return
		}
		err = a.s.Do(r.Context(), func(t *store.T) (err error) { x, err = t.AttachFile(x.ID, role, file); return })
		if err != nil {
			a.s.RemoveFile(file)
		}
		return
	}()
	reply(w, http.StatusCreated, x, err)
}

func (a *server) testModel(w http.ResponseWriter, r *http.Request) {
	var m domain.Model
	if err := a.s.Do(r.Context(), func(t *store.T) (err error) { m, err = t.Model(r.PathValue("id")); return }); err != nil {
		reply(w, 0, nil, err)
		return
	}
	ctx, stop := context.WithTimeout(r.Context(), 15*time.Second)
	defer stop()
	start := time.Now()
	var detail string
	ad, err := adapter.For(m)
	if err == nil {
		for _, r := range m.Places() { // every place has to work
			at, _ := m.At(r.PoolID)
			if detail, err = ad.Test(ctx, at); err != nil {
				err = fmt.Errorf("%s: %w", r.BaseURL, err)
				break
			}
		}
	}
	if n := len(m.Replicas); err == nil && n > 0 {
		detail += fmt.Sprintf(" All %d places work.", n+1)
	}
	if err != nil {
		detail = err.Error()
	}
	reply(w, http.StatusOK, map[string]any{"ok": err == nil, "detail": detail, "ms": time.Since(start).Milliseconds()}, nil)
}

func (a *server) file(w http.ResponseWriter, r *http.Request) {
	var f domain.AssetFile
	if err := a.s.Do(r.Context(), func(t *store.T) (err error) { f, err = t.File(r.PathValue("id")); return }); err != nil {
		reply(w, 0, nil, err)
		return
	}
	w.Header().Set("Content-Type", f.Mime)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, a.s.Abs(f))
}

func (a *server) events(w http.ResponseWriter, r *http.Request) {
	c, stop := a.s.Subscribe()
	defer stop()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, ": connected\n\n")
	rc.Flush()
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-c:
			if !ok {
				return
			}
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", b)
		case <-beat.C:
			fmt.Fprint(w, ": still here\n\n")
		}
		if rc.Flush() != nil {
			return
		}
	}
}

// spa serves the GUI, and index.html for its client-side routes.
func spa(web fs.FS) http.Handler {
	files := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if st, err := fs.Stat(web, p); p == "" || err != nil || st.IsDir() {
			b, err := fs.ReadFile(web, "index.html")
			if err != nil {
				http.Error(w, "The GUI isn't built yet. Run: make web", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Write(b)
			return
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}
