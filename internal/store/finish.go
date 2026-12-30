package store

import (
	"encoding/json"
	"errors"

	"github.com/piwi3910/video-framework/internal/domain"
)

// Finish reads the state of an episode that finishes itself, or false when that never started. What it holds
// beyond the public part belongs to the pipeline.
func (t *T) Finish(episodeID string, into any) (bool, error) {
	var data string
	err := t.one(`SELECT data FROM finishes WHERE episode_id=?`, []any{episodeID}, &data)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(data), into)
}

func (t *T) SaveFinish(episodeID, status string, state any) error {
	e, err := t.Episode(episodeID)
	if err != nil {
		return err
	}
	t.Emit("episode", e.ID, e.ProjectID)
	return t.exec(`INSERT INTO finishes(episode_id, status, data) VALUES(?,?,?) ON CONFLICT(episode_id) DO UPDATE SET status=excluded.status, data=excluded.data`, episodeID, status, toJSON(state))
}

// Finishing lists the episodes that are being finished now.
func (t *T) Finishing() ([]string, error) {
	return all(t, scanID, `SELECT episode_id FROM finishes WHERE status=?`, domain.FinishWorking)
}

// dropFinish deletes what belongs to finishing an episode that is being deleted.
func (t *T) dropFinish(e domain.Episode) error {
	const jobs = `type IN ('continuity','film_check') AND json_extract(input, '$.episode_id')=?1`
	if err := t.busy("The episode is being checked. Cancel that job or wait.", `SELECT COUNT(*) FROM jobs WHERE `+jobs+` AND`+isOpen, e.ID); err != nil {
		return err
	}
	if err := t.exec(`DELETE FROM finishes WHERE episode_id=?`, e.ID); err != nil {
		return err
	}
	return t.dropJobs(e.ProjectID, jobs, e.ID)
}

// OpenShotJobs counts what is still being done for a shot.
func (t *T) OpenShotJobs(shotID string) (n int, err error) {
	err = t.one(`SELECT COUNT(*) FROM jobs WHERE shot_id=? AND`+isOpen, []any{shotID}, &n)
	return
}
