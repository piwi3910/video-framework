package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

// Finishing an episode is a loop: make what is missing, check it, repair what is wrong, check again. Drafts come
// first, because a mistake in the words shows there after minutes and in a final after most of an hour. Nothing is
// called done while a check still fails, unless every try is used up, and then the open mistakes are listed.

const (
	draftTries = 3 // of one shot, with new words in between
	finalRuns  = 2 // of one shot; every run makes up to MaxRounds takes
	soundTries = 2
	finishTick = 3 * time.Second
)

type finishShot struct {
	Drafts   int              `json:"drafts"`
	Finals   int              `json:"finals"`
	Sounds   int              `json:"sounds"`
	Reworded string           `json:"reworded"` // the take whose mistakes the last rewording was for
	After    int              `json:"after"`    // only finals with a higher number count
	Mine     string           `json:"mine"`     // the take that was approved here and not by the user
	GaveUp   bool             `json:"gave_up"`
	Weighed  []string         `json:"weighed"` // refused takes that were looked at once more
	Origin   *domain.ShotSpec `json:"origin"`  // the shot as the author wrote it
	Mended   *domain.ShotSpec `json:"mended"`  // and as it was when this began to change it last
	Viewed   bool             `json:"viewed"`  // its cuts were given their views
	Matched  bool             `json:"matched"` // it was made again to fit to the others, once
}

type finishState struct {
	domain.Finish
	Job       string                 `json:"job"`      // the one job of the whole episode that is waited for
	Compared  string                 `json:"compared"` // the takes that were last compared with each other
	Finals    bool                   `json:"finals"`   // the drafts are done
	FilmAt    string                 `json:"film_at"`  // the export that was checked
	MusicDone bool                   `json:"music_done"`
	Shots     map[string]*finishShot `json:"shots"`
}

func (f *finishState) shot(id string) *finishShot {
	if f.Shots[id] == nil {
		f.Shots[id] = &finishShot{}
	}
	return f.Shots[id]
}

func (f *finishState) fixed(s domain.Shot, found, did string) {
	f.Fixed = append(f.Fixed, domain.FinishNote{ShotID: s.ID, Shot: s.Title, Found: found, Did: did, At: time.Now().UTC()})
}
func (f *finishState) leave(s domain.Shot, found, why string) {
	n := domain.FinishNote{ShotID: s.ID, Shot: s.Title, Found: found, Did: why, At: time.Now().UTC()}
	if !slices.ContainsFunc(f.Open, func(o domain.FinishNote) bool { return o.ShotID == n.ShotID && o.Found == n.Found }) {
		f.Open = append(f.Open, n)
	}
}

// Finish starts finishing an episode, or starts it again with fresh tries. With replace it may also make new takes
// of shots that the user approved; the approved takes stay in the list of takes.
func (p *Pipeline) Finish(t *store.T, episodeID string, replace bool) (domain.Finish, error) {
	e, err := t.Episode(episodeID)
	if err != nil {
		return domain.Finish{}, err
	}
	var old finishState
	if ok, err := t.Finish(episodeID, &old); err != nil {
		return old.Finish, err
	} else if ok && old.Status == domain.FinishWorking {
		return old.Finish, domain.Busy("The studio is already finishing this episode.")
	}
	shots, err := t.EpisodeShots(episodeID)
	if err != nil {
		return old.Finish, err
	}
	if len(shots) == 0 {
		return old.Finish, domain.Busy("This episode has no shots yet. Plan or write them first.")
	}
	for role, name := range map[string]string{domain.RoleReviewer: "Reviewer", domain.RoleRepair: "Repair", domain.RoleRenderer: "Renderer"} {
		a, err := t.AgentFor(e.ProjectID, role)
		if err != nil {
			return old.Finish, err
		}
		if a.ModelID == nil {
			return old.Finish, domain.Busy("The %s agent has no model yet. Choose one under Agents and models.", name)
		}
	}
	now := time.Now().UTC()
	f := finishState{Finish: domain.Finish{EpisodeID: episodeID, Status: domain.FinishWorking, Step: "Starting", Replace: replace, Fixed: []domain.FinishNote{}, Open: []domain.FinishNote{}, StartedAt: now, UpdatedAt: now}, Shots: map[string]*finishShot{}}
	for id, s := range old.Shots {
		f.shot(id).Mine = s.Mine // what was approved here last time isn't the user's choice
		now, err := t.Shot(id)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return old.Finish, err
		}
		if s.Origin != nil && s.Mended != nil && store.SameSpec(now.Spec, *s.Mended) { // nobody has rewritten it since
			f.shot(id).Origin, f.shot(id).Mended = s.Origin, s.Mended
		}
	}
	return f.Finish, t.SaveFinish(episodeID, f.Status, f)
}

// StopFinish lets the jobs that run end, and starts nothing new.
func (p *Pipeline) StopFinish(t *store.T, episodeID string) (domain.Finish, error) {
	var f finishState
	ok, err := t.Finish(episodeID, &f)
	if err != nil {
		return f.Finish, err
	}
	if !ok || f.Status != domain.FinishWorking {
		return f.Finish, domain.Busy("The studio isn't finishing this episode.")
	}
	f.Status, f.Step, f.UpdatedAt = domain.FinishStopped, "Stopped by you", time.Now().UTC()
	return f.Finish, t.SaveFinish(episodeID, f.Status, f)
}

// Supervise moves every episode that is being finished one step on, again and again, until ctx ends. The state is in
// the database, so a restart changes nothing.
func (p *Pipeline) Supervise(ctx context.Context, tick time.Duration) {
	if tick == 0 {
		tick = finishTick
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(tick):
		}
		var ids []string
		if err := p.S.Do(ctx, func(t *store.T) (err error) { ids, err = t.Finishing(); return }); err != nil {
			continue
		}
		for _, id := range ids {
			err := p.S.Do(ctx, func(t *store.T) error { return p.step(t, id) })
			var bad domain.BadInput
			var busy domain.Conflict
			if errors.As(err, &bad) || errors.As(err, &busy) { // something only a person can solve
				err = p.S.Do(ctx, func(t *store.T) error {
					var f finishState
					if _, e := t.Finish(id, &f); e != nil {
						return e
					}
					f.Status, f.Step, f.UpdatedAt = domain.FinishStopped, err.Error(), time.Now().UTC()
					return t.SaveFinish(id, f.Status, f)
				})
			}
			if err != nil && ctx.Err() == nil {
				slog.Error("finish episode", "episode", id, "err", err)
			}
		}
		p.Q.Wake()
	}
}

func (p *Pipeline) step(t *store.T, id string) error {
	var f finishState
	if ok, err := t.Finish(id, &f); err != nil || !ok || f.Status != domain.FinishWorking {
		return err
	}
	was, _ := json.Marshal(f)
	if err := p.advance(t, &f); err != nil {
		return err
	}
	if now, _ := json.Marshal(f); string(now) == string(was) {
		return nil
	}
	f.UpdatedAt = time.Now().UTC()
	return t.SaveFinish(id, f.Status, f)
}

func (p *Pipeline) advance(t *store.T, f *finishState) error {
	scenes, err := t.Scenes(f.EpisodeID)
	if err != nil {
		return err
	}
	shots := []domain.Shot{}
	for _, sc := range scenes {
		ss, err := t.Shots(sc.ID)
		if err != nil {
			return err
		}
		shots = append(shots, ss...)
	}
	waiting := 0
	for _, s := range shots {
		js, err := t.OpenShotJobs(s.ID)
		if err != nil {
			return err
		}
		if s.Status == domain.ShotWorking || js > 0 {
			waiting++
		}
	}
	var job *domain.Job
	if f.Job != "" {
		j, err := t.Job(f.Job)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if err == nil {
			if j.FinishedAt == nil {
				return nil
			}
			job = &j
		}
		f.Job = ""
	}
	kind := "drafts"
	if f.Finals {
		kind = "final takes"
	}
	started, err := p.shotsOn(t, f, shots)
	if err != nil {
		return err
	}
	if waiting += started; waiting > 0 {
		f.Step = fmt.Sprintf("Making and checking %s: %d of %d shots are busy", kind, waiting, len(shots))
		f.keep(job)
		return nil
	}

	// Every shot is as good as it gets by itself. Now they have to fit together.
	takes, err := p.current(t, f, shots)
	if err != nil {
		return err
	}
	if key := strings.Join(takes, " "); len(takes) > 1 && f.Compared != key {
		j, err := p.Continuity(t, f.EpisodeID, takes, When{Priority: quickFirst})
		if err != nil {
			return err
		}
		f.Job, f.Compared, f.Step = j.ID, key, "Comparing the shots with each other"
		return nil
	}
	if job != nil && job.Type == "continuity" {
		again, err := p.mend(t, f, shots, *job)
		if err != nil || again {
			return err
		}
	}
	if !f.Finals {
		f.Finals, f.Compared, f.Step = true, "", "The drafts are good. Making the final takes"
		return nil
	}
	return p.film(t, f, shots, job)
}

// keep holds on to a finished job whose result nobody has read yet.
func (f *finishState) keep(j *domain.Job) {
	if j != nil {
		f.Job = j.ID
	}
}

// mayTouch tells whether a shot may get another take here.
func (f *finishState) mayTouch(s domain.Shot) bool {
	return s.ApprovedTakeID == nil || f.Replace || *s.ApprovedTakeID == f.shot(s.ID).Mine
}

// faults lists what is wrong with a finished take. ready is false while it still has to be compared with its plan:
// takes from before that check existed never were.
func (p *Pipeline) faults(t *store.T, k domain.Take) (out []string, ready bool, err error) {
	b, err := t.StepOutput(k.ID, "watch")
	if err != nil {
		return nil, false, err
	}
	if string(b) == "null" {
		_, err := p.CheckAgain(t, k.ID)
		return nil, false, err
	}
	var w Watch
	if err := json.Unmarshal(b, &w); err != nil {
		return nil, false, err
	}
	fs := watched(w)
	weighed, err := t.StepOutput(k.ID, "weigh")
	if err != nil {
		return nil, false, err
	}
	if string(weighed) != "null" { // it looked at the plan again, and what it found is with the take
		fs = nil
	}
	if k.Status == domain.TakeRejected || k.Status == domain.TakeError {
		fs = append(slices.Clone(k.Findings), fs...)
	}
	for _, x := range fs {
		if x.Severity == domain.SeverityFail && !slices.Contains(out, x.Detail) {
			out = append(out, x.Detail)
		}
	}
	return out, true, nil
}

// shotsOn brings every shot one step on, and says how many are busy because of it.
func (p *Pipeline) shotsOn(t *store.T, f *finishState, shots []domain.Shot) (busy int, err error) {
	for _, s := range shots {
		n, err := t.OpenShotJobs(s.ID)
		if err != nil {
			return busy, err
		}
		if s.Status == domain.ShotWorking || n > 0 {
			continue // it is counted already
		}
		on, err := p.shotOn(t, f, s)
		if err != nil {
			return busy, err
		}
		if on {
			busy++
		}
	}
	return
}

func (p *Pipeline) shotOn(t *store.T, f *finishState, s domain.Shot) (bool, error) {
	st := f.shot(s.ID)
	if st.Origin == nil {
		st.Origin = &s.Spec
	}
	st.Mended = &s.Spec
	if st.GaveUp || !f.mayTouch(s) {
		return false, nil
	}
	ks, err := t.Takes(s.ID)
	if err != nil {
		return false, err
	}
	if len(ks) == 0 && !st.Viewed {
		st.Viewed = true
		refs, err := refsOf(t, s)
		if err != nil {
			return false, err
		}
		if needsViews(s.Spec, refs) != nil {
			_, err := p.ChooseViews(t, s.ID, When{Priority: quickFirst})
			return true, err
		}
	}
	final := f.newestFinal(s, ks)
	if final != nil {
		bad, ready, err := p.faults(t, *final)
		if err != nil || !ready {
			return !ready, err
		}
		if len(bad) == 0 && (final.Status == domain.TakePassed || final.Status == domain.TakeApproved) {
			if final.Status == domain.TakePassed && f.Finals {
				if _, err := p.Approve(t, final.ID); err != nil {
					return false, err
				}
				st.Mine = final.ID
			}
			return false, nil
		}
		again := false
		for _, k := range ks { // a refused take may be good enough, and that costs seconds
			if k.Quality == domain.QualityFinal && k.Number > st.After && k.Media != nil && k.Status == domain.TakeRejected && !slices.Contains(st.Weighed, k.ID) {
				st.Weighed = append(st.Weighed, k.ID)
				if _, err := p.enqueueWeigh(t, s, k); err != nil {
					return false, err
				}
				again = true
			}
		}
		if again {
			return true, nil
		}
		if st.Finals >= finalRuns {
			return false, p.giveUp(t, f, s, ks)
		}
		if st.Reworded != final.ID {
			st.Reworded = final.ID
			f.fixed(s, strings.Join(bad, " "), fmt.Sprintf("Final take %d was refused, and the shot was reworded", final.Number))
			if !f.Finals { // its new words are tried as a draft first
				st.After = final.Number
			}
			_, err := p.enqueueReword(t, s, *st.Origin, bad)
			return true, err
		}
		st.After = final.Number
	}
	if !f.Finals {
		return p.draftOn(t, f, s, ks)
	}
	if st.Finals >= finalRuns {
		return false, p.giveUp(t, f, s, ks)
	}
	st.Finals++
	_, err = p.RunShot(t, s.ID, When{Quality: domain.QualityFinal})
	return true, err
}

// newestFinal is the best good final that belongs to the shot as it is written now, or the newest refused one.
func (f *finishState) newestFinal(s domain.Shot, ks []domain.Take) *domain.Take {
	st := f.shot(s.ID)
	var newest, good *domain.Take
	for _, k := range ks { // newest first
		if k.Quality != domain.QualityFinal || k.Number <= st.After || k.Media == nil {
			continue
		}
		first := k // a repair can change the words of its take, so the first round of its run counts
		for _, x := range ks {
			if x.Quality == domain.QualityFinal && x.Number < first.Number && first.Round > 1 && x.Round == first.Round-1 {
				first = x
			}
		}
		if s.ApprovedTakeID != nil && *s.ApprovedTakeID == k.ID && st.Mine != k.ID || store.SameSpec(first.Spec, s.Spec) {
			if k.Status == domain.TakePassed || k.Status == domain.TakeApproved {
				if good == nil || doubts(k) < doubts(*good) {
					good = &k
				}
			}
			if newest == nil {
				newest = &k
			}
		}
	}
	if good != nil {
		return good
	}
	return newest
}

// doubts counts what the checks noticed about a take that passed. Of several good ones, the one with the fewest is taken.
func doubts(k domain.Take) (n int) {
	for _, f := range k.Findings {
		if strings.HasPrefix(f.Code, "W-") || strings.HasPrefix(f.Code, "R-") {
			n++
		}
	}
	return
}

func (p *Pipeline) draftOn(t *store.T, f *finishState, s domain.Shot, ks []domain.Take) (bool, error) {
	proj, err := t.ShotProject(s.ID)
	if err != nil {
		return false, err
	}
	a, err := t.AgentFor(proj.ID, domain.RoleDrafter)
	if err != nil || a.ModelID == nil {
		return false, err // without a drafter the finals are the first try
	}
	st := f.shot(s.ID)
	var draft *domain.Take
	for _, k := range ks {
		if k.Quality == domain.QualityDraft && k.Media != nil && store.SameSpec(k.Spec, s.Spec) {
			draft = &k
			break
		}
	}
	if draft == nil {
		if st.Drafts >= draftTries {
			return false, nil // the last words were never tried, and the final will show them
		}
		st.Drafts++
		_, err := p.RunShot(t, s.ID, When{Quality: domain.QualityDraft})
		return true, err
	}
	bad, ready, err := p.faults(t, *draft)
	if err != nil || !ready {
		return !ready, err
	}
	if len(bad) == 0 || st.Reworded == draft.ID || st.Drafts >= draftTries {
		return false, nil
	}
	st.Reworded = draft.ID
	f.fixed(s, strings.Join(bad, " "), fmt.Sprintf("Seen in draft %d, and the shot was reworded", draft.Number))
	_, err = p.enqueueReword(t, s, *st.Origin, bad)
	return true, err
}

// giveUp takes the best final there is and says what is wrong with it.
func (p *Pipeline) giveUp(t *store.T, f *finishState, s domain.Shot, ks []domain.Take) error {
	st := f.shot(s.ID)
	var best *domain.Take
	var why []string
	for _, k := range ks {
		if k.Quality != domain.QualityFinal || k.Media == nil {
			continue
		}
		b, err := t.StepOutput(k.ID, "watch")
		if err != nil {
			return err
		}
		if string(b) == "null" {
			continue
		}
		bad, _, err := p.faults(t, k)
		if err != nil {
			return err
		}
		if best == nil || len(bad) < len(why) {
			best, why = &k, bad
		}
	}
	st.GaveUp = true
	if best == nil {
		return domain.Bad("The studio can't make a final take of %q. Look at its jobs in the queue.", s.Title)
	}
	if len(why) > 0 {
		f.leave(s, strings.Join(why, " "), fmt.Sprintf("Every try is used up. Take %d is the best one", best.Number))
	}
	if s.ApprovedTakeID != nil && *s.ApprovedTakeID == best.ID {
		return nil
	}
	_, err := p.Approve(t, best.ID)
	st.Mine = best.ID
	return err
}

// current lists the take of every shot that would be used now: the approved one, else a good final, else the draft.
func (p *Pipeline) current(t *store.T, f *finishState, shots []domain.Shot) ([]string, error) {
	out := []string{}
	for _, s := range shots {
		if s.ApprovedTakeID != nil && !(f.mayTouch(s) && f.shot(s.ID).After > 0 && !f.Finals) {
			out = append(out, *s.ApprovedTakeID)
			continue
		}
		ks, err := t.Takes(s.ID)
		if err != nil {
			return nil, err
		}
		if k := f.newestFinal(s, ks); k != nil {
			out = append(out, k.ID)
			continue
		}
		for _, k := range ks {
			if k.Media != nil && k.Quality != domain.QualityStoryboard {
				out = append(out, k.ID)
				break
			}
		}
	}
	return out, nil
}

// mend deals with shots that don't fit to their neighbours. Again is true when something is made anew.
func (p *Pipeline) mend(t *store.T, f *finishState, shots []domain.Shot, j domain.Job) (again bool, err error) {
	if j.Status != domain.JobSucceeded {
		return false, nil // the shots were checked one by one, so the film can go on
	}
	var got struct {
		Breaks []Break `json:"breaks"`
	}
	if err = json.Unmarshal(j.Output, &got); err != nil {
		return
	}
	for _, s := range shots {
		found := []string{}
		for _, b := range got.Breaks {
			if b.Shot == s.ID && b.Sure {
				found = append(found, sentence(b.Problem)+" It should be: "+sentence(b.Should))
			}
		}
		if len(found) == 0 {
			continue
		}
		st, text := f.shot(s.ID), strings.Join(found, " ")
		if !f.mayTouch(s) {
			f.leave(s, text, "You approved this take, so it was left alone")
			continue
		}
		if st.GaveUp || f.Finals && st.Matched || !f.Finals && st.Drafts >= draftTries {
			f.leave(s, text, "It was already made again for this")
			continue
		}
		ks, err := t.Takes(s.ID)
		if err != nil {
			return again, err
		}
		if len(ks) > 0 {
			st.After = ks[0].Number // what is there now doesn't count any more
		}
		if f.Finals {
			st.Matched = true
			st.Finals = min(st.Finals, finalRuns-1)
		}
		f.fixed(s, text, "It didn't fit to the shots next to it, and was reworded")
		if _, err := p.enqueueReword(t, s, *st.Origin, found); err != nil {
			return again, err
		}
		again = true
	}
	if again {
		f.Step = "Making shots again that didn't fit to the others"
	}
	return
}

// film makes the music, the video and the posting kit, and checks the video.
func (p *Pipeline) film(t *store.T, f *finishState, shots []domain.Shot, job *domain.Job) error {
	e, err := t.Episode(f.EpisodeID)
	if err != nil {
		return err
	}
	if !f.MusicDone {
		f.MusicDone = true
		chosen, err := t.ChosenMusic(e.ID)
		if err != nil {
			return err
		}
		a, err := t.AgentFor(e.ProjectID, domain.RoleComposer)
		if err != nil {
			return err
		}
		if chosen == "" && a.ModelID != nil {
			m, err := p.Compose(t, e.ID, "", 0, When{})
			if err != nil {
				return err
			}
			f.Job, f.Step = m.JobID, "Making the music"
			return nil
		}
	}
	for _, s := range shots {
		if s.ApprovedTakeID == nil {
			return domain.Busy("%q has no approved take. Look at the shot, then finish the episode again.", s.Title)
		}
	}
	if f.ExportID == "" {
		x, err := p.Export(t, e.ID, ExportOptions{})
		if err != nil {
			return err
		}
		f.ExportID, f.Job, f.Step = x.ID, x.JobID, "Putting the film together"
		return nil
	}
	x, err := t.Export(f.ExportID)
	if err != nil {
		return err
	}
	if x.Status != domain.ExportDone {
		return domain.Busy("The film couldn't be put together: %s", x.Error)
	}
	if f.FilmAt != x.ID {
		j, err := p.enqueueFilmCheck(t, x)
		if err != nil {
			return err
		}
		f.FilmAt, f.Job, f.Step = x.ID, j.ID, "Checking the finished film"
		return nil
	}
	if job != nil && job.Type == "film_check" {
		if job.Status != domain.JobSucceeded {
			return domain.Busy("The finished film couldn't be checked: %s", job.Error)
		}
		var got struct {
			Flaws []Flaw `json:"flaws"`
		}
		if err := json.Unmarshal(job.Output, &got); err != nil {
			return err
		}
		again := false
		byID := map[string]domain.Shot{}
		for _, s := range shots {
			byID[s.ID] = s
		}
		redone := map[string]bool{}
		for _, w := range got.Flaws {
			s, ok := byID[w.Shot]
			if !ok {
				f.leave(domain.Shot{Title: "The film"}, w.What, "This isn't repaired by itself")
				continue
			}
			st := f.shot(s.ID)
			if !w.Sound || st.Sounds >= soundTries && !redone[s.ID] {
				f.leave(s, w.What, "New sound didn't help")
				continue
			}
			f.fixed(s, w.What, "Heard in the finished film, and the sound was made again")
			if redone[s.ID] {
				continue
			}
			redone[s.ID] = true
			st.Sounds++
			if _, err := p.NewSound(t, *s.ApprovedTakeID); err != nil {
				return err
			}
			again = true
		}
		if again {
			f.ExportID, f.Step = "", "Making the sound of some shots again"
			return nil
		}
		a, err := t.AgentFor(e.ProjectID, domain.RoleChat)
		if err != nil {
			return err
		}
		if a.ModelID != nil {
			j, err := p.Posting(t, e.ID, When{})
			if err != nil {
				return err
			}
			f.Job, f.Step = j.ID, "Writing the posting kit"
			return nil
		}
	}
	f.Status, f.Step = domain.FinishDone, "Done. Every check passed"
	if n := len(f.Open); n > 0 {
		f.Step = fmt.Sprintf("Done. Look at what is still wrong: %d", n)
	}
	return nil
}
