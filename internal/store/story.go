package store

import (
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/piwi3910/video-framework/internal/domain"
)

func scanEpisode(scan func(...any) error) (e domain.Episode, err error) {
	return e, scan(&e.ID, &e.ProjectID, &e.Number, &e.Title, &e.Synopsis)
}
func scanScene(scan func(...any) error) (s domain.Scene, err error) {
	return s, scan(&s.ID, &s.EpisodeID, &s.Number, &s.Title, &s.Description)
}

func (t *T) Episodes(projectID string) ([]domain.Episode, error) {
	return all(t, scanEpisode, `SELECT id, project_id, number, title, synopsis FROM episodes WHERE project_id=? ORDER BY number`, projectID)
}

func (t *T) Episode(id string) (e domain.Episode, err error) {
	err = t.one(`SELECT id, project_id, number, title, synopsis FROM episodes WHERE id=?`, []any{id}, &e.ID, &e.ProjectID, &e.Number, &e.Title, &e.Synopsis)
	return
}

func (t *T) SaveEpisode(e domain.Episode) (domain.Episode, error) {
	if strings.TrimSpace(e.Title) == "" {
		return e, domain.Bad("An episode needs a title.")
	}
	var err error
	if e.ID == "" {
		if _, err = t.Project(e.ProjectID); err != nil {
			return e, err
		}
		e.ID = NewID()
		if err = t.one(`SELECT COALESCE(MAX(number),0)+1 FROM episodes WHERE project_id=?`, []any{e.ProjectID}, &e.Number); err != nil {
			return e, err
		}
		err = t.exec(`INSERT INTO episodes(id, project_id, number, title, synopsis) VALUES(?,?,?,?,?)`, e.ID, e.ProjectID, e.Number, e.Title, e.Synopsis)
	} else {
		err = t.exec(`UPDATE episodes SET title=?, synopsis=? WHERE id=?`, e.Title, e.Synopsis, e.ID)
	}
	t.Emit("episode", e.ID, e.ProjectID)
	return e, err
}

func (t *T) Scenes(episodeID string) ([]domain.Scene, error) {
	return all(t, scanScene, `SELECT id, episode_id, number, title, description FROM scenes WHERE episode_id=? ORDER BY number`, episodeID)
}

func (t *T) Scene(id string) (s domain.Scene, err error) {
	err = t.one(`SELECT id, episode_id, number, title, description FROM scenes WHERE id=?`, []any{id}, &s.ID, &s.EpisodeID, &s.Number, &s.Title, &s.Description)
	return
}

func (t *T) SaveScene(s domain.Scene) (domain.Scene, error) {
	if strings.TrimSpace(s.Title) == "" {
		return s, domain.Bad("A scene needs a title.")
	}
	e, err := t.Episode(s.EpisodeID)
	if err != nil {
		return s, err
	}
	if s.ID == "" {
		s.ID = NewID()
		if err = t.one(`SELECT COALESCE(MAX(number),0)+1 FROM scenes WHERE episode_id=?`, []any{s.EpisodeID}, &s.Number); err != nil {
			return s, err
		}
		err = t.exec(`INSERT INTO scenes(id, episode_id, number, title, description) VALUES(?,?,?,?,?)`, s.ID, s.EpisodeID, s.Number, s.Title, s.Description)
	} else {
		err = t.exec(`UPDATE scenes SET title=?, description=? WHERE id=?`, s.Title, s.Description, s.ID)
	}
	t.Emit("scene", s.ID, e.ProjectID)
	return s, err
}

func (t *T) SceneProject(sceneID string) (p domain.Project, err error) {
	var id string
	if err = t.one(`SELECT e.project_id FROM scenes s JOIN episodes e ON e.id=s.episode_id WHERE s.id=?`, []any{sceneID}, &id); err != nil {
		return
	}
	return t.Project(id)
}

func (t *T) ShotProject(shotID string) (p domain.Project, err error) {
	var scene string
	if err = t.one(`SELECT scene_id FROM shots WHERE id=?`, []any{shotID}, &scene); err != nil {
		return
	}
	return t.SceneProject(scene)
}

func (t *T) Shots(sceneID string) ([]domain.Shot, error) {
	ids, err := all(t, scanID, `SELECT id FROM shots WHERE scene_id=? ORDER BY number`, sceneID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Shot, len(ids))
	for i, id := range ids {
		if out[i], err = t.Shot(id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t *T) Shot(id string) (s domain.Shot, err error) {
	var spec string
	var appr sql.NullString
	if err = t.one(`SELECT id, scene_id, (SELECT episode_id FROM scenes WHERE scenes.id=shots.scene_id), number, title, spec, status, approved_take_id FROM shots WHERE id=?`, []any{id}, &s.ID, &s.SceneID, &s.EpisodeID, &s.Number, &s.Title, &spec, &s.Status, &appr); err != nil {
		return
	}
	s.ApprovedTakeID = ptr(appr)
	if err = json.Unmarshal([]byte(spec), &s.Spec); err != nil {
		return
	}
	// The newest approved version of each item decides whether the pin is outdated.
	s.Refs, err = all(t, func(scan func(...any) error) (r domain.ShotRef, err error) {
		return r, scan(&r.ItemID, &r.VersionID, &r.ItemName, &r.Kind, &r.VersionNumber, &r.Outdated)
	}, `SELECT r.item_id, r.version_id, i.name, i.kind, v.number, v.number < (SELECT MAX(number) FROM versions x WHERE x.item_id=i.id AND x.status='approved')
		FROM shot_refs r JOIN items i ON i.id=r.item_id JOIN versions v ON v.id=r.version_id WHERE r.shot_id=? ORDER BY r.pos`, id)
	if err != nil {
		return
	}
	takes, err := t.Takes(id)
	if err != nil {
		return
	}
	s.TakeCount = len(takes)
	if len(takes) > 0 {
		s.LatestTake = &takes[0]
	}
	return
}

func checkSpec(s *domain.ShotSpec) error {
	if n := len(s.Cuts); n == 1 || n > 6 {
		return domain.Bad("A shot has 2 to 6 cuts, or none.")
	} else if n > 0 {
		s.DurationS = 0
		for i, c := range s.Cuts {
			if strings.TrimSpace(c.Action) == "" {
				return domain.Bad("Describe what happens in cut %d.", i+1)
			}
			if c.Seconds < 1.5 || c.Seconds > 10 {
				return domain.Bad("Cut %d lasts %g seconds. A cut lasts 1.5 to 10 seconds.", i+1, c.Seconds)
			}
			s.DurationS += c.Seconds
		}
		s.DurationS = max(s.DurationS, 4)
	}
	last := 0
	for i := range s.Dialogue {
		c := &s.Dialogue[i].Cut
		if len(s.Cuts) == 0 {
			*c = 0
			continue
		}
		if *c = max(*c, 1, last); *c > len(s.Cuts) { // lines are said in order
			return domain.Bad("Line %d belongs to cut %d, which doesn't exist.", i+1, *c)
		}
		last = *c
	}
	if s.DurationS == 0 {
		s.DurationS = 5
	}
	if s.DurationS < 4 || s.DurationS > 15 {
		return domain.Bad("A shot lasts 4 to 15 seconds.")
	}
	if s.Dialogue == nil {
		s.Dialogue = []domain.DialogueLine{}
	}
	for _, d := range s.Dialogue {
		if strings.TrimSpace(d.Line) == "" {
			return domain.Bad("A dialogue line is empty.")
		}
	}
	return nil
}

func (t *T) CreateShot(sceneID, title string, spec domain.ShotSpec, itemIDs []string) (s domain.Shot, err error) {
	p, err := t.SceneProject(sceneID)
	if err != nil {
		return
	}
	if strings.TrimSpace(title) == "" {
		return s, domain.Bad("A shot needs a title.")
	}
	if err = checkSpec(&spec); err != nil {
		return
	}
	id := NewID()
	if err = t.exec(`INSERT INTO shots(id, scene_id, number, title, spec, status) SELECT ?, ?, COALESCE(MAX(number),0)+1, ?, ?, 'draft' FROM shots WHERE scene_id=?`, id, sceneID, title, toJSON(spec), sceneID); err != nil {
		return
	}
	if err = t.pin(p.ID, id, itemIDs, true); err != nil {
		return
	}
	if err = t.checkSpeakers(id, spec); err != nil {
		return
	}
	t.Emit("shot", id, p.ID)
	return t.Shot(id)
}

// pin links items to a shot. An item that is already there keeps its version unless newest is set:
// only the user decides when a shot moves to a newer version.
func (t *T) pin(projectID, shotID string, itemIDs []string, newest bool) error {
	have := map[string]string{}
	if !newest {
		type kv struct{ item, version string }
		old, err := all(t, func(sc func(...any) error) (x kv, err error) { return x, sc(&x.item, &x.version) }, `SELECT item_id, version_id FROM shot_refs WHERE shot_id=?`, shotID)
		if err != nil {
			return err
		}
		for _, x := range old {
			have[x.item] = x.version
		}
	}
	if err := t.exec(`DELETE FROM shot_refs WHERE shot_id=?`, shotID); err != nil {
		return err
	}
	seen := map[string]bool{}
	for n, id := range itemIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		i, err := t.Item(id)
		if err != nil || i.ProjectID != projectID {
			return domain.Bad("An item is not in this project's library.")
		}
		if i.Approved == nil {
			return domain.Bad("Approve %s in the library before you use it in a shot.", i.Name)
		}
		v := i.Approved.ID
		if have[id] != "" {
			v = have[id]
		}
		if err := t.exec(`INSERT INTO shot_refs(shot_id, item_id, version_id, pos) VALUES(?,?,?,?)`, shotID, id, v, n); err != nil {
			return err
		}
	}
	return nil
}

func (t *T) checkSpeakers(shotID string, spec domain.ShotSpec) error {
	for _, d := range spec.Dialogue {
		var c int
		if err := t.one(`SELECT COUNT(*) FROM shot_refs r JOIN items i ON i.id=r.item_id WHERE r.shot_id=? AND r.item_id=? AND i.kind='character'`, []any{shotID, d.SpeakerItemID}, &c); err != nil {
			return err
		}
		if c == 0 {
			return domain.Bad("The speaker of %q must be a character in this shot.", d.Line)
		}
	}
	return nil
}

type ShotPatch struct {
	Title   *string          `json:"title"`
	Spec    *domain.ShotSpec `json:"spec"`
	ItemIDs *[]string        `json:"item_ids"`
	Newest  bool             `json:"-"` // also move the items it already has to their newest approved version
}

func (t *T) UpdateShot(id string, p ShotPatch) (domain.Shot, error) {
	s, err := t.Shot(id)
	if err != nil {
		return s, err
	}
	if s.Status == domain.ShotWorking {
		return s, domain.Busy("This shot is working. Cancel its jobs or wait before you change it.")
	}
	proj, err := t.ShotProject(id)
	if err != nil {
		return s, err
	}
	if p.Title != nil {
		if strings.TrimSpace(*p.Title) == "" {
			return s, domain.Bad("A shot needs a title.")
		}
		s.Title = *p.Title
	}
	if p.Spec != nil {
		if err := checkSpec(p.Spec); err != nil {
			return s, err
		}
		s.Spec = *p.Spec
	}
	if err := t.exec(`UPDATE shots SET title=?, spec=? WHERE id=?`, s.Title, toJSON(s.Spec), id); err != nil {
		return s, err
	}
	if p.ItemIDs != nil {
		if err := t.pin(proj.ID, id, *p.ItemIDs, p.Newest); err != nil {
			return s, err
		}
	}
	if err := t.checkSpeakers(id, s.Spec); err != nil {
		return s, err
	}
	t.Emit("shot", id, proj.ID)
	return t.Shot(id)
}

func (t *T) SetShotStatus(id, status string, approvedTake *string) error {
	p, err := t.ShotProject(id)
	if err != nil {
		return err
	}
	t.Emit("shot", id, p.ID)
	return t.exec(`UPDATE shots SET status=?, approved_take_id=? WHERE id=?`, status, approvedTake, id)
}

func (t *T) Takes(shotID string) ([]domain.Take, error) {
	ids, err := all(t, scanID, `SELECT id FROM takes WHERE shot_id=? ORDER BY number DESC`, shotID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Take, len(ids))
	for i, id := range ids {
		if out[i], err = t.Take(id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t *T) Take(id string) (k domain.Take, err error) {
	var spec, find, c string
	var media, voice, sound, upscaled sql.NullString
	if err = t.one(`SELECT id, shot_id, number, round, status, prompt, seed, change, spec, media_id, findings, created_at, quality, voice_id, sound_id, upscaled_id FROM takes WHERE id=?`, []any{id},
		&k.ID, &k.ShotID, &k.Number, &k.Round, &k.Status, &k.Prompt, &k.Seed, &k.Change, &spec, &media, &find, &c, &k.Quality, &voice, &sound, &upscaled); err != nil {
		return
	}
	k.CreatedAt = parse(c)
	if err = json.Unmarshal([]byte(spec), &k.Spec); err != nil {
		return
	}
	if err = json.Unmarshal([]byte(find), &k.Findings); err != nil {
		return
	}
	if media.Valid {
		f, err := t.File(media.String)
		if err != nil {
			return k, err
		}
		k.Media = &f
	}
	for _, x := range []struct {
		id sql.NullString
		to **domain.AssetFile
	}{{voice, &k.Voice}, {sound, &k.Sound}, {upscaled, &k.Upscaled}} {
		if x.id.Valid {
			f, err := t.File(x.id.String)
			if err != nil {
				return k, err
			}
			*x.to = &f
		}
	}
	return
}

func (t *T) CreateTake(k domain.Take) (domain.Take, error) {
	p, err := t.ShotProject(k.ShotID)
	if err != nil {
		return k, err
	}
	k.ID = NewID()
	if k.Quality == "" {
		k.Quality = domain.QualityFinal
	}
	if err := t.exec(`INSERT INTO takes(id, shot_id, number, round, status, prompt, seed, change, spec, findings, created_at, quality) SELECT ?, ?, COALESCE(MAX(number),0)+1, ?, ?, '', ?, ?, ?, '[]', ?, ? FROM takes WHERE shot_id=?`,
		k.ID, k.ShotID, k.Round, domain.TakeGenerating, k.Seed, k.Change, toJSON(k.Spec), now(), k.Quality, k.ShotID); err != nil {
		return k, err
	}
	t.Emit("take", k.ID, p.ID)
	return t.Take(k.ID)
}

// SaveTake writes the fields that change while a take is made and reviewed.
func (t *T) SaveTake(k domain.Take) error {
	p, err := t.ShotProject(k.ShotID)
	if err != nil {
		return err
	}
	var media any
	if k.Media != nil {
		media = k.Media.ID
	}
	if k.Findings == nil {
		k.Findings = []domain.Finding{}
	}
	t.Emit("take", k.ID, p.ID)
	t.Emit("shot", k.ShotID, p.ID)
	return t.exec(`UPDATE takes SET status=?, prompt=?, media_id=?, voice_id=?, sound_id=?, upscaled_id=?, findings=? WHERE id=?`, k.Status, k.Prompt, media, fileID(k.Voice), fileID(k.Sound), fileID(k.Upscaled), toJSON(k.Findings), k.ID)
}

func SameSpec(a, b domain.ShotSpec) bool { return toJSON(a) == toJSON(b) }

// OtherTakesOpen reports whether another take of the shot is still being made.
func (t *T) OtherTakesOpen(shotID, takeID string) (bool, error) {
	var n int
	err := t.one(`SELECT COUNT(*) FROM jobs WHERE shot_id=? AND take_id<>? AND type NOT IN ('upscale','resound') AND`+isOpen, []any{shotID, takeID}, &n)
	return n > 0, err
}
