// Package backup keeps a second copy of everything the studio can't make again: the database and the project files.
package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

const (
	keepDays = 14 // database copies
	hour     = 4  // local time of the nightly backup
)

type Keeper struct {
	S   *store.Store
	Dir string

	mu     sync.Mutex // one backup at a time
	state  sync.Mutex
	status domain.Backup
}

func New(s *store.Store, dir string) *Keeper {
	k := &Keeper{S: s, Dir: dir}
	if b, err := os.ReadFile(filepath.Join(dir, "status.json")); err == nil {
		json.Unmarshal(b, &k.status)
	}
	k.status.On, k.status.Running = dir != "", false
	return k
}

func (k *Keeper) Status() domain.Backup {
	if k == nil {
		return domain.Backup{}
	}
	k.state.Lock()
	defer k.state.Unlock()
	return k.status
}

func (k *Keeper) set(f func(*domain.Backup)) {
	k.state.Lock()
	defer k.state.Unlock()
	f(&k.status)
}

// Nightly makes a backup every night, and right away when the last good one is more than a day old.
func (k *Keeper) Nightly(ctx context.Context) {
	for {
		now := time.Now()
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		wait := time.Until(next)
		if last := k.Status().At; last == nil || now.Sub(*last) > 25*time.Hour {
			wait = time.Minute // not during the start itself
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := k.Run(ctx); err != nil && ctx.Err() == nil {
			slog.Error("backup", "err", err)
			select { // the reason may pass, such as a full disk
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
			}
		}
	}
}

// Run copies the database, then every project file that is new. Files that were deleted stay in the backup.
func (k *Keeper) Run(ctx context.Context) (err error) {
	if k == nil || k.Dir == "" {
		return domain.Busy("Backups are off. Start the server with -backup and a folder on another disk.")
	}
	if !k.mu.TryLock() {
		return domain.Busy("A backup is running.")
	}
	defer k.mu.Unlock()
	k.set(func(s *domain.Backup) { s.Running = true })
	files, size := 0, int64(0)
	defer func() {
		k.set(func(s *domain.Backup) {
			s.Running, s.Error = false, ""
			if err != nil {
				s.Error = err.Error()
				return
			}
			now := time.Now().UTC()
			s.At, s.Files, s.Bytes = &now, files, size
		})
		if b, e := json.Marshal(k.Status()); e == nil {
			os.WriteFile(filepath.Join(k.Dir, "status.json"), b, 0o644)
		}
	}()
	dbs := filepath.Join(k.Dir, "db")
	if err = os.MkdirAll(dbs, 0o755); err != nil {
		return
	}
	part := filepath.Join(dbs, "new.part")
	os.Remove(part)
	if err = k.S.CopyTo(ctx, part); err != nil {
		return
	}
	name := filepath.Join(dbs, "studio-"+time.Now().UTC().Format("20060102-150405")+".db")
	if err = os.Rename(part, name); err != nil {
		return
	}
	// The database copy comes first, so every file it names is still there or already copied.
	root := filepath.Join(k.S.Root, "projects")
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // deleted meanwhile
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(k.S.Root, path)
		if err != nil {
			return err
		}
		n, err := copyNew(path, filepath.Join(k.Dir, rel))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		files, size = files+1, size+n
		return err
	})
	if err != nil {
		return
	}
	if err = k.check(ctx, name); err != nil {
		return
	}
	old, _ := filepath.Glob(filepath.Join(dbs, "studio-*.db"))
	slices.Sort(old)
	for len(old) > keepDays {
		os.Remove(old[0])
		old = old[1:]
	}
	return nil
}

// check opens the copy the way a restore would, and looks for every file it names.
func (k *Keeper) check(ctx context.Context, db string) error {
	want, err := store.FilesIn(ctx, db)
	if err != nil {
		return fmt.Errorf("the copy of the database can't be used: %w", err)
	}
	for _, f := range want {
		at, err := os.Stat(filepath.Join(k.Dir, filepath.FromSlash(f.Path)))
		if err != nil || at.Size() != f.Size {
			return fmt.Errorf("%s is missing in the backup or has the wrong size", f.Path)
		}
	}
	return nil
}

// Latest is the newest copy of the database.
func (k *Keeper) Latest() (string, error) {
	if k == nil || k.Dir == "" {
		return "", domain.ErrNotFound
	}
	all, _ := filepath.Glob(filepath.Join(k.Dir, "db", "studio-*.db"))
	if len(all) == 0 {
		return "", domain.ErrNotFound
	}
	slices.Sort(all)
	return all[len(all)-1], nil
}

func copyNew(from, to string) (int64, error) {
	a, err := os.Stat(from)
	if err != nil {
		return 0, err
	}
	if b, err := os.Stat(to); err == nil && a.Size() == b.Size() && !a.ModTime().After(b.ModTime()) {
		return a.Size(), nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return 0, err
	}
	in, err := os.Open(from)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(to), ".part-")
	if err != nil {
		return 0, err
	}
	defer os.Remove(out.Name())
	n, err := io.Copy(out, in)
	if e := out.Sync(); err == nil {
		err = e
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return 0, err
	}
	os.Chmod(out.Name(), 0o644)
	return n, os.Rename(out.Name(), to)
}
