package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/piwi3910/video-framework/internal/domain"
)

// Posting is what an episode needs to go online, or nil when nobody made it yet.
func (t *T) Posting(episodeID string) (*domain.Posting, error) {
	var data, created string
	var cover, titled sql.NullString
	err := t.one(`SELECT data, cover_id, titled_id, created_at FROM postings WHERE episode_id=?`, []any{episodeID}, &data, &cover, &titled, &created)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := &domain.Posting{}
	if err := json.Unmarshal([]byte(data), p); err != nil {
		return nil, err
	}
	p.EpisodeID, p.CreatedAt = episodeID, parse(created)
	for id, to := range map[sql.NullString]**domain.AssetFile{cover: &p.Cover, titled: &p.Titled} {
		if id.Valid {
			f, err := t.File(id.String)
			if err != nil {
				return nil, err
			}
			*to = &f
		}
	}
	return p, nil
}

// SavePosting replaces the kit. Pictures that nothing uses any more go to the trash.
func (t *T) SavePosting(p domain.Posting) error {
	e, err := t.Episode(p.EpisodeID)
	if err != nil {
		return err
	}
	old, err := t.Posting(p.EpisodeID)
	if err != nil {
		return err
	}
	ids := [2]any{}
	for i, f := range []*domain.AssetFile{p.Cover, p.Titled} {
		if f == nil {
			continue
		}
		ids[i] = f.ID
		if old != nil && (old.Cover != nil && old.Cover.ID == f.ID || old.Titled != nil && old.Titled.ID == f.ID) {
			continue
		}
		if err := t.InsertFile(e.ProjectID, *f); err != nil {
			return err
		}
	}
	p.Cover, p.Titled = nil, nil
	if err := t.exec(`INSERT INTO postings(episode_id, data, cover_id, titled_id, created_at) VALUES(?,?,?,?,?) ON CONFLICT(episode_id) DO UPDATE SET data=excluded.data, cover_id=excluded.cover_id, titled_id=excluded.titled_id, created_at=excluded.created_at`,
		p.EpisodeID, toJSON(p), ids[0], ids[1], now()); err != nil {
		return err
	}
	t.Emit("episode", e.ID, e.ProjectID)
	if old != nil {
		return t.DropUnused(old.Cover, old.Titled)
	}
	return nil
}

// dropPosting deletes the kit of an episode that is being deleted.
func (t *T) dropPosting(e domain.Episode) error {
	const jobs = `type='posting' AND json_extract(input, '$.episode_id')=?1`
	if err := t.busy("The posting kit isn't finished. Cancel its job or wait.", `SELECT COUNT(*) FROM jobs WHERE `+jobs+` AND`+isOpen, e.ID); err != nil {
		return err
	}
	old, err := t.Posting(e.ID)
	if err != nil {
		return err
	}
	if err := t.exec(`DELETE FROM postings WHERE episode_id=?`, e.ID); err != nil {
		return err
	}
	if err := t.dropJobs(e.ProjectID, jobs, e.ID); err != nil || old == nil {
		return err
	}
	return t.DropUnused(old.Cover, old.Titled)
}

func (t *T) PostingJob(episodeID string) (*domain.Job, error) {
	var id string
	err := t.one(`SELECT id FROM jobs WHERE type='posting' AND json_extract(input, '$.episode_id')=? ORDER BY seq DESC LIMIT 1`, []any{episodeID}, &id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	j, err := t.Job(id)
	return &j, err
}
