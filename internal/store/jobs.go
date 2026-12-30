package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
)

const jobCols = `id, project_id, shot_id, take_id, item_id, type, agent, title, status, priority, run_after, attempts, max_attempts, model_id, model_name, pool_id, progress, error, input, output, external_id, created_at, started_at, finished_at`

func scanJob(scan func(...any) error) (j domain.Job, err error) {
	var shot, take, item, agent, after, model, pool, started, finished sql.NullString
	var in, out, created string
	err = scan(&j.ID, &j.ProjectID, &shot, &take, &item, &j.Type, &agent, &j.Title, &j.Status, &j.Priority, &after, &j.Attempts, &j.MaxAttempts, &model, &j.ModelName, &pool, &j.Progress, &j.Error, &in, &out, &j.ExternalID, &created, &started, &finished)
	j.ShotID, j.TakeID, j.ItemID, j.Agent, j.ModelID, j.PoolID = ptr(shot), ptr(take), ptr(item), ptr(agent), ptr(model), ptr(pool)
	j.RunAfter, j.StartedAt, j.FinishedAt, j.CreatedAt = parseNull(after), parseNull(started), parseNull(finished), parse(created)
	j.Input, j.Output = []byte(in), []byte(out)
	return
}

func (t *T) withDeps(js []domain.Job) ([]domain.Job, error) {
	for i := range js {
		d, err := all(t, scanID, `SELECT dep_id FROM job_deps WHERE job_id=?`, js[i].ID)
		if err != nil {
			return nil, err
		}
		js[i].DependsOn = d
	}
	return js, nil
}

func (t *T) Job(id string) (domain.Job, error) {
	j, err := scanJob(t.tx.QueryRow(`SELECT `+jobCols+` FROM jobs WHERE id=?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return j, domain.ErrNotFound
	}
	if err != nil {
		return j, err
	}
	js, err := t.withDeps([]domain.Job{j})
	if err != nil {
		return j, err
	}
	return js[0], nil
}

type JobFilter struct {
	ProjectID, ShotID, ItemID, Status string
	Limit                             int
}

func (t *T) Jobs(f JobFilter) ([]domain.Job, error) {
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}
	js, err := all(t, scanJob, `SELECT `+jobCols+` FROM jobs WHERE (?1='' OR project_id=?1) AND (?2='' OR shot_id=?2) AND (?3='' OR status=?3) AND (?5='' OR item_id=?5) ORDER BY seq DESC LIMIT ?4`, f.ProjectID, f.ShotID, f.Status, f.Limit, f.ItemID)
	if err != nil {
		return nil, err
	}
	return t.withDeps(js)
}

// NewJob is what a caller has to say about a job.
type NewJob struct {
	ProjectID, ShotID, TakeID, ItemID string
	Type, Agent, Title                string
	Priority                          int
	RunAfter                          *time.Time
	DependsOn                         []string
	Input                             any
}

func nz(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (t *T) Enqueue(n NewJob) (domain.Job, error) {
	max := 1
	if n.Agent != "" {
		a, err := t.AgentFor(n.ProjectID, n.Agent)
		if err != nil {
			return domain.Job{}, err
		}
		max = a.MaxAttempts
	}
	id, status := NewID(), domain.JobReady
	if len(n.DependsOn) > 0 {
		status = domain.JobWaiting
	}
	err := t.exec(`INSERT INTO jobs(id, project_id, shot_id, take_id, item_id, type, agent, title, status, priority, run_after, max_attempts, input, seq, created_at) SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,COALESCE(MAX(seq),0)+1,? FROM jobs`,
		id, n.ProjectID, nz(n.ShotID), nz(n.TakeID), nz(n.ItemID), n.Type, nz(n.Agent), n.Title, status, n.Priority, stampPtr(n.RunAfter), max, toJSON(n.Input), now())
	if err != nil {
		return domain.Job{}, err
	}
	for _, d := range n.DependsOn {
		if err := t.exec(`INSERT INTO job_deps(job_id, dep_id) VALUES(?,?)`, id, d); err != nil {
			return domain.Job{}, err
		}
	}
	t.Emit("job", id, n.ProjectID)
	return t.Job(id)
}

// settle works out whether a job that isn't running may start.
func (t *T) settle(id string) error {
	var open int
	if err := t.one(`SELECT COUNT(*) FROM job_deps d JOIN jobs j ON j.id=d.dep_id WHERE d.job_id=? AND j.status<>'succeeded'`, []any{id}, &open); err != nil {
		return err
	}
	st := domain.JobReady
	if open > 0 {
		st = domain.JobWaiting
	}
	return t.setStatus(id, st)
}

func (t *T) setStatus(id, status string) error {
	var p string
	if err := t.one(`SELECT project_id FROM jobs WHERE id=?`, []any{id}, &p); err != nil {
		return err
	}
	t.Emit("job", id, p)
	return t.exec(`UPDATE jobs SET status=? WHERE id=?`, status, id)
}

func (t *T) dependents(id string) ([]string, error) {
	return all(t, scanID, `WITH RECURSIVE d(id) AS (SELECT job_id FROM job_deps WHERE dep_id=? UNION SELECT x.job_id FROM job_deps x JOIN d ON x.dep_id=d.id) SELECT id FROM d`, id)
}

const depFailed = "A job it depends on did not finish."

func (t *T) cancelDependents(id string) error {
	ids, err := t.dependents(id)
	if err != nil {
		return err
	}
	for _, d := range ids {
		j, err := t.Job(d)
		if err != nil {
			return err
		}
		if j.Status == domain.JobWaiting || j.Status == domain.JobReady || j.Status == domain.JobPaused {
			if err := t.exec(`UPDATE jobs SET error=?, finished_at=? WHERE id=?`, depFailed, now(), d); err != nil {
				return err
			}
			if err := t.setStatus(d, domain.JobCancelled); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *T) QueuePaused() (bool, error) {
	var c int
	err := t.one(`SELECT COUNT(*) FROM settings WHERE k='paused' AND v='1'`, nil, &c)
	return c > 0, err
}

func (t *T) SetQueuePaused(p bool) error {
	v := "0"
	if p {
		v = "1"
	}
	t.Emit("queue", "queue", "")
	return t.exec(`INSERT INTO settings(k, v) VALUES('paused', ?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, v)
}

func (t *T) QueueState() (q domain.QueueState, err error) {
	if q.Paused, err = t.QueuePaused(); err != nil {
		return
	}
	q.Counts = map[string]int{}
	for _, s := range domain.JobStatuses {
		q.Counts[s] = 0
	}
	type sc struct {
		s string
		n int
	}
	cs, err := all(t, func(scan func(...any) error) (x sc, err error) { return x, scan(&x.s, &x.n) }, `SELECT status, COUNT(*) FROM jobs GROUP BY status`)
	if err != nil {
		return
	}
	for _, c := range cs {
		q.Counts[c.s] = c.n
	}
	q.Pools, err = t.Pools()
	return
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// maxCodeJobs limits jobs that run plain code and use no model.
const maxCodeJobs = 8

// Claim starts the next job that may run, or returns nil.
// Order: priority, then a model that is already loaded, then age.
func (t *T) Claim() (*domain.Job, error) {
	if p, err := t.QueuePaused(); err != nil || p {
		return nil, err
	}
	js, err := all(t, scanJob, `SELECT `+jobCols+` FROM jobs WHERE status='ready' AND (run_after IS NULL OR run_after<=?) ORDER BY priority DESC, external_id='', seq`, now())
	if err != nil {
		return nil, err
	}
	pools, err := t.Pools()
	if err != nil {
		return nil, err
	}
	byID := map[string]domain.Pool{}
	for _, p := range pools {
		byID[p.ID] = p
	}
	var code int
	if err := t.one(`SELECT COUNT(*) FROM jobs WHERE status='running' AND pool_id IS NULL`, nil, &code); err != nil {
		return nil, err
	}
	type key struct{ project, role, model string }
	cache := map[key]*domain.Model{}
	var best *domain.Job
	var model *domain.Model
	warm := false
	for i := range js {
		j := &js[i]
		if best != nil && j.Priority < best.Priority {
			break
		}
		if j.Agent == nil {
			if best == nil && code < maxCodeJobs {
				best, model, warm = j, nil, true
			}
			continue
		}
		var want struct {
			Model string `json:"use_model"`
		}
		if err := json.Unmarshal(j.Input, &want); err != nil {
			return nil, err
		}
		k := key{j.ProjectID, *j.Agent, want.Model}
		m, ok := cache[k]
		if !ok {
			a, err := t.AgentFor(k.project, k.role)
			if err != nil {
				return nil, err
			}
			if k.model != "" { // a trial of another model
				a.ModelID = &k.model
			}
			if a.ModelID != nil {
				x, err := t.Model(*a.ModelID)
				if err != nil {
					return nil, err
				}
				if x.Enabled {
					m = &x
				}
			}
			cache[k] = m
		}
		if m == nil {
			msg := fmt.Sprintf("Waiting: the %s agent has no enabled model. Choose one under Agents and models.", AgentDefaults[*j.Agent].Name)
			if j.Error != msg {
				t.Emit("job", j.ID, j.ProjectID)
				if err := t.exec(`UPDATE jobs SET error=? WHERE id=?`, msg, j.ID); err != nil {
					return nil, err
				}
			}
			continue
		}
		for _, r := range m.Places() {
			p := byID[r.PoolID]
			if p.Running >= p.Slots || p.Problem != "" {
				continue
			}
			// A render that was already sent to a server is collected there, not started again elsewhere.
			sent := j.ExternalID != "" && j.PoolID != nil && j.ModelID != nil && *j.ModelID == m.ID
			if _, there := m.At(deref(j.PoolID)); sent && there && *j.PoolID != p.ID && byID[*j.PoolID].Problem == "" {
				continue
			}
			isWarm := p.LoadedModelID != nil && *p.LoadedModelID == m.ID
			if best == nil || (!warm && isWarm) {
				at, _ := m.At(p.ID)
				best, model, warm = j, &at, isWarm
			}
		}
		if warm {
			break
		}
	}
	if best == nil {
		return nil, nil
	}
	if model == nil {
		err = t.exec(`UPDATE jobs SET status='running', attempts=attempts+1, started_at=?, finished_at=NULL, progress=0, error='' WHERE id=?`, now(), best.ID)
	} else {
		if err = t.exec(`UPDATE pools SET loaded_model_id=? WHERE id=?`, model.ID, model.PoolID); err != nil {
			return nil, err
		}
		// A render that was already sent to the same model server can be picked up again.
		ext := best.ExternalID
		if deref(best.ModelID) != model.ID || deref(best.PoolID) != model.PoolID {
			ext = ""
		}
		err = t.exec(`UPDATE jobs SET status='running', attempts=attempts+1, started_at=?, finished_at=NULL, progress=0, error='', model_id=?, model_name=?, pool_id=?, external_id=? WHERE id=?`, now(), model.ID, model.Name, model.PoolID, ext, best.ID)
	}
	if err != nil {
		return nil, err
	}
	t.Emit("job", best.ID, best.ProjectID)
	t.Emit("queue", "queue", "")
	j, err := t.Job(best.ID)
	return &j, err
}

func (t *T) Progress(id string, p float64, externalID string) error {
	var proj string
	if err := t.one(`SELECT project_id FROM jobs WHERE id=? AND status='running'`, []any{id}, &proj); err != nil {
		return err
	}
	t.Emit("job", id, proj)
	return t.exec(`UPDATE jobs SET progress=MAX(progress, ?), external_id=CASE WHEN ?='' THEN external_id ELSE ? END WHERE id=?`, p, externalID, externalID, id)
}

// Owns reports whether this attempt is still the live one. A cancelled job must not write its result.
func (t *T) Owns(id string, attempt int) (bool, error) {
	var c int
	err := t.one(`SELECT COUNT(*) FROM jobs WHERE id=? AND status='running' AND attempts=?`, []any{id, attempt}, &c)
	return c > 0, err
}

func (t *T) Succeed(id string, output any) error {
	if err := t.exec(`UPDATE jobs SET output=?, progress=1, finished_at=?, error='', external_id='' WHERE id=?`, toJSON(output), now(), id); err != nil {
		return err
	}
	if err := t.setStatus(id, domain.JobSucceeded); err != nil {
		return err
	}
	deps, err := all(t, scanID, `SELECT d.job_id FROM job_deps d JOIN jobs j ON j.id=d.job_id WHERE d.dep_id=? AND j.status='waiting'`, id)
	if err != nil {
		return err
	}
	for _, d := range deps {
		if err := t.settle(d); err != nil {
			return err
		}
	}
	t.Emit("queue", "queue", "")
	return nil
}

// Fail records an error. It returns true when no attempts are left.
func (t *T) Fail(id, msg string, permanent bool) (bool, error) {
	j, err := t.Job(id)
	if err != nil {
		return false, err
	}
	t.Emit("queue", "queue", "")
	if j.Attempts < j.MaxAttempts && !permanent {
		wait := time.Duration(5<<min(j.Attempts-1, 6)) * time.Second
		if err := t.exec(`UPDATE jobs SET error=?, run_after=?, external_id='' WHERE id=?`, msg, stamp(time.Now().Add(wait)), id); err != nil {
			return false, err
		}
		return false, t.setStatus(id, domain.JobReady)
	}
	if err := t.exec(`UPDATE jobs SET error=?, finished_at=?, external_id='' WHERE id=?`, msg, now(), id); err != nil {
		return true, err
	}
	if err := t.setStatus(id, domain.JobFailed); err != nil {
		return true, err
	}
	return true, t.cancelDependents(id)
}

// PoolDown takes a pool that stopped working out of use, and gives the job back without using up an attempt.
func (t *T) PoolDown(j domain.Job, msg string) error {
	if err := t.exec(`UPDATE pools SET problem=?, loaded_model_id=NULL WHERE id=?`, msg, deref(j.PoolID)); err != nil {
		return err
	}
	if err := t.exec(`UPDATE jobs SET error=?, attempts=attempts-1, started_at=NULL, progress=0, external_id='' WHERE id=?`, "Moved to another card: "+msg, j.ID); err != nil {
		return err
	}
	t.Emit("queue", "queue", "")
	return t.setStatus(j.ID, domain.JobReady)
}

// Requeue puts jobs that were interrupted by a restart back without using up an attempt.
func (t *T) Requeue() error {
	ids, err := all(t, scanID, `SELECT id FROM jobs WHERE status='running'`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := t.exec(`UPDATE jobs SET attempts=attempts-1, started_at=NULL, progress=0 WHERE id=?`, id); err != nil {
			return err
		}
		if err := t.setStatus(id, domain.JobReady); err != nil {
			return err
		}
	}
	return t.exec(`UPDATE pools SET loaded_model_id=NULL`)
}

type JobPatch struct {
	Priority *int                  `json:"priority"`
	RunAfter domain.Opt[time.Time] `json:"run_after"`
}

func (t *T) PatchJob(id string, p JobPatch) (domain.Job, error) {
	j, err := t.Job(id)
	if err != nil {
		return j, err
	}
	if j.Status != domain.JobWaiting && j.Status != domain.JobReady && j.Status != domain.JobPaused {
		return j, domain.Busy("This job is already %s.", j.Status)
	}
	if p.Priority != nil {
		j.Priority = *p.Priority
	}
	if p.RunAfter.Set {
		j.RunAfter = p.RunAfter.V
	}
	t.Emit("job", id, j.ProjectID)
	if err := t.exec(`UPDATE jobs SET priority=?, run_after=? WHERE id=?`, j.Priority, stampPtr(j.RunAfter), id); err != nil {
		return j, err
	}
	return t.Job(id)
}

func (t *T) PauseJob(id string) (domain.Job, error) {
	j, err := t.Job(id)
	if err != nil {
		return j, err
	}
	if j.Status != domain.JobWaiting && j.Status != domain.JobReady {
		return j, domain.Busy("Only a job that hasn't started can be paused. This one is %s.", j.Status)
	}
	if err := t.setStatus(id, domain.JobPaused); err != nil {
		return j, err
	}
	return t.Job(id)
}

func (t *T) ResumeJob(id string) (domain.Job, error) {
	j, err := t.Job(id)
	if err != nil {
		return j, err
	}
	if j.Status != domain.JobPaused {
		return j, domain.Busy("This job isn't paused.")
	}
	if err := t.settle(id); err != nil {
		return j, err
	}
	return t.Job(id)
}

// CancelJob stops a job and everything that waits for it.
func (t *T) CancelJob(id string) (domain.Job, error) {
	j, err := t.Job(id)
	if err != nil {
		return j, err
	}
	switch j.Status {
	case domain.JobSucceeded, domain.JobFailed, domain.JobCancelled:
		return j, domain.Busy("This job is already %s.", j.Status)
	}
	if err := t.exec(`UPDATE jobs SET error='Cancelled by you.', finished_at=?, external_id='' WHERE id=?`, now(), id); err != nil {
		return j, err
	}
	if err := t.setStatus(id, domain.JobCancelled); err != nil {
		return j, err
	}
	if err := t.cancelDependents(id); err != nil {
		return j, err
	}
	t.Emit("queue", "queue", "")
	return t.Job(id)
}

// RetryJob starts a failed or cancelled job again, with the jobs that were cancelled because of it.
func (t *T) RetryJob(id string) (domain.Job, error) {
	j, err := t.Job(id)
	if err != nil {
		return j, err
	}
	if j.Status != domain.JobFailed && j.Status != domain.JobCancelled {
		return j, domain.Busy("Only a failed or cancelled job can be retried.")
	}
	for _, d := range j.DependsOn {
		dj, err := t.Job(d)
		if err != nil {
			return j, err
		}
		if dj.Status == domain.JobFailed || dj.Status == domain.JobCancelled {
			return j, domain.Busy("Retry %q first: this job depends on it.", dj.Title)
		}
	}
	ids, err := t.dependents(id)
	if err != nil {
		return j, err
	}
	again := []string{id}
	for _, d := range ids {
		dj, err := t.Job(d)
		if err != nil {
			return j, err
		}
		if dj.Status == domain.JobCancelled && strings.HasPrefix(dj.Error, depFailed) {
			again = append(again, d)
		}
	}
	for _, x := range again {
		if err := t.exec(`UPDATE jobs SET attempts=0, error='', progress=0, run_after=NULL, started_at=NULL, finished_at=NULL WHERE id=?`, x); err != nil {
			return j, err
		}
		if err := t.settle(x); err != nil {
			return j, err
		}
	}
	return t.Job(id)
}
