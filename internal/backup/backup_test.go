package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

func TestABackupCanBeOpenedAgain(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var f domain.AssetFile
	err = s.Do(t.Context(), func(x *store.T) error {
		p, err := x.CreateProject(domain.Project{Name: "P"})
		if err != nil {
			return err
		}
		i, err := x.CreateItem(p.ID, domain.KindProp, "Cup", nil, "a cup", nil)
		if err != nil {
			return err
		}
		if f, err = s.WriteFile(p, "library", "cup", strings.NewReader("\x89PNG\r\n\x1a\nrest")); err != nil {
			return err
		}
		_, err = x.AttachFile(i.ID, "front", f)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	k := New(s, t.TempDir())
	if err := k.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := k.Status(); st.At == nil || st.Files == 0 || st.Error != "" || st.Running {
		t.Fatalf("%+v", st)
	}
	// Restore into an empty folder: the newest database and the projects.
	home := t.TempDir()
	db, err := k.Latest()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(db)
	os.WriteFile(filepath.Join(home, "studio.db"), b, 0o644)
	if err := os.CopyFS(filepath.Join(home, "projects"), os.DirFS(filepath.Join(k.Dir, "projects"))); err != nil {
		t.Fatal(err)
	}
	r, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := os.Stat(r.Abs(f)); err != nil {
		t.Fatal(err)
	}
	if err := r.Do(t.Context(), func(x *store.T) error { _, err := x.File(f.ID); return err }); err != nil {
		t.Fatal(err)
	}
	// A file that is gone from the backup is noticed.
	os.Remove(filepath.Join(k.Dir, f.Path))
	os.Remove(s.Abs(f))
	if err := k.Run(t.Context()); err == nil || k.Status().Error == "" {
		t.Fatal("a missing file must be reported")
	}
}
