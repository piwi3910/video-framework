package store

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
)

// Deleting removes rows in the caller's transaction. After the commit the media moves to data/trash/<time>/,
// under the path it had, so a mistake can be undone by hand.

const isOpen = ` status IN ('waiting','ready','running','paused') `

// busy refuses when the query counts anything.
func (t *T) busy(msg, q string, a ...any) error {
	var c int
	if err := t.one(q, a, &c); err != nil {
		return err
	}
	if c > 0 {
		return domain.Busy("%s", msg)
	}
	return nil
}

func (t *T) execAll(arg any, qs ...string) error {
	for _, q := range qs {
		if err := t.exec(q, arg); err != nil {
			return err
		}
	}
	return nil
}

// moveToTrash runs after the commit: the rows are gone, so a failure only leaves files behind.
func (s *Store) moveToTrash(paths []string) {
	if len(paths) == 0 {
		return
	}
	dir := filepath.Join(s.Root, "trash", time.Now().UTC().Format("20060102T150405.000000"))
	for _, p := range paths {
		to := filepath.Join(dir, filepath.FromSlash(p))
		err := os.MkdirAll(filepath.Dir(to), 0o755)
		if err == nil {
			err = os.Rename(filepath.Join(s.Root, filepath.FromSlash(p)), to)
		}
		if err != nil && !os.IsNotExist(err) {
			slog.Error("move deleted media to the trash", "path", p, "err", err)
		}
	}
}

// dropFiles deletes the files that nothing uses any more.
func (t *T) dropFiles(ids []string) error {
	paths := []string{}
	for _, id := range ids {
		var path string
		var uses int
		err := t.one(`SELECT path, (SELECT COUNT(*) FROM version_files WHERE file_id=?1) + (SELECT COUNT(*) FROM takes WHERE ?1 IN (media_id, voice_id, sound_id, upscaled_id)) + (SELECT COUNT(*) FROM exports WHERE media_id=?1 OR subtitles_id=?1) + (SELECT COUNT(*) FROM music WHERE media_id=?1) + (SELECT COUNT(*) FROM postings WHERE cover_id=?1 OR titled_id=?1) FROM files WHERE id=?1`, []any{id}, &path, &uses)
		if err != nil {
			return err
		}
		if uses > 0 {
			continue
		}
		if err := t.exec(`DELETE FROM files WHERE id=?`, id); err != nil {
			return err
		}
		paths = append(paths, path)
	}
	t.AfterCommit(func() { t.s.moveToTrash(paths) })
	return nil
}

// DropUnused deletes the files that were replaced and that nothing uses any more.
func (t *T) DropUnused(fs ...*domain.AssetFile) error {
	ids := []string{}
	for _, f := range fs {
		if f != nil {
			ids = append(ids, f.ID)
		}
	}
	return t.dropFiles(ids)
}

// dropJobs deletes the history of what is being deleted: a retry would have nothing to work on.
// Callers check for open jobs first.
func (t *T) dropJobs(projectID, where string, arg any) error {
	pick := `(SELECT id FROM jobs WHERE ` + where + `)`
	if err := t.execAll(arg, `DELETE FROM job_deps WHERE job_id IN `+pick, `DELETE FROM job_deps WHERE dep_id IN `+pick, `DELETE FROM jobs WHERE `+where); err != nil {
		return err
	}
	t.Emit("job", "", projectID)
	return nil
}

func (t *T) DeleteTake(id string) error {
	k, err := t.Take(id)
	if err != nil {
		return err
	}
	s, err := t.Shot(k.ShotID)
	if err != nil {
		return err
	}
	p, err := t.ShotProject(s.ID)
	if err != nil {
		return err
	}
	if s.ApprovedTakeID != nil && *s.ApprovedTakeID == id {
		return domain.Busy("Take %d is the approved take of this shot. Approve another take first.", k.Number)
	}
	if err := t.busy("This take has jobs that aren't finished. Cancel them or wait.", `SELECT COUNT(*) FROM jobs WHERE take_id=? AND`+isOpen, id); err != nil {
		return err
	}
	if err := t.notExporting(`json_extract(e.value, '$.take_id')=?`, id); err != nil {
		return err
	}
	if err := t.dropJobs(p.ID, `take_id=?1`, id); err != nil {
		return err
	}
	if err := t.exec(`DELETE FROM takes WHERE id=?`, id); err != nil {
		return err
	}
	files := []string{}
	for _, f := range []*domain.AssetFile{k.Media, k.Voice, k.Sound, k.Upscaled} {
		if f != nil {
			files = append(files, f.ID)
		}
	}
	if err := t.dropFiles(files); err != nil {
		return err
	}
	if s.TakeCount == 1 && s.Status == domain.ShotNeedsYou { // nothing is left to decide on
		if err := t.SetShotStatus(s.ID, domain.ShotDraft, nil); err != nil {
			return err
		}
	}
	t.Emit("take", id, p.ID)
	t.Emit("shot", s.ID, p.ID)
	return nil
}

// notExporting refuses to delete what an unfinished export still has to read.
func (t *T) notExporting(where string, arg any) error {
	return t.busy("An export that isn't finished uses this. Cancel the export or wait.",
		`SELECT COUNT(*) FROM exports x JOIN jobs j ON j.id=x.job_id, json_each(x.shots) e WHERE j.`+strings.TrimSpace(isOpen)+` AND `+where, arg)
}

// dropShots deletes the shots that a condition on the shots table selects, with their takes and finished jobs.
func (t *T) dropShots(projectID, where string, arg any) error {
	pick := `(SELECT id FROM shots WHERE ` + where + `)`
	if err := t.busy("Jobs that aren't finished use this. Cancel them or wait.", `SELECT COUNT(*) FROM jobs WHERE shot_id IN `+pick+` AND`+isOpen, arg); err != nil {
		return err
	}
	if err := t.notExporting(`json_extract(e.value, '$.shot_id') IN `+pick, arg); err != nil {
		return err
	}
	files, err := all(t, scanID, `SELECT media_id FROM takes WHERE media_id IS NOT NULL AND shot_id IN `+pick+` UNION SELECT voice_id FROM takes WHERE voice_id IS NOT NULL AND shot_id IN `+pick+
		` UNION SELECT sound_id FROM takes WHERE sound_id IS NOT NULL AND shot_id IN `+pick+` UNION SELECT upscaled_id FROM takes WHERE upscaled_id IS NOT NULL AND shot_id IN `+pick, arg)
	if err != nil {
		return err
	}
	if err := t.dropJobs(projectID, `shot_id IN `+pick, arg); err != nil {
		return err
	}
	if err := t.execAll(arg, `DELETE FROM takes WHERE shot_id IN `+pick, `DELETE FROM shot_refs WHERE shot_id IN `+pick, `DELETE FROM shots WHERE `+where); err != nil {
		return err
	}
	return t.dropFiles(files)
}

func (t *T) DeleteShot(id string) error {
	p, err := t.ShotProject(id)
	if err != nil {
		return err
	}
	if err := t.dropShots(p.ID, `id=?1`, id); err != nil {
		return err
	}
	t.Emit("shot", id, p.ID)
	return nil
}

// dropScenes works like dropShots. Writer jobs name their scene in their input.
func (t *T) dropScenes(projectID, where string, arg any) error {
	pick := `(SELECT id FROM scenes WHERE ` + where + `)`
	writes := `type='write' AND json_extract(input, '$.scene_id') IN ` + pick
	if err := t.busy("The writer is still working on this. Cancel its job or wait.", `SELECT COUNT(*) FROM jobs WHERE `+writes+` AND`+isOpen, arg); err != nil {
		return err
	}
	if err := t.dropShots(projectID, `scene_id IN `+pick, arg); err != nil {
		return err
	}
	if err := t.dropJobs(projectID, writes, arg); err != nil {
		return err
	}
	return t.exec(`DELETE FROM scenes WHERE `+where, arg)
}

func (t *T) DeleteScene(id string) error {
	p, err := t.SceneProject(id)
	if err != nil {
		return err
	}
	if err := t.dropScenes(p.ID, `id=?1`, id); err != nil {
		return err
	}
	t.Emit("scene", id, p.ID)
	t.Emit("shot", id, p.ID) // library items count the shots that use them
	return nil
}

func (t *T) DeleteEpisode(id string) error {
	e, err := t.Episode(id)
	if err != nil {
		return err
	}
	xs, err := t.Exports(id)
	if err != nil {
		return err
	}
	if err := t.dropPosting(e); err != nil {
		return err
	}
	if err := t.dropFinish(e); err != nil {
		return err
	}
	files := []string{}
	for _, x := range xs {
		if x.Status == domain.ExportWorking {
			return domain.Busy("An export of this episode isn't finished. Cancel it or wait.")
		}
		for _, f := range []*domain.AssetFile{x.Media, x.Subtitles} {
			if f != nil {
				files = append(files, f.ID)
			}
		}
	}
	tracks, err := t.MusicOf(id)
	if err != nil {
		return err
	}
	if err := t.exec(`DELETE FROM exports WHERE episode_id=?`, id); err != nil {
		return err
	}
	for _, x := range xs {
		if err := t.dropJobs(e.ProjectID, `id=?1`, x.JobID); err != nil {
			return err
		}
	}
	if err := t.dropFiles(files); err != nil {
		return err
	}
	for _, m := range tracks {
		if err := t.DeleteMusic(m.ID); err != nil {
			return err
		}
	}
	if err := t.dropScenes(e.ProjectID, `episode_id=?1`, id); err != nil {
		return err
	}
	if err := t.exec(`DELETE FROM episodes WHERE id=?`, id); err != nil {
		return err
	}
	t.Emit("episode", id, e.ProjectID)
	t.Emit("shot", id, e.ProjectID)
	return nil
}

func (t *T) DeleteItem(id string) error {
	i, err := t.Item(id)
	if err != nil {
		return err
	}
	used, err := all(t, scanID, `SELECT s.title FROM shot_refs r JOIN shots s ON s.id=r.shot_id WHERE r.item_id=? ORDER BY s.title`, id)
	if err != nil {
		return err
	}
	if len(used) > 0 {
		return domain.Busy("%s is pinned in %s. Remove it there first.", i.Name, FirstFew(used))
	}
	kids, err := all(t, scanID, `SELECT name FROM items WHERE parent_id=? ORDER BY name`, id)
	if err != nil {
		return err
	}
	if len(kids) > 0 {
		return domain.Busy("%s still has items of its own: %s. Delete or move them first.", i.Name, FirstFew(kids))
	}
	if err := t.busy("This item has jobs that aren't finished. Cancel them or wait.", `SELECT COUNT(*) FROM jobs WHERE item_id=? AND`+isOpen, id); err != nil {
		return err
	}
	const mine = `(SELECT id FROM versions WHERE item_id=?1)`
	files, err := all(t, scanID, `SELECT DISTINCT file_id FROM version_files WHERE version_id IN `+mine, id)
	if err != nil {
		return err
	}
	if err := t.dropJobs(i.ProjectID, `item_id=?1`, id); err != nil {
		return err
	}
	if err := t.execAll(id, `DELETE FROM version_files WHERE version_id IN `+mine, `DELETE FROM versions WHERE item_id=?`, `DELETE FROM items WHERE id=?`); err != nil {
		return err
	}
	t.Emit("item", id, i.ProjectID)
	return t.dropFiles(files)
}

// DeleteProject moves the whole project folder to the trash. confirm must be the project's slug.
func (t *T) DeleteProject(id, confirm string) error {
	p, err := t.Project(id)
	if err != nil {
		return err
	}
	if confirm != p.Slug {
		return domain.Bad("Add ?confirm=%s to delete this project and everything in it.", p.Slug)
	}
	if err := t.busy("This project has jobs that aren't finished. Cancel them or wait.", `SELECT COUNT(*) FROM jobs WHERE project_id=? AND`+isOpen, id); err != nil {
		return err
	}
	const eps, scs, shs = `(SELECT id FROM episodes WHERE project_id=?1)`, `(SELECT c.id FROM scenes c JOIN episodes e ON e.id=c.episode_id WHERE e.project_id=?1)`,
		`(SELECT s.id FROM shots s JOIN scenes c ON c.id=s.scene_id JOIN episodes e ON e.id=c.episode_id WHERE e.project_id=?1)`
	const its = `(SELECT id FROM items WHERE project_id=?1)`
	if err := t.execAll(id,
		`DELETE FROM exports WHERE episode_id IN `+eps,
		`DELETE FROM music WHERE episode_id IN `+eps,
		`DELETE FROM postings WHERE episode_id IN `+eps,
		`DELETE FROM takes WHERE shot_id IN `+shs,
		`DELETE FROM shot_refs WHERE shot_id IN `+shs,
		`DELETE FROM shots WHERE scene_id IN `+scs,
		`DELETE FROM scenes WHERE episode_id IN `+eps,
		`DELETE FROM episodes WHERE project_id=?1`,
		`DELETE FROM messages WHERE project_id=?1`,
		`DELETE FROM version_files WHERE version_id IN (SELECT id FROM versions WHERE item_id IN `+its+`)`,
		`DELETE FROM versions WHERE item_id IN `+its,
		`UPDATE items SET parent_id=NULL WHERE project_id=?1`,
		`DELETE FROM items WHERE project_id=?1`,
		`DELETE FROM files WHERE project_id=?1`,
		`DELETE FROM overrides WHERE project_id=?1`,
	); err != nil {
		return err
	}
	if err := t.dropJobs("", `project_id=?1`, id); err != nil {
		return err
	}
	if err := t.exec(`DELETE FROM projects WHERE id=?`, id); err != nil {
		return err
	}
	t.events = append(t.events, domain.Event{Type: "project", ID: id, ProjectID: &id}) // not Emit: there is no project.json to refresh
	t.AfterCommit(func() {
		t.s.snap.Lock() // a project.json that is being written now must move too
		defer t.s.snap.Unlock()
		t.s.moveToTrash([]string{"projects/" + p.Slug})
	})
	return nil
}

// FirstFew lists names in a message without letting it grow too long.
func FirstFew(names []string) string {
	const n = 3
	if len(names) > n {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:n], ", "), len(names)-n)
	}
	if len(names) == 1 {
		return names[0]
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " and " + names[last]
}
