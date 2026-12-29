package store

import (
	"database/sql"
	"errors"

	"github.com/piwi3910/video-framework/internal/domain"
)

func (t *T) CreateMusic(m domain.Music) (domain.Music, error) {
	e, err := t.Episode(m.EpisodeID)
	if err != nil {
		return m, err
	}
	if err := t.exec(`INSERT INTO music(id, episode_id, job_id, number, brief, seconds, created_at) SELECT ?,?,?,COALESCE(MAX(number),0)+1,?,?,? FROM music WHERE episode_id=?`,
		m.ID, m.EpisodeID, m.JobID, m.Brief, m.Seconds, now(), m.EpisodeID); err != nil {
		return m, err
	}
	t.Emit("music", m.ID, e.ProjectID)
	return t.Music(m.ID)
}

func (t *T) Music(id string) (m domain.Music, err error) {
	var media sql.NullString
	var created, status string
	// When the job never ran because an earlier one failed, that one has the reason.
	if err = t.one(`SELECT m.id, m.episode_id, m.job_id, m.number, m.brief, m.caption, m.seconds, m.media_id, m.chosen, m.created_at, j.status,
			COALESCE((SELECT d.error FROM job_deps x JOIN jobs d ON d.id=x.dep_id WHERE x.job_id=j.id AND d.status IN ('failed','cancelled')), j.error)
		FROM music m JOIN jobs j ON j.id=m.job_id WHERE m.id=?`, []any{id},
		&m.ID, &m.EpisodeID, &m.JobID, &m.Number, &m.Brief, &m.Caption, &m.Seconds, &media, &m.Chosen, &created, &status, &m.Error); err != nil {
		return
	}
	m.CreatedAt = parse(created)
	switch status {
	case domain.JobSucceeded:
		m.Status = domain.MusicDone
	case domain.JobFailed, domain.JobCancelled:
		m.Status = domain.MusicError
	default:
		m.Status, m.Error = domain.MusicWorking, ""
	}
	if media.Valid {
		f, err := t.File(media.String)
		if err != nil {
			return m, err
		}
		m.Media = &f
	}
	return
}

// MusicOf lists an episode's tracks, newest first.
func (t *T) MusicOf(episodeID string) ([]domain.Music, error) {
	ids, err := all(t, scanID, `SELECT id FROM music WHERE episode_id=? ORDER BY number DESC`, episodeID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Music, len(ids))
	for i, id := range ids {
		if out[i], err = t.Music(id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ChosenMusic is the id of the track that exports use, or empty.
func (t *T) ChosenMusic(episodeID string) (id string, err error) {
	err = t.one(`SELECT id FROM music WHERE episode_id=? AND chosen=1`, []any{episodeID}, &id)
	if errors.Is(err, domain.ErrNotFound) {
		err = nil
	}
	return
}

func (t *T) SaveMusicCaption(id, caption string) error {
	return t.changeMusic(id, `UPDATE music SET caption=? WHERE id=?`, caption, id)
}

// FinishMusic saves the sound. The first track of an episode is chosen by itself.
func (t *T) FinishMusic(m domain.Music) error {
	e, err := t.Episode(m.EpisodeID)
	if err != nil {
		return err
	}
	if err := t.InsertFile(e.ProjectID, *m.Media); err != nil {
		return err
	}
	return t.changeMusic(m.ID, `UPDATE music SET media_id=?1, seconds=?2, chosen=NOT EXISTS(SELECT 1 FROM music WHERE episode_id=?3 AND chosen=1) WHERE id=?4`, m.Media.ID, m.Seconds, m.EpisodeID, m.ID)
}

func (t *T) ChooseMusic(id string) (domain.Music, error) {
	m, err := t.Music(id)
	if err != nil {
		return m, err
	}
	if m.Media == nil {
		return m, domain.Busy("This track has no sound yet.")
	}
	if err := t.changeMusic(id, `UPDATE music SET chosen=(id=?) WHERE episode_id=?`, id, m.EpisodeID); err != nil {
		return m, err
	}
	return t.Music(id)
}

// changeMusic runs one update and announces it. Exports may be outdated by it, so they refresh too.
func (t *T) changeMusic(id, q string, a ...any) error {
	m, err := t.Music(id)
	if err != nil {
		return err
	}
	e, err := t.Episode(m.EpisodeID)
	if err != nil {
		return err
	}
	t.Emit("music", id, e.ProjectID)
	return t.exec(q, a...)
}

func (t *T) DeleteMusic(id string) error {
	m, err := t.Music(id)
	if err != nil {
		return err
	}
	const jobs = `type IN ('score','music') AND json_extract(input, '$.music_id')=?1`
	if err := t.busy("This track isn't finished. Cancel its jobs or wait.", `SELECT COUNT(*) FROM jobs WHERE `+jobs+` AND`+isOpen, id); err != nil {
		return err
	}
	if err := t.busy("An export that isn't finished uses this track. Cancel the export or wait.", `SELECT COUNT(*) FROM exports x JOIN jobs j ON j.id=x.job_id WHERE x.music_id=? AND j.status IN ('waiting','ready','running','paused')`, id); err != nil {
		return err
	}
	e, err := t.Episode(m.EpisodeID)
	if err != nil {
		return err
	}
	if err := t.exec(`DELETE FROM music WHERE id=?`, id); err != nil {
		return err
	}
	if err := t.dropJobs(e.ProjectID, jobs, id); err != nil {
		return err
	}
	if m.Media != nil {
		if err := t.dropFiles([]string{m.Media.ID}); err != nil {
			return err
		}
	}
	t.Emit("music", id, e.ProjectID)
	return nil
}

// StepOutput is what the newest finished job of a type found out about a take, or null.
func (t *T) StepOutput(takeID, typ string) ([]byte, error) {
	out := "null"
	err := t.one(`SELECT output FROM jobs WHERE take_id=? AND type=? AND status='succeeded' ORDER BY seq DESC LIMIT 1`, []any{takeID, typ}, &out)
	if errors.Is(err, domain.ErrNotFound) {
		err = nil
	}
	return []byte(out), err
}
