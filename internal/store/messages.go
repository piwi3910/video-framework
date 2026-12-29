package store

import (
	"database/sql"
	"encoding/json"

	"github.com/piwi3910/video-framework/internal/domain"
)

const messageCols = `id, project_id, agent, target, target_id, author, text, picture_id, marked_id, marks, changes, state, error, job_id, created_at`

func (t *T) messages(where string, args ...any) ([]domain.Message, error) {
	type row struct {
		m               domain.Message
		picture, marked sql.NullString
	}
	rows, err := all(t, func(scan func(...any) error) (x row, err error) {
		var marks, changes, at string
		var job sql.NullString
		if err = scan(&x.m.ID, &x.m.ProjectID, &x.m.Agent, &x.m.Target, &x.m.TargetID, &x.m.Author, &x.m.Text, &x.picture, &x.marked, &marks, &changes, &x.m.State, &x.m.Error, &job, &at); err != nil {
			return
		}
		x.m.JobID, x.m.CreatedAt = ptr(job), parse(at)
		if err = json.Unmarshal([]byte(marks), &x.m.Marks); err != nil {
			return
		}
		err = json.Unmarshal([]byte(changes), &x.m.Changes)
		return
	}, `SELECT `+messageCols+` FROM messages WHERE `+where+` ORDER BY seq`, args...)
	if err != nil {
		return nil, err
	}
	out := []domain.Message{}
	for _, x := range rows {
		for _, p := range []struct {
			id sql.NullString
			to **domain.AssetFile
		}{{x.picture, &x.m.Picture}, {x.marked, &x.m.Marked}} {
			if p.id.Valid {
				f, err := t.File(p.id.String)
				if err != nil {
					return nil, err
				}
				*p.to = &f
			}
		}
		out = append(out, x.m)
	}
	return out, nil
}

// Thread is the conversation with one agent about one thing, oldest first.
func (t *T) Thread(agent, targetID string) ([]domain.Message, error) {
	return t.messages(`agent=? AND target_id=?`, agent, targetID)
}

func (t *T) Message(id string) (m domain.Message, err error) {
	ms, err := t.messages(`id=?`, id)
	if err == nil && len(ms) == 0 {
		err = domain.ErrNotFound
	}
	if err != nil {
		return
	}
	return ms[0], nil
}

func fileID(f *domain.AssetFile) any {
	if f == nil {
		return nil
	}
	return f.ID
}

func (t *T) AddMessage(m domain.Message) (domain.Message, error) {
	m.ID = NewID()
	if m.Marks == nil {
		m.Marks = []domain.Mark{}
	}
	if m.Changes == nil {
		m.Changes = []domain.Change{}
	}
	if err := t.exec(`INSERT INTO messages(`+messageCols+`, seq) SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,COALESCE(MAX(seq),0)+1 FROM messages`,
		m.ID, m.ProjectID, m.Agent, m.Target, m.TargetID, m.Author, m.Text, fileID(m.Picture), fileID(m.Marked), toJSON(m.Marks), toJSON(m.Changes), m.State, m.Error, m.JobID, now()); err != nil {
		return m, err
	}
	t.Emit("message", m.TargetID, m.ProjectID)
	return t.Message(m.ID)
}

// SaveMessage writes the fields that change while an agent answers and the user decides.
func (t *T) SaveMessage(m domain.Message) error {
	t.Emit("message", m.TargetID, m.ProjectID)
	return t.exec(`UPDATE messages SET text=?, changes=?, state=?, error=?, job_id=? WHERE id=?`, m.Text, toJSON(m.Changes), m.State, m.Error, m.JobID, m.ID)
}

// MoveShot gives a shot another place in its scene. The others close up behind it.
func (t *T) MoveShot(id string, to int) error {
	s, err := t.Shot(id)
	if err != nil {
		return err
	}
	ids, err := all(t, scanID, `SELECT id FROM shots WHERE scene_id=? AND id<>? ORDER BY number`, s.SceneID, id)
	if err != nil {
		return err
	}
	to = min(max(to, 1), len(ids)+1)
	ids = append(ids[:to-1:to-1], append([]string{id}, ids[to-1:]...)...)
	if err := t.exec(`UPDATE shots SET number=-number WHERE scene_id=?`, s.SceneID); err != nil {
		return err
	}
	for n, x := range ids {
		if err := t.exec(`UPDATE shots SET number=? WHERE id=?`, n+1, x); err != nil {
			return err
		}
	}
	p, err := t.ShotProject(id)
	if err != nil {
		return err
	}
	t.Emit("shot", id, p.ID)
	return nil
}
