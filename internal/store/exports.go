package store

import (
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/piwi3910/video-framework/internal/domain"
)

const exportSchema = `
CREATE TABLE IF NOT EXISTS exports(id TEXT PRIMARY KEY, episode_id TEXT NOT NULL REFERENCES episodes(id), job_id TEXT NOT NULL REFERENCES jobs(id), number INTEGER NOT NULL, include_unapproved INTEGER NOT NULL, shots TEXT NOT NULL, missing TEXT NOT NULL, duration_s REAL NOT NULL, media_id TEXT REFERENCES files(id), created_at TEXT NOT NULL, UNIQUE(episode_id, number));
`

// EpisodeShot is a shot in playing order with the take an export would use.
type EpisodeShot struct {
	ShotID, Title string
	Scene, Number int
	Approved      bool
	TakeID        string // the approved take, else the newest one with media, else empty
}

func (t *T) EpisodeShots(episodeID string) ([]EpisodeShot, error) {
	return all(t, func(scan func(...any) error) (x EpisodeShot, err error) {
		return x, scan(&x.ShotID, &x.Title, &x.Scene, &x.Number, &x.Approved, &x.TakeID)
	}, `SELECT s.id, s.title, c.number, s.number, s.approved_take_id IS NOT NULL,
			COALESCE(s.approved_take_id, (SELECT k.id FROM takes k WHERE k.shot_id=s.id AND k.media_id IS NOT NULL ORDER BY k.number DESC LIMIT 1), '')
		FROM shots s JOIN scenes c ON c.id=s.scene_id WHERE c.episode_id=? ORDER BY c.number, s.number`, episodeID)
}

func (t *T) CreateExport(x domain.Export) (domain.Export, error) {
	e, err := t.Episode(x.EpisodeID)
	if err != nil {
		return x, err
	}
	if err := t.exec(`INSERT INTO exports(id, episode_id, job_id, number, include_unapproved, shots, missing, duration_s, captions, music_id, created_at) SELECT ?,?,?,COALESCE(MAX(number),0)+1,?,?,?,?,?,?,? FROM exports WHERE episode_id=?`,
		x.ID, x.EpisodeID, x.JobID, x.IncludeUnapproved, toJSON(x.Shots), toJSON(x.Missing), x.DurationS, x.Captions, x.MusicID, now(), x.EpisodeID); err != nil {
		return x, err
	}
	t.Emit("export", x.ID, e.ProjectID)
	return t.Export(x.ID)
}

// FinishExport saves the video and the real length of each shot.
func (t *T) FinishExport(x domain.Export) error {
	e, err := t.Episode(x.EpisodeID)
	if err != nil {
		return err
	}
	if err := t.InsertFile(e.ProjectID, *x.Media); err != nil {
		return err
	}
	var srt any
	if x.Subtitles != nil {
		if err := t.InsertFile(e.ProjectID, *x.Subtitles); err != nil {
			return err
		}
		srt = x.Subtitles.ID
	}
	t.Emit("export", x.ID, e.ProjectID)
	return t.exec(`UPDATE exports SET shots=?, duration_s=?, media_id=?, uncaptioned=?, subtitles_id=? WHERE id=?`, toJSON(x.Shots), x.DurationS, x.Media.ID, toJSON(x.Uncaptioned), srt, x.ID)
}

func (t *T) Export(id string) (x domain.Export, err error) {
	var shots, missing, uncaptioned, created, status string
	var media, srt sql.NullString
	if err = t.one(`SELECT x.id, x.episode_id, x.job_id, x.number, x.include_unapproved, x.shots, x.missing, x.duration_s, x.media_id, x.captions, x.uncaptioned, x.subtitles_id, x.music_id, x.created_at, j.status, j.error FROM exports x JOIN jobs j ON j.id=x.job_id WHERE x.id=?`, []any{id},
		&x.ID, &x.EpisodeID, &x.JobID, &x.Number, &x.IncludeUnapproved, &shots, &missing, &x.DurationS, &media, &x.Captions, &uncaptioned, &srt, &x.MusicID, &created, &status, &x.Error); err != nil {
		return
	}
	x.CreatedAt = parse(created)
	switch status { // the job is the only record of it, so a retry or a restart can't leave the two apart
	case domain.JobSucceeded:
		x.Status = domain.ExportDone
	case domain.JobFailed, domain.JobCancelled:
		x.Status = domain.ExportError
	default:
		x.Status, x.Error = domain.ExportWorking, ""
	}
	if err = json.Unmarshal([]byte(shots), &x.Shots); err != nil {
		return
	}
	if err = json.Unmarshal([]byte(missing), &x.Missing); err != nil {
		return
	}
	if err = json.Unmarshal([]byte(uncaptioned), &x.Uncaptioned); err != nil {
		return
	}
	if srt.Valid {
		f, err := t.File(srt.String)
		if err != nil {
			return x, err
		}
		x.Subtitles = &f
	}
	if media.Valid {
		f, err := t.File(media.String)
		if err != nil {
			return x, err
		}
		x.Media = &f
	}
	return
}

// Exports lists an episode's exports, newest first.
func (t *T) Exports(episodeID string) ([]domain.Export, error) {
	ids, err := all(t, scanID, `SELECT id FROM exports WHERE episode_id=? ORDER BY number DESC`, episodeID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Export, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	shots, err := t.EpisodeShots(episodeID)
	if err != nil {
		return nil, err
	}
	chosen, err := t.ChosenMusic(episodeID)
	if err != nil {
		return nil, err
	}
	current := true
	for i, id := range ids {
		if out[i], err = t.Export(id); err != nil {
			return nil, err
		}
		if !current {
			continue
		}
		would := []string{}
		for _, s := range shots {
			if s.TakeID != "" && (s.Approved || out[i].IncludeUnapproved) {
				would = append(would, s.TakeID)
			}
		}
		out[i].Outdated = !slices.EqualFunc(would, out[i].Shots, func(id string, s domain.ExportShot) bool { return id == s.TakeID }) ||
			out[i].MusicID != "" && out[i].MusicID != chosen
		current = out[i].Status != domain.ExportDone
	}
	return out, nil
}
