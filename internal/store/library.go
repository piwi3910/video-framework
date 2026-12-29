package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/domain"
)

const projectCols = `id, slug, name, description, style, aspect, language, created_at, updated_at`

func scanProject(scan func(...any) error) (p domain.Project, err error) {
	var c, u string
	err = scan(&p.ID, &p.Slug, &p.Name, &p.Description, &p.Style, &p.Aspect, &p.Language, &c, &u)
	p.CreatedAt, p.UpdatedAt = parse(c), parse(u)
	return
}

func (t *T) Projects() ([]domain.Project, error) {
	return all(t, scanProject, `SELECT `+projectCols+` FROM projects ORDER BY updated_at DESC`)
}

func (t *T) Project(id string) (domain.Project, error) {
	p, err := scanProject(t.tx.QueryRow(`SELECT `+projectCols+` FROM projects WHERE id=?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return p, err
}

func (t *T) CreateProject(p domain.Project) (domain.Project, error) {
	if strings.TrimSpace(p.Name) == "" {
		return p, domain.Bad("A project needs a name.")
	}
	if p.Aspect == "" {
		p.Aspect = "9:16" // Shorts, TikTok and Reels
	}
	if p.Language == "" {
		p.Language = "English"
	}
	if _, _, err := FrameSize(p.Aspect); err != nil {
		return p, err
	}
	base := Slug(p.Name)
	p.Slug = base
	for n := 2; ; n++ {
		var c int
		if err := t.one(`SELECT COUNT(*) FROM projects WHERE slug=?`, []any{p.Slug}, &c); err != nil {
			return p, err
		}
		if c == 0 {
			break
		}
		p.Slug = fmt.Sprintf("%s-%d", base, n)
	}
	p.ID = NewID()
	ts := now()
	if err := t.exec(`INSERT INTO projects(`+projectCols+`) VALUES(?,?,?,?,?,?,?,?,?)`, p.ID, p.Slug, p.Name, p.Description, p.Style, p.Aspect, p.Language, ts, ts); err != nil {
		return p, err
	}
	t.Emit("project", p.ID, p.ID)
	return t.Project(p.ID)
}

func (t *T) UpdateProject(p domain.Project) (domain.Project, error) {
	if strings.TrimSpace(p.Name) == "" {
		return p, domain.Bad("A project needs a name.")
	}
	if _, _, err := FrameSize(p.Aspect); err != nil {
		return p, err
	}
	if err := t.exec(`UPDATE projects SET name=?, description=?, style=?, aspect=?, language=?, updated_at=? WHERE id=?`, p.Name, p.Description, p.Style, p.Aspect, p.Language, now(), p.ID); err != nil {
		return p, err
	}
	t.Emit("project", p.ID, p.ID)
	return t.Project(p.ID)
}

// FrameSize is the render size for an aspect ratio. H3 was tested at 1344x768.
func FrameSize(aspect string) (w, h int, err error) {
	switch aspect {
	case "16:9":
		return 1344, 768, nil
	case "9:16":
		return 768, 1344, nil
	case "1:1":
		return 1024, 1024, nil
	}
	return 0, 0, domain.Bad("Aspect must be 16:9, 9:16 or 1:1.")
}

// DraftSize is about 40% of the pixels, for takes that only have to show the story.
func DraftSize(aspect string) (w, h int, err error) {
	switch aspect {
	case "16:9":
		return 864, 480, nil
	case "9:16":
		return 480, 864, nil
	}
	_, _, err = FrameSize(aspect)
	return 640, 640, err
}

// ExportSize is the size of a finished episode: what YouTube, TikTok and Instagram ask for.
func ExportSize(aspect string) (w, h int, err error) {
	switch aspect {
	case "16:9":
		return 1920, 1080, nil
	case "9:16":
		return 1080, 1920, nil
	}
	_, _, err = FrameSize(aspect)
	return 1080, 1080, err
}

func scanFile(scan func(...any) error) (f domain.AssetFile, err error) {
	err = scan(&f.ID, &f.Role, &f.Name, &f.Mime, &f.Size, &f.SHA256, &f.Path)
	f.URL = "/api/files/" + f.ID
	return
}

func (t *T) File(id string) (domain.AssetFile, error) {
	f, err := scanFile(t.tx.QueryRow(`SELECT id, 'other', name, mime, size, sha256, path FROM files WHERE id=?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return f, err
}

func (t *T) version(id string) (v domain.ItemVersion, err error) {
	var rules, c string
	var set sql.NullString
	if err = t.one(`SELECT id, item_id, number, status, description, rules, note, created_at, set_code FROM versions WHERE id=?`, []any{id}, &v.ID, &v.ItemID, &v.Number, &v.Status, &v.Description, &rules, &v.Note, &c, &set); err != nil {
		return
	}
	v.CreatedAt = parse(c)
	if set.Valid {
		v.Set = json.RawMessage(set.String)
	}
	if err = json.Unmarshal([]byte(rules), &v.Rules); err != nil {
		return
	}
	v.Files, err = all(t, scanFile, `SELECT f.id, vf.role, f.name, f.mime, f.size, f.sha256, f.path FROM version_files vf JOIN files f ON f.id=vf.file_id WHERE vf.version_id=? ORDER BY vf.pos`, id)
	return
}

func (t *T) Version(id string) (domain.ItemVersion, error) { return t.version(id) }

func (t *T) Versions(itemID string) ([]domain.ItemVersion, error) {
	ids, err := all(t, scanID, `SELECT id FROM versions WHERE item_id=? ORDER BY number DESC`, itemID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ItemVersion, len(ids))
	for i, id := range ids {
		if out[i], err = t.version(id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t *T) Item(id string) (i domain.LibraryItem, err error) {
	var parent sql.NullString
	var c string
	if err = t.one(`SELECT id, project_id, kind, name, parent_id, created_at FROM items WHERE id=?`, []any{id}, &i.ID, &i.ProjectID, &i.Kind, &i.Name, &parent, &c); err != nil {
		return
	}
	i.ParentID, i.CreatedAt = ptr(parent), parse(c)
	vs, err := t.Versions(id)
	if err != nil {
		return
	}
	i.VersionCount, i.Latest = len(vs), vs[0]
	for _, v := range vs {
		if v.Status == "approved" {
			i.Approved = &v
			break
		}
	}
	err = t.one(`SELECT COUNT(*) FROM shot_refs WHERE item_id=?`, []any{id}, &i.UsedByShots)
	return
}

func (t *T) Items(projectID, kind string) ([]domain.LibraryItem, error) {
	ids, err := all(t, scanID, `SELECT id FROM items WHERE project_id=? AND (?='' OR kind=?) ORDER BY kind, name COLLATE NOCASE`, projectID, kind, kind)
	if err != nil {
		return nil, err
	}
	out := make([]domain.LibraryItem, len(ids))
	for i, id := range ids {
		if out[i], err = t.Item(id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func cleanRules(r []string) []string {
	out := []string{}
	for _, x := range r {
		if x = strings.TrimSpace(x); x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func (t *T) checkParent(projectID, itemID string, parent *string) error {
	if parent == nil {
		return nil
	}
	p, err := t.Item(*parent)
	if err != nil || p.ProjectID != projectID {
		return domain.Bad("The parent item is not in this project.")
	}
	if p.ID == itemID || p.ParentID != nil {
		return domain.Bad("A parent must be a top-level item.")
	}
	if itemID == "" {
		return nil
	}
	var kids int
	if err := t.one(`SELECT COUNT(*) FROM items WHERE parent_id=?`, []any{itemID}, &kids); err != nil {
		return err
	}
	if kids > 0 {
		return domain.Bad("An item that has its own child items can't be placed under another item.")
	}
	return nil
}

func (t *T) nameTaken(projectID, kind, name, exceptID string) error {
	var c int
	if err := t.one(`SELECT COUNT(*) FROM items WHERE project_id=? AND kind=? AND name=? COLLATE NOCASE AND id<>?`, []any{projectID, kind, name, exceptID}, &c); err != nil {
		return err
	}
	if c > 0 {
		return domain.Bad("This project already has a %s called %q.", kind, name)
	}
	return nil
}

func (t *T) CreateItem(projectID, kind, name string, parent *string, description string, rules []string) (i domain.LibraryItem, err error) {
	if _, err = t.Project(projectID); err != nil {
		return
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return i, domain.Bad("An item needs a name.")
	}
	if !slices.Contains(domain.Kinds, kind) {
		return i, domain.Bad("Unknown kind %q.", kind)
	}
	if err = t.nameTaken(projectID, kind, name, ""); err != nil {
		return
	}
	if err = t.checkParent(projectID, "", parent); err != nil {
		return
	}
	id := NewID()
	if err = t.exec(`INSERT INTO items(id, project_id, kind, name, parent_id, created_at) VALUES(?,?,?,?,?,?)`, id, projectID, kind, name, parent, now()); err != nil {
		return
	}
	if err = t.exec(`INSERT INTO versions(id, item_id, number, status, description, rules, note, created_at) VALUES(?,?,1,'draft',?,?,'',?)`, NewID(), id, strings.TrimSpace(description), toJSON(cleanRules(rules)), now()); err != nil {
		return
	}
	t.Emit("item", id, projectID)
	return t.Item(id)
}

type ItemPatch struct {
	Name        *string            `json:"name"`
	ParentID    domain.Opt[string] `json:"parent_id"`
	Description *string            `json:"description"`
	Rules       *[]string          `json:"rules"`
	Note        *string            `json:"note"`
}

// draft returns the version that may be edited, starting a new one when the latest is approved.
func (t *T) draft(i domain.LibraryItem) (domain.ItemVersion, error) {
	if i.Latest.Status == "draft" {
		return i.Latest, nil
	}
	id := NewID()
	if err := t.exec(`INSERT INTO versions(id, item_id, number, status, description, rules, note, created_at, set_code) SELECT ?, item_id, number+1, 'draft', description, rules, '', ?, set_code FROM versions WHERE id=?`, id, now(), i.Latest.ID); err != nil {
		return domain.ItemVersion{}, err
	}
	if err := t.exec(`INSERT INTO version_files(version_id, file_id, role, pos) SELECT ?, file_id, role, pos FROM version_files WHERE version_id=?`, id, i.Latest.ID); err != nil {
		return domain.ItemVersion{}, err
	}
	return t.version(id)
}

func (t *T) UpdateItem(id string, p ItemPatch) (domain.LibraryItem, error) {
	i, err := t.Item(id)
	if err != nil {
		return i, err
	}
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if n == "" {
			return i, domain.Bad("An item needs a name.")
		}
		if err := t.nameTaken(i.ProjectID, i.Kind, n, id); err != nil {
			return i, err
		}
		if err := t.exec(`UPDATE items SET name=? WHERE id=?`, n, id); err != nil {
			return i, err
		}
	}
	if p.ParentID.Set {
		if err := t.checkParent(i.ProjectID, id, p.ParentID.V); err != nil {
			return i, err
		}
		if err := t.exec(`UPDATE items SET parent_id=? WHERE id=?`, p.ParentID.V, id); err != nil {
			return i, err
		}
	}
	desc, rules, note := i.Latest.Description, i.Latest.Rules, i.Latest.Note
	if p.Description != nil {
		desc = strings.TrimSpace(*p.Description)
	}
	if p.Rules != nil {
		rules = cleanRules(*p.Rules)
	}
	if p.Note != nil {
		note = *p.Note
	}
	if desc != i.Latest.Description || !slices.Equal(rules, i.Latest.Rules) || note != i.Latest.Note {
		v, err := t.draft(i)
		if err != nil {
			return i, err
		}
		if err := t.exec(`UPDATE versions SET description=?, rules=?, note=? WHERE id=?`, desc, toJSON(rules), note, v.ID); err != nil {
			return i, err
		}
	}
	t.Emit("item", id, i.ProjectID)
	return t.Item(id)
}

func (t *T) ApproveItem(id string) (domain.LibraryItem, error) {
	i, err := t.Item(id)
	if err != nil {
		return i, err
	}
	if i.Latest.Status == "approved" {
		return i, domain.Busy("Version %d is already approved.", i.Latest.Number)
	}
	if i.Latest.Description == "" {
		return i, domain.Busy("Add a description before you approve %s.", i.Name)
	}
	if err := t.exec(`UPDATE versions SET status='approved' WHERE id=?`, i.Latest.ID); err != nil {
		return i, err
	}
	t.Emit("item", id, i.ProjectID)
	return t.Item(id)
}

// Media types the studio stores. SVG and HTML are left out: they can carry scripts.
var extByMime = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "audio/wav": ".wav", "audio/flac": ".flac", "audio/mpeg": ".mp3", "video/mp4": ".mp4", "video/webm": ".webm"}

func Sniff(b []byte) string {
	has := func(off int, s string) bool { return len(b) >= off+len(s) && string(b[off:off+len(s)]) == s }
	switch {
	case has(0, "\x89PNG\r\n\x1a\n"):
		return "image/png"
	case has(0, "\xff\xd8\xff"):
		return "image/jpeg"
	case has(0, "RIFF") && has(8, "WEBP"):
		return "image/webp"
	case has(0, "RIFF") && has(8, "WAVE"):
		return "audio/wav"
	case has(0, "fLaC"):
		return "audio/flac"
	case has(0, "ID3"), len(b) > 1 && b[0] == 0xff && b[1]&0xe6 == 0xe2:
		return "audio/mpeg"
	case has(4, "ftyp"):
		return "video/mp4"
	case has(0, "\x1a\x45\xdf\xa3"):
		return "video/webm"
	}
	return ""
}

// WriteFile stores media under the project folder. The caller links it to a version or a take in a transaction.
func (s *Store) WriteFile(p domain.Project, dir, base string, r io.Reader) (f domain.AssetFile, err error) {
	id := NewID()
	full := filepath.Join(s.Root, "projects", p.Slug, dir)
	if err = os.MkdirAll(full, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(full, ".in-*")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return f, domain.Bad("The file is empty or unreadable.")
	}
	mime := Sniff(head[:n])
	ext, ok := extByMime[mime]
	if !ok {
		return f, domain.Bad("Use PNG, JPEG, WebP, WAV, FLAC, MP3, MP4 or WebM.")
	}
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), io.MultiReader(strings.NewReader(string(head[:n])), r))
	if err != nil {
		return
	}
	if err = tmp.Chmod(0o644); err != nil {
		return
	}
	if err = tmp.Close(); err != nil {
		return
	}
	name := Slug(base) + "-" + id[:6] + ext
	if err = os.Rename(tmp.Name(), filepath.Join(full, name)); err != nil {
		return
	}
	return domain.AssetFile{ID: id, Name: name, Mime: mime, Size: size, SHA256: hex.EncodeToString(h.Sum(nil)), URL: "/api/files/" + id, Path: filepath.ToSlash(filepath.Join("projects", p.Slug, dir, name))}, nil
}

// WriteBeside stores a file that belongs to another one, under the same name with another ending.
func (s *Store) WriteBeside(f domain.AssetFile, ext, mime string, data []byte) (domain.AssetFile, error) {
	id, sum := NewID(), sha256.Sum256(data)
	base := func(p string) string { return strings.TrimSuffix(p, filepath.Ext(p)) + ext }
	n := domain.AssetFile{ID: id, Name: base(f.Name), Mime: mime, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), URL: "/api/files/" + id, Path: base(f.Path)}
	return n, os.WriteFile(s.Abs(n), data, 0o644)
}

func (s *Store) Abs(f domain.AssetFile) string {
	return filepath.Join(s.Root, filepath.FromSlash(f.Path))
}

func (t *T) InsertFile(projectID string, f domain.AssetFile) error {
	return t.exec(`INSERT INTO files(id, project_id, path, name, mime, size, sha256) VALUES(?,?,?,?,?,?,?)`, f.ID, projectID, f.Path, f.Name, f.Mime, f.Size, f.SHA256)
}

func (t *T) AttachFile(itemID, role string, f domain.AssetFile) (domain.LibraryItem, error) {
	i, err := t.Item(itemID)
	if err != nil {
		return i, err
	}
	if !slices.Contains(domain.FileRoles, role) {
		return i, domain.Bad("Unknown file role %q.", role)
	}
	if audio := strings.HasPrefix(f.Mime, "audio/"); audio != (role == "audio") {
		return i, domain.Bad("Sound files use the audio role, and pictures use the other roles.")
	}
	if strings.HasPrefix(f.Mime, "video/") {
		return i, domain.Bad("Library items take pictures and sound, not video.")
	}
	v, err := t.draft(i)
	if err != nil {
		return i, err
	}
	if err := t.InsertFile(i.ProjectID, f); err != nil {
		return i, err
	}
	if err := t.exec(`INSERT INTO version_files(version_id, file_id, role, pos) SELECT ?, ?, ?, COALESCE(MAX(pos),0)+1 FROM version_files WHERE version_id=?`, v.ID, f.ID, role, v.ID); err != nil {
		return i, err
	}
	t.Emit("item", itemID, i.ProjectID)
	return t.Item(itemID)
}

func (t *T) DetachFile(itemID, fileID string) (domain.LibraryItem, error) {
	i, err := t.Item(itemID)
	if err != nil {
		return i, err
	}
	if !slices.ContainsFunc(i.Latest.Files, func(f domain.AssetFile) bool { return f.ID == fileID }) {
		return i, domain.ErrNotFound
	}
	v, err := t.draft(i)
	if err != nil {
		return i, err
	}
	if err := t.exec(`DELETE FROM version_files WHERE version_id=? AND file_id=?`, v.ID, fileID); err != nil {
		return i, err
	}
	var left int
	if err := t.one(`SELECT COUNT(*) FROM version_files WHERE file_id=?`, []any{fileID}, &left); err != nil {
		return i, err
	}
	if left == 0 {
		f, err := t.File(fileID)
		if err != nil {
			return i, err
		}
		if err := t.exec(`DELETE FROM files WHERE id=?`, fileID); err != nil {
			return i, err
		}
		t.AfterCommit(func() { os.Remove(t.s.Abs(f)) })
	}
	t.Emit("item", itemID, i.ProjectID)
	return t.Item(itemID)
}

// RemoveFile deletes a file that was written but never saved to a transaction.
func (s *Store) RemoveFile(f domain.AssetFile) { os.Remove(s.Abs(f)) }
