// Package store keeps all state in one SQLite file and all media in one folder per project.
// Every operation runs in a transaction; events go out only after it commits.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS projects(id TEXT PRIMARY KEY, slug TEXT UNIQUE NOT NULL, name TEXT NOT NULL, description TEXT NOT NULL, style TEXT NOT NULL, aspect TEXT NOT NULL, language TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS items(id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), kind TEXT NOT NULL, name TEXT NOT NULL, parent_id TEXT REFERENCES items(id), created_at TEXT NOT NULL);
CREATE UNIQUE INDEX IF NOT EXISTS items_name ON items(project_id, kind, name COLLATE NOCASE);
CREATE TABLE IF NOT EXISTS versions(id TEXT PRIMARY KEY, item_id TEXT NOT NULL REFERENCES items(id), number INTEGER NOT NULL, status TEXT NOT NULL, description TEXT NOT NULL, rules TEXT NOT NULL, note TEXT NOT NULL, created_at TEXT NOT NULL, UNIQUE(item_id, number));
CREATE TABLE IF NOT EXISTS files(id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), path TEXT UNIQUE NOT NULL, name TEXT NOT NULL, mime TEXT NOT NULL, size INTEGER NOT NULL, sha256 TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS version_files(version_id TEXT NOT NULL REFERENCES versions(id), file_id TEXT NOT NULL REFERENCES files(id), role TEXT NOT NULL, pos INTEGER NOT NULL, PRIMARY KEY(version_id, file_id));
CREATE TABLE IF NOT EXISTS episodes(id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), number INTEGER NOT NULL, title TEXT NOT NULL, synopsis TEXT NOT NULL, UNIQUE(project_id, number));
CREATE TABLE IF NOT EXISTS scenes(id TEXT PRIMARY KEY, episode_id TEXT NOT NULL REFERENCES episodes(id), number INTEGER NOT NULL, title TEXT NOT NULL, description TEXT NOT NULL, UNIQUE(episode_id, number));
CREATE TABLE IF NOT EXISTS shots(id TEXT PRIMARY KEY, scene_id TEXT NOT NULL REFERENCES scenes(id), number INTEGER NOT NULL, title TEXT NOT NULL, spec TEXT NOT NULL, status TEXT NOT NULL, approved_take_id TEXT, UNIQUE(scene_id, number));
CREATE TABLE IF NOT EXISTS shot_refs(shot_id TEXT NOT NULL REFERENCES shots(id), item_id TEXT NOT NULL REFERENCES items(id), version_id TEXT NOT NULL REFERENCES versions(id), pos INTEGER NOT NULL, PRIMARY KEY(shot_id, item_id));
CREATE TABLE IF NOT EXISTS takes(id TEXT PRIMARY KEY, shot_id TEXT NOT NULL REFERENCES shots(id), number INTEGER NOT NULL, round INTEGER NOT NULL, status TEXT NOT NULL, prompt TEXT NOT NULL, seed INTEGER NOT NULL, change TEXT NOT NULL, spec TEXT NOT NULL, media_id TEXT REFERENCES files(id), findings TEXT NOT NULL, created_at TEXT NOT NULL, UNIQUE(shot_id, number));
CREATE TABLE IF NOT EXISTS pools(id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL, slots INTEGER NOT NULL, loaded_model_id TEXT);
CREATE TABLE IF NOT EXISTS models(id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL, adapter TEXT NOT NULL, base_url TEXT NOT NULL, model TEXT NOT NULL, capabilities TEXT NOT NULL, pool_id TEXT NOT NULL REFERENCES pools(id), options TEXT NOT NULL, enabled INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS agents(role TEXT PRIMARY KEY, model_id TEXT REFERENCES models(id), instructions TEXT NOT NULL, max_attempts INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS overrides(project_id TEXT NOT NULL REFERENCES projects(id), role TEXT NOT NULL, model_id TEXT REFERENCES models(id), instructions TEXT, PRIMARY KEY(project_id, role));
CREATE TABLE IF NOT EXISTS jobs(id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), shot_id TEXT, take_id TEXT, item_id TEXT, type TEXT NOT NULL, agent TEXT, title TEXT NOT NULL, status TEXT NOT NULL, priority INTEGER NOT NULL, run_after TEXT, attempts INTEGER NOT NULL DEFAULT 0, max_attempts INTEGER NOT NULL, model_id TEXT, model_name TEXT NOT NULL DEFAULT '', pool_id TEXT, progress REAL NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '', input TEXT NOT NULL, output TEXT NOT NULL DEFAULT 'null', external_id TEXT NOT NULL DEFAULT '', seq INTEGER NOT NULL, created_at TEXT NOT NULL, started_at TEXT, finished_at TEXT);
CREATE INDEX IF NOT EXISTS jobs_status ON jobs(status);
CREATE INDEX IF NOT EXISTS jobs_shot ON jobs(shot_id);
CREATE TABLE IF NOT EXISTS job_deps(job_id TEXT NOT NULL REFERENCES jobs(id), dep_id TEXT NOT NULL REFERENCES jobs(id), PRIMARY KEY(job_id, dep_id));
CREATE INDEX IF NOT EXISTS job_deps_dep ON job_deps(dep_id);
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v TEXT NOT NULL);
`

// Each step runs once, in order, and takes the database to the next version.
var migrations = []string{
	`SELECT 1`, // version 1 is the schema above
	`ALTER TABLE models ADD COLUMN replicas TEXT NOT NULL DEFAULT '[]'`,
	`ALTER TABLE takes ADD COLUMN quality TEXT NOT NULL DEFAULT 'final'`,
	`ALTER TABLE takes ADD COLUMN voice_id TEXT REFERENCES files(id)`,
	`CREATE TABLE messages(id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), agent TEXT NOT NULL, target TEXT NOT NULL, target_id TEXT NOT NULL, author TEXT NOT NULL, text TEXT NOT NULL, picture_id TEXT REFERENCES files(id), marked_id TEXT REFERENCES files(id), marks TEXT NOT NULL, changes TEXT NOT NULL, state TEXT NOT NULL, error TEXT NOT NULL DEFAULT '', job_id TEXT, seq INTEGER NOT NULL, created_at TEXT NOT NULL);
	CREATE INDEX messages_thread ON messages(target_id, agent, seq)`,
	`ALTER TABLE versions ADD COLUMN set_code TEXT`,
	`ALTER TABLE takes ADD COLUMN sound_id TEXT REFERENCES files(id); ALTER TABLE takes ADD COLUMN upscaled_id TEXT REFERENCES files(id)`,
	`ALTER TABLE exports ADD COLUMN captions INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE exports ADD COLUMN uncaptioned TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE exports ADD COLUMN subtitles_id TEXT REFERENCES files(id);
	ALTER TABLE exports ADD COLUMN music_id TEXT NOT NULL DEFAULT ''`,
	`CREATE TABLE music(id TEXT PRIMARY KEY, episode_id TEXT NOT NULL REFERENCES episodes(id), job_id TEXT NOT NULL REFERENCES jobs(id), number INTEGER NOT NULL, brief TEXT NOT NULL, caption TEXT NOT NULL DEFAULT '', seconds REAL NOT NULL, media_id TEXT REFERENCES files(id), chosen INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, UNIQUE(episode_id, number))`,
	`ALTER TABLE pools ADD COLUMN problem TEXT NOT NULL DEFAULT ''`,
	`CREATE TABLE postings(episode_id TEXT PRIMARY KEY REFERENCES episodes(id), data TEXT NOT NULL, cover_id TEXT REFERENCES files(id), titled_id TEXT REFERENCES files(id), created_at TEXT NOT NULL)`,
	`CREATE TABLE finishes(episode_id TEXT PRIMARY KEY REFERENCES episodes(id), status TEXT NOT NULL, data TEXT NOT NULL)`,
}

func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for ; v < len(migrations); v++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err = tx.Exec(migrations[v]); err == nil {
			_, err = tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v+1))
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

type Store struct {
	db   *sql.DB
	Root string
	mu   sync.Mutex // guards subs and dirty
	snap sync.Mutex // held while a project.json is written or its folder moves
	subs map[chan domain.Event]struct{}

	dirty map[string]*time.Timer
}

func Open(root string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.Join(root, "studio.db") + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema + exportSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create tables: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("update tables: %w", err)
	}
	os.RemoveAll(filepath.Join(root, "tmp")) // left by a server that was killed
	return &Store{db: db, Root: root, subs: map[chan domain.Event]struct{}{}, dirty: map[string]*time.Timer{}}, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	var pending []string
	for id, t := range s.dirty {
		if t.Stop() {
			pending = append(pending, id)
		}
	}
	s.mu.Unlock()
	for _, id := range pending {
		s.writeSnapshot(id)
	}
	return s.db.Close()
}

// T is one transaction. Inside Do, use only T: the store has a single connection.
type T struct {
	tx     *sql.Tx
	s      *Store
	events []domain.Event
	after  []func()
}

func (s *Store) Do(ctx context.Context, f func(*T) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	t := &T{tx: tx, s: s}
	defer tx.Rollback()
	if err := f(t); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, a := range t.after {
		a()
	}
	for _, e := range t.events {
		s.publish(e)
	}
	return nil
}

// Emit announces a change after the commit. Project changes also refresh project.json.
func (t *T) Emit(kind, id, projectID string) {
	e := domain.Event{Type: kind, ID: id}
	if projectID != "" {
		e.ProjectID = &projectID
	}
	for _, x := range t.events {
		if x.Type == e.Type && x.ID == e.ID {
			return
		}
	}
	t.events = append(t.events, e)
	if projectID != "" && kind != "job" {
		t.after = append(t.after, func() { t.s.markDirty(projectID) })
	}
}

func (t *T) AfterCommit(f func()) { t.after = append(t.after, f) }

func (s *Store) publish(e domain.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.subs {
		select {
		case c <- e:
		default: // too slow: close it, so the client reconnects and refetches
			delete(s.subs, c)
			close(c)
		}
	}
}

func (s *Store) Subscribe() (<-chan domain.Event, func()) {
	c := make(chan domain.Event, 256)
	s.mu.Lock()
	s.subs[c] = struct{}{}
	s.mu.Unlock()
	return c, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.subs[c]; ok {
			delete(s.subs, c)
			close(c)
		}
	}
}

func (t *T) exec(q string, a ...any) error { _, err := t.tx.Exec(q, a...); return err }

// one reads a single row; a missing row is domain.ErrNotFound.
func (t *T) one(q string, args []any, dst ...any) error {
	err := t.tx.QueryRow(q, args...).Scan(dst...)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func all[X any](t *T, scan func(func(...any) error) (X, error), q string, a ...any) ([]X, error) {
	rows, err := t.tx.Query(q, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []X{}
	for rows.Next() {
		x, err := scan(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func scanID(scan func(...any) error) (string, error) { var s string; err := scan(&s); return s, err }

func NewID() string { return strings.ToLower(rand.Text()[:16]) }

const tf = "2006-01-02T15:04:05.000000Z" // fixed width, so text order is time order

func now() string              { return stamp(time.Now()) }
func stamp(t time.Time) string { return t.UTC().Format(tf) }
func stampPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return stamp(*t)
}
func parse(s string) time.Time { t, _ := time.Parse(tf, s); return t }
func parseNull(s sql.NullString) *time.Time {
	if !s.Valid {
		return nil
	}
	t := parse(s.String)
	return &t
}
func ptr(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}
func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // only our own plain types get here
	}
	return string(b)
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

func Slug(s string) string {
	s = strings.Trim(notSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	if s == "" {
		s = "untitled"
	}
	return s
}

func (s *Store) markDirty(projectID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dirty[projectID] != nil {
		return
	}
	s.dirty[projectID] = time.AfterFunc(time.Second, func() {
		s.mu.Lock()
		delete(s.dirty, projectID)
		s.mu.Unlock()
		s.writeSnapshot(projectID)
	})
}

// writeSnapshot keeps a readable project.json beside the media, so the folder makes sense without the database.
func (s *Store) writeSnapshot(projectID string) {
	type sceneX struct {
		domain.Scene
		Shots []domain.Shot `json:"shots"`
	}
	type epX struct {
		domain.Episode
		Scenes  []sceneX        `json:"scenes"`
		Exports []domain.Export `json:"exports"`
		Music   []domain.Music  `json:"music"`
	}
	var out struct {
		Project  domain.Project                  `json:"project"`
		Items    []domain.LibraryItem            `json:"items"`
		Versions map[string][]domain.ItemVersion `json:"versions"`
		Paths    map[string]string               `json:"file_paths"`
		Episodes []epX                           `json:"episodes"`
	}
	out.Versions, out.Paths = map[string][]domain.ItemVersion{}, map[string]string{}
	s.snap.Lock()
	defer s.snap.Unlock()
	err := s.Do(context.Background(), func(t *T) (err error) {
		if out.Project, err = t.Project(projectID); err != nil {
			return err
		}
		if out.Items, err = t.Items(projectID, ""); err != nil {
			return err
		}
		for _, i := range out.Items {
			if out.Versions[i.ID], err = t.Versions(i.ID); err != nil {
				return err
			}
		}
		type kv struct{ k, v string }
		files, err := all(t, func(sc func(...any) error) (kv, error) { var x kv; return x, sc(&x.k, &x.v) }, `SELECT id, path FROM files WHERE project_id=?`, projectID)
		if err != nil {
			return err
		}
		for _, f := range files {
			out.Paths[f.k] = strings.TrimPrefix(f.v, "projects/"+out.Project.Slug+"/")
		}
		eps, err := t.Episodes(projectID)
		if err != nil {
			return err
		}
		for _, e := range eps {
			x := epX{Episode: e}
			if x.Exports, err = t.Exports(e.ID); err != nil {
				return err
			}
			if x.Music, err = t.MusicOf(e.ID); err != nil {
				return err
			}
			scs, err := t.Scenes(e.ID)
			if err != nil {
				return err
			}
			for _, sc := range scs {
				sh, err := t.Shots(sc.ID)
				if err != nil {
					return err
				}
				x.Scenes = append(x.Scenes, sceneX{sc, sh})
			}
			out.Episodes = append(out.Episodes, x)
		}
		return nil
	})
	if err == nil {
		b, _ := json.MarshalIndent(out, "", "  ")
		p := filepath.Join(s.Root, "projects", out.Project.Slug, "project.json")
		if err = os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
			if err = os.WriteFile(p+".tmp", b, 0o644); err == nil {
				err = os.Rename(p+".tmp", p)
			}
		}
	}
	if err != nil && !errors.Is(err, domain.ErrNotFound) { // a deleted project has none
		slog.Error("write project.json", "project", projectID, "err", err)
	}
}
