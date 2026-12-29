package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

// backupRoutes lets another machine fetch the newest copy: the database, the list of files, and each file by its id.
func (a *server) backupRoutes() {
	a.mu.HandleFunc("GET /api/backup", func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, a.p.Backup.Status(), nil) })
	a.mu.HandleFunc("POST /api/backup", func(w http.ResponseWriter, r *http.Request) {
		s := a.p.Backup.Status()
		if !s.On {
			reply(w, 0, nil, domain.Busy("Backups are off. Start the server with -backup and a folder on another disk."))
			return
		}
		if !s.Running {
			go func() {
				if err := a.p.Backup.Run(context.WithoutCancel(r.Context())); err != nil {
					slog.Error("backup", "err", err)
				}
			}()
			s.Running = true
		}
		reply(w, http.StatusAccepted, s, nil)
	})
	a.mu.HandleFunc("GET /api/backup/db", func(w http.ResponseWriter, r *http.Request) {
		f, err := a.p.Backup.Latest()
		if err != nil {
			reply(w, 0, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.sqlite3")
		http.ServeFile(w, r, f)
	})
	a.mu.HandleFunc("GET /api/backup/files", func(w http.ResponseWriter, r *http.Request) {
		type file struct {
			Path   string `json:"path"`
			Size   int64  `json:"size"`
			SHA256 string `json:"sha256"`
			URL    string `json:"url"`
		}
		out := []file{}
		db, err := a.p.Backup.Latest()
		if err == nil {
			var fs []domain.AssetFile
			if fs, err = store.FilesIn(r.Context(), db); err == nil {
				for _, f := range fs {
					out = append(out, file{f.Path, f.Size, f.SHA256, f.URL})
				}
			}
		}
		reply(w, http.StatusOK, out, err)
	})
}
