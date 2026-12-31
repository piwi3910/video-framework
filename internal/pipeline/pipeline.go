// Package pipeline is what the agents do. Each step is a job handler that stores its input and output.
package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/backup"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// MaxRounds is how many takes one run may make before it asks the user.
const MaxRounds = 3

type Pipeline struct {
	S      *store.Store
	Q      *queue.Queue
	Backup *backup.Keeper // nil in tests
}

func New(s *store.Store, q *queue.Queue) *Pipeline {
	p := &Pipeline{S: s, Q: q}
	q.Handlers = map[string]queue.Handler{
		"write": p.write, "plan": p.plan, "reference": p.reference, "picture_edit": p.pictureEdit, "voice_sample": p.voiceSample, "posting": p.posting, "prompt": p.prompt, "render": p.render,
		"review": p.review, "watch": p.watch, "continuity": p.continuity, "reword": p.reword, "weigh": p.weighAgain, "film_check": p.filmCheck, "rules": p.rules, "check": p.check, "decide": p.decide, "repair": p.repair,
		"chat": p.chat, "voice": p.speech, "sound": p.sound, "resound": p.sound, "upscale": p.upscale,
	}
	q.Handlers["export"] = p.export
	q.Handlers["score"], q.Handlers["music"] = p.score, p.compose
	q.Handlers["set_build"], q.Handlers["set_render"], q.Handlers["plate"] = p.buildSet, p.renderSet, p.plate
	q.Handlers["views"] = p.chooseViews
	q.OnFailed = p.failed
	return p
}

type When struct {
	Priority int        `json:"priority"`
	RunAfter *time.Time `json:"run_after"`
	Quality  string     `json:"quality"` // of the takes, final if empty
	Takes    int        `json:"takes"`   // how many to make at once, to choose from; 1 if empty
	after    []string   // jobs that have to end first
	like     string     // the take that this one repeats
	model    string     // the model that renders it, instead of the agent's
}

// Quick takes go first: somebody is waiting for them. Finals can run while nobody looks.
const quickFirst = 10

func seed() int64 { return rand.Int64N(1 << 40) }

// RunShot queues a new take of a shot.
func (p *Pipeline) RunShot(t *store.T, shotID string, w When) ([]domain.Job, error) {
	s, err := t.Shot(shotID)
	if err != nil {
		return nil, err
	}
	if s.Status == domain.ShotWorking {
		return nil, domain.Busy("This shot is already working.")
	}
	if strings.TrimSpace(s.Spec.Action) == "" {
		return nil, domain.Bad("Describe the action of %q before you run it.", s.Title)
	}
	switch w.Quality {
	case "":
		w.Quality = domain.QualityFinal
	case domain.QualityFinal:
	case domain.QualityStoryboard, domain.QualityDraft:
		w.Priority += quickFirst
	default:
		return nil, domain.Bad("The quality is storyboard, draft or final.")
	}
	if w.Takes < 0 || w.Takes > 4 {
		return nil, domain.Bad("Make 1 to 4 takes at once.")
	}
	k := domain.Take{ShotID: shotID, Round: 1, Spec: s.Spec, Quality: w.Quality}
	if w.Takes > 1 {
		k.Round = MaxRounds // the user chooses, so none of them is repaired by itself
	}
	out := []domain.Job{}
	for i := range max(1, w.Takes) {
		k.Seed = seed()
		if i > 0 {
			k.Change = "The same words, tried again to choose from"
		}
		js, err := p.startTake(t, s, k, w)
		if err != nil {
			return nil, err
		}
		out = append(out, js...)
	}
	return out, nil
}

// settle hands a shot back to the user, unless other takes of it are still being made.
func settle(t *store.T, s domain.Shot, takeID string) error {
	open, err := t.OtherTakesOpen(s.ID, takeID)
	if err != nil {
		return err
	}
	if open {
		return t.SetShotStatus(s.ID, domain.ShotWorking, s.ApprovedTakeID)
	}
	return t.SetShotStatus(s.ID, domain.ShotNeedsYou, s.ApprovedTakeID)
}

// RunEpisode makes takes of every shot that still needs one in this quality.
func (p *Pipeline) RunEpisode(t *store.T, id string, w When) ([]domain.Job, error) {
	if _, err := t.Episode(id); err != nil {
		return nil, err
	}
	scs, err := t.Scenes(id)
	if err != nil {
		return nil, err
	}
	out := []domain.Job{}
	for _, sc := range scs {
		ss, err := t.Shots(sc.ID)
		if err != nil {
			return nil, err
		}
		for _, s := range ss {
			if s.Status == domain.ShotWorking || s.Status == domain.ShotApproved {
				continue
			}
			if k := s.LatestTake; k != nil && k.Quality == w.Quality && k.Status == domain.TakePassed && store.SameSpec(k.Spec, s.Spec) {
				continue // it is there already, and the shot hasn't changed since
			}
			js, err := p.RunShot(t, s.ID, w)
			if err != nil {
				return nil, err
			}
			out = append(out, js...)
		}
	}
	if len(out) == 0 {
		return nil, domain.Busy("Every shot already has this, or is working or approved.")
	}
	return out, nil
}

func (p *Pipeline) startTake(t *store.T, s domain.Shot, k domain.Take, w When) ([]domain.Job, error) {
	proj, err := t.ShotProject(s.ID)
	if err != nil {
		return nil, err
	}
	if k, err = t.CreateTake(k); err != nil {
		return nil, err
	}
	if err := t.SetShotStatus(s.ID, domain.ShotWorking, s.ApprovedTakeID); err != nil {
		return nil, err
	}
	var out []domain.Job
	add := func(typ, agent, title string, deps ...string) string {
		if err != nil {
			return ""
		}
		in := map[string]any{}
		if w.like != "" {
			switch typ {
			case "voice":
				in["like"] = w.like
			case "render":
				in["use_model"] = w.model
			}
		}
		var j domain.Job
		j, err = t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, TakeID: k.ID, Type: typ, Agent: agent, Title: fmt.Sprintf("%s: %s, take %d", title, s.Title, k.Number), Priority: w.Priority, RunAfter: w.RunAfter, DependsOn: deps, Input: in})
		out = append(out, j)
		return j.ID
	}
	a := add("prompt", "", "Build prompt")
	who, what := domain.RoleRenderer, "Render"
	switch k.Quality {
	case domain.QualityStoryboard:
		who, what = domain.RoleCasting, "Storyboard"
	case domain.QualityDraft:
		who, what = domain.RoleDrafter, "Draft"
	}
	silent := true // or its lines are recorded: then the sound step may replace all sound
	if len(k.Spec.Dialogue) > 0 && k.Quality != domain.QualityStoryboard {
		v, e := t.AgentFor(proj.ID, domain.RoleVoice)
		if e != nil {
			return nil, e
		}
		sampled, e := haveSamples(t, s, k.Spec)
		if e != nil {
			return nil, e
		}
		if v.ModelID != nil && sampled {
			a = add("voice", domain.RoleVoice, "Speak", a)
		} else {
			silent = false
		}
	}
	staged, e := p.staged(t, proj, s, k.Spec)
	if e != nil {
		return nil, e
	}
	if staged { // after the voice, which decides how long the clip is
		a = add("set_render", domain.RoleSetRenderer, "Render the set", a)
	}
	b := add("render", who, what, a)
	if k.Quality == domain.QualityFinal && silent {
		snd, e := t.AgentFor(proj.ID, domain.RoleSound)
		if e != nil {
			return nil, e
		}
		if snd.ModelID != nil {
			b = add("sound", domain.RoleSound, "Make sound", b)
		}
	}
	before := []string{b}
	if k.Quality != domain.QualityStoryboard {
		rv, e := t.AgentFor(proj.ID, domain.RoleReviewer)
		if e != nil {
			return nil, e
		}
		if k.Quality == domain.QualityFinal || rv.ModelID != nil {
			before = append(before, add("watch", domain.RoleReviewer, "Compare with the plan", b))
		}
	}
	if k.Quality == domain.QualityFinal {
		before = append(before, add("review", domain.RoleReviewer, "Review", b), add("rules", domain.RoleRuleChecker, "Check rules", b))
	}
	// A studio without a checker keeps working: its takes are only reviewed.
	checker, e := t.AgentFor(proj.ID, domain.RoleChecker)
	if e != nil {
		return nil, e
	}
	if checker.ModelID != nil && k.Quality != domain.QualityStoryboard {
		before = append(before, add("check", domain.RoleChecker, "Measure", b))
	}
	add("decide", "", "Decide", before...)
	return out, err
}

// Reject starts a new take from the user's own reason.
func (p *Pipeline) Reject(t *store.T, takeID, reason string) ([]domain.Job, error) {
	if reason = strings.TrimSpace(reason); reason == "" {
		return nil, domain.Bad("Say what is wrong, so the next take can fix it.")
	}
	k, err := t.Take(takeID)
	if err != nil {
		return nil, err
	}
	s, err := t.Shot(k.ShotID)
	if err != nil {
		return nil, err
	}
	if s.Status == domain.ShotWorking {
		return nil, domain.Busy("This shot is already working on a new take.")
	}
	if k.Media == nil {
		return nil, domain.Busy("This take has no video to reject.")
	}
	k.Status = domain.TakeRejected
	k.Findings = append(k.Findings, domain.Finding{Code: "YOU", Severity: domain.SeverityFail, Detail: reason, Source: "you"})
	if err := t.SaveTake(k); err != nil {
		return nil, err
	}
	approved := s.ApprovedTakeID
	if approved != nil && *approved == k.ID {
		approved = nil
	}
	if err := t.SetShotStatus(s.ID, domain.ShotWorking, approved); err != nil {
		return nil, err
	}
	j, err := p.enqueueRepair(t, s, k, 1, When{})
	return []domain.Job{j}, err
}

func (p *Pipeline) Approve(t *store.T, takeID string) (domain.Shot, error) {
	k, err := t.Take(takeID)
	if err != nil {
		return domain.Shot{}, err
	}
	s, err := t.Shot(k.ShotID)
	if err != nil {
		return s, err
	}
	if s.Status == domain.ShotWorking {
		return s, domain.Busy("This shot is working on a take. Wait for it or cancel its jobs first.")
	}
	if k.Media == nil {
		return s, domain.Busy("This take has no video to approve.")
	}
	if k.Quality != domain.QualityFinal {
		return s, domain.Busy("This is a quick take. Render the shot in final quality, then approve that.")
	}
	if s.ApprovedTakeID != nil && *s.ApprovedTakeID != k.ID {
		old, err := t.Take(*s.ApprovedTakeID)
		if err != nil {
			return s, err
		}
		old.Status = domain.TakePassed
		if err := t.SaveTake(old); err != nil {
			return s, err
		}
	}
	if k.Status == domain.TakeApproved {
		k.Upscaled = nil // approving it again upscales it again
	}
	k.Status = domain.TakeApproved
	if err := t.SaveTake(k); err != nil {
		return s, err
	}
	if err := t.SetShotStatus(s.ID, domain.ShotApproved, &k.ID); err != nil {
		return s, err
	}
	if err := p.enqueueUpscale(t, s, k); err != nil {
		return s, err
	}
	return t.Shot(s.ID)
}

type repairInput struct {
	Round int `json:"round"` // the round of the take that the repair will make
}

func (p *Pipeline) enqueueRepair(t *store.T, s domain.Shot, k domain.Take, round int, w When) (domain.Job, error) {
	proj, err := t.ShotProject(s.ID)
	if err != nil {
		return domain.Job{}, err
	}
	agent := domain.RoleRepair
	if onlyLuck(k.Findings) {
		agent = "" // needs no model
	}
	return t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, TakeID: k.ID, Type: "repair", Agent: agent, Title: fmt.Sprintf("Choose a fix: %s, take %d", s.Title, k.Number), Priority: w.Priority, Input: repairInput{round}})
}

// failed hands a shot back to the user when one of its jobs can't go on.
func (p *Pipeline) failed(t *store.T, j domain.Job) error {
	switch j.Type {
	case "export":
		return exportChanged(t, j)
	case "chat":
		return chatFailed(t, j)
	case "score", "music":
		return musicChanged(t, j)
	case "watch":
		if again(j) {
			return nil
		}
	case "upscale", "resound", "weigh": // the take is as good as it was
		return nil
	}
	if j.TakeID == nil || j.ShotID == nil {
		return nil
	}
	k, err := t.Take(*j.TakeID)
	if err != nil {
		return err
	}
	if j.Type != "repair" {
		cur, err := t.Job(j.ID)
		if err != nil {
			return err
		}
		k.Status = domain.TakeError
		k.Findings = append(k.Findings, domain.Finding{Code: "JOB", Severity: domain.SeverityFail, Source: j.Type, Detail: cur.Error})
		if err := t.SaveTake(k); err != nil {
			return err
		}
	}
	s, err := t.Shot(k.ShotID)
	if err != nil {
		return err
	}
	return settle(t, s, k.ID)
}

// again tells a second check of a finished take from the check that the take is waiting for.
func again(j domain.Job) bool {
	var in struct {
		Again bool `json:"again"`
	}
	return json.Unmarshal(j.Input, &in) == nil && in.Again
}

// Resumed puts the shot and take back to work after the user retries a job.
func (p *Pipeline) Resumed(t *store.T, j domain.Job) error {
	if j.Type == "export" {
		return exportChanged(t, j)
	}
	if j.Type == "score" || j.Type == "music" {
		return musicChanged(t, j)
	}
	if j.Type == "chat" {
		var in chatInput
		if err := json.Unmarshal(j.Input, &in); err != nil {
			return err
		}
		m, err := t.Message(in.AnswerID)
		if err != nil {
			return err
		}
		m.State, m.Error = domain.MessageThinking, ""
		return t.SaveMessage(m)
	}
	if j.TakeID == nil || j.ShotID == nil || j.Type == "upscale" || j.Type == "resound" || j.Type == "weigh" || again(j) {
		return nil
	}
	s, err := t.Shot(*j.ShotID)
	if err != nil {
		return err
	}
	if s.LatestTake == nil || s.LatestTake.ID != *j.TakeID {
		return domain.Busy("There is a newer take of this shot. Run the shot again instead.")
	}
	k := *s.LatestTake
	if j.Type != "repair" {
		k.Status = domain.TakeGenerating
		if k.Media != nil {
			k.Status = domain.TakeReviewing
		}
		k.Findings = slices.DeleteFunc(k.Findings, func(f domain.Finding) bool { return f.Code == "JOB" })
		if err := t.SaveTake(k); err != nil {
			return err
		}
	}
	return t.SetShotStatus(s.ID, domain.ShotWorking, s.ApprovedTakeID)
}

// load reads what most steps need: the take, its project and the agent that does the job.
type loaded struct {
	take    domain.Take
	project domain.Project
	refs    []RefItem
	agent   domain.Agent
	model   domain.Model
}

func (p *Pipeline) load(ctx context.Context, j domain.Job) (l loaded, err error) {
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if l.project, err = t.Project(j.ProjectID); err != nil {
			return err
		}
		if j.Agent != nil {
			if l.agent, err = t.AgentFor(j.ProjectID, *j.Agent); err != nil {
				return err
			}
			if l.model, err = t.Model(*j.ModelID); err != nil {
				return err
			}
			var ok bool
			if l.model, ok = l.model.At(*j.PoolID); !ok {
				return errors.New("the model no longer runs in the pool this job was given")
			}
		}
		if j.TakeID == nil {
			return nil
		}
		if l.take, err = t.Take(*j.TakeID); err != nil {
			return err
		}
		if g := l.take.Spec.Staging; g != nil && l.take.Quality == domain.QualityStoryboard { // one picture has no motion
			still := *g
			still.Motion = false
			l.take.Spec.Staging = &still
		}
		s, err := t.Shot(l.take.ShotID)
		if err != nil {
			return err
		}
		l.refs, err = refsOf(t, s)
		return err
	})
	return
}

func (p *Pipeline) blobs(fs []domain.AssetFile) ([]adapter.Blob, error) {
	out := []adapter.Blob{}
	for _, f := range fs {
		b, err := os.ReadFile(p.S.Abs(f))
		if err != nil {
			return nil, queue.Permanent{Err: fmt.Errorf("read %s: %w", f.Name, err)}
		}
		out = append(out, adapter.Blob{Mime: f.Mime, Data: b})
	}
	return out, nil
}

func chat[X any](ctx context.Context, l loaded, r adapter.ChatRequest) (x X, err error) {
	a, err := adapter.For(l.model)
	if err != nil {
		return x, queue.Permanent{Err: err}
	}
	r.Role, r.System, r.Round = l.agent.Role, l.agent.Instructions, l.take.Round
	b, err := a.Chat(ctx, l.model, r)
	if err != nil {
		if errors.Is(err, adapter.ErrUnsupported) {
			err = queue.Permanent{Err: err}
		}
		return x, err
	}
	if err = json.Unmarshal(b, &x); err != nil {
		err = fmt.Errorf("the answer doesn't have the right shape: %w", err)
	}
	return
}

func obj(props map[string]any) map[string]any {
	req := []string{}
	for k := range props {
		req = append(req, k)
	}
	slices.Sort(req)
	return map[string]any{"type": "object", "properties": props, "required": req, "additionalProperties": false}
}
func arr(of any) map[string]any       { return map[string]any{"type": "array", "items": of} }
func enum(v ...string) map[string]any { return map[string]any{"type": "string", "enum": v} }
func typ(s string) map[string]any     { return map[string]any{"type": s} }

// --- Shot steps

func (p *Pipeline) stepOutput(ctx context.Context, takeID, step string) (b json.RawMessage, err error) {
	err = p.S.Do(ctx, func(t *store.T) (err error) { b, err = t.StepOutput(takeID, step); return })
	return
}

func (p *Pipeline) prompt(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	pr, err := BuildPrompt(l.project, l.take.Spec, l.refs)
	if err != nil {
		return
	}
	return queue.Result{Output: pr, Apply: func(t *store.T) error {
		l.take.Prompt, l.take.Findings = pr.Text, pr.Warnings
		return t.SaveTake(l.take)
	}}, nil
}

func (p *Pipeline) media(ctx context.Context, r queue.Run, l loaded, q adapter.MediaRequest, dir, name string) (f domain.AssetFile, err error) {
	a, err := adapter.For(l.model)
	if err != nil {
		return f, queue.Permanent{Err: err}
	}
	b, err := a.Media(ctx, l.model, q, r.Job.ExternalID, r.Progress)
	if err != nil {
		if errors.Is(err, adapter.ErrUnsupported) {
			err = queue.Permanent{Err: err}
		}
		return f, err
	}
	return p.S.WriteFile(l.project, dir, name, bytes.NewReader(b.Data))
}

func (p *Pipeline) render(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	// Rebuilt from the pinned versions, which never change, so it matches the stored prompt.
	pr, err := BuildPrompt(l.project, l.take.Spec, l.refs)
	if err != nil {
		return
	}
	q := adapter.MediaRequest{Kind: "video", Prompt: l.take.Prompt, Frames: Frames(l.take.Spec.DurationS), Seed: l.take.Seed}
	if extra := strings.TrimSpace(l.agent.Instructions); extra != "" {
		q.Prompt = strings.Replace(q.Prompt, "\n\noverall_soundscape:", " "+sentence(extra)+"\n\noverall_soundscape:", 1)
	}
	size := store.FrameSize
	switch l.take.Quality {
	case domain.QualityDraft:
		size = store.DraftSize
	case domain.QualityStoryboard:
		if q.Prompt, err = stillPrompt(l); err != nil {
			return
		}
		q.Kind, q.Frames, pr.Voices = "image", 0, nil
	}
	if q.Width, q.Height, err = size(l.project.Aspect); err != nil {
		return
	}
	if q.Images, err = p.blobs(pr.Pictures[:len(pr.Pictures)-pr.setPictures()]); err != nil {
		return
	}
	for i := range q.Images {
		q.Images[i].Minor = pr.Minor[i]
	}
	if err = p.addSet(ctx, r.Job, l.project, pr, &q); err != nil {
		return
	}
	if q.Audio, err = p.blobs(pr.Voices); err != nil {
		return
	}
	if track := l.take.Voice; track != nil && q.Kind == "video" {
		if err = p.follow(&q, *track); err != nil {
			return
		}
		var said struct {
			Cuts []float64 `json:"cuts"`
		}
		b, err := p.stepOutput(ctx, l.take.ID, "voice")
		if err != nil {
			return res, err
		}
		if json.Unmarshal(b, &said) == nil {
			q.Prompt = retime(q.Prompt, said.Cuts)
		}
	}
	f, err := p.media(ctx, r, l, q, filepath.Join("takes", l.take.ShotID), fmt.Sprintf("take-%d", l.take.Number))
	if err != nil {
		return
	}
	return queue.Result{Output: map[string]any{"file": f.Name, "seed": q.Seed, "frames": q.Frames, "width": q.Width, "height": q.Height}, Apply: func(t *store.T) error {
		if err := t.InsertFile(l.project.ID, f); err != nil {
			return err
		}
		k, err := t.Take(l.take.ID)
		if err != nil {
			return err
		}
		k.Media, k.Prompt, k.Status = &f, q.Prompt, domain.TakeReviewing
		return t.SaveTake(k)
	}}, nil
}

// frames returns stills from the take, two per second and at most width pixels wide.
func (p *Pipeline) frames(ctx context.Context, f domain.AssetFile, width int) ([]adapter.Blob, error) {
	if strings.HasPrefix(f.Mime, "image/") { // the practice model makes a still
		return p.blobs([]domain.AssetFile{f})
	}
	dir, err := os.MkdirTemp("", "studio-frames-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	c := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file", "-i", p.S.Abs(f), "-vf", fmt.Sprintf("fps=2,scale='min(%d,iw)':-2", width), "-q:v", "2", filepath.Join(dir, "%03d.jpg"))
	if out, err := c.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("take frames from the video: %w: %.300s", err, out)
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if len(names) == 0 {
		return nil, errors.New("the video has no frames")
	}
	slices.Sort(names)
	out := []adapter.Blob{}
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			return nil, err
		}
		out = append(out, adapter.Blob{Mime: "image/jpeg", Data: b})
	}
	return out, nil
}

const (
	reviewWidth  = 896
	maxCloseUps  = 6
	closeUpAsk   = "This is an enlarged part of a film frame. Inspect it the way a prop master would. Say what you actually see, then whether everything in it is correctly formed. An object whose outline melts, merges into its neighbour or can't be named is not correctly formed. Ordinary wear, folds, blur from movement and things cut off by the edge are fine."
	reviewPrompt = "Describe these frames. Under malformed, list only things that are built wrong, with the frame number and a box [x1, y1, x2, y2] on a 0 to 1000 scale. Under sudden_changes, list only things that appear, vanish or change shape without a cause. Speaking, changing expression and ordinary movement don't belong there."
)

type Review struct {
	PeopleCount   int    `json:"people_count"`
	People        []any  `json:"people"`
	Clothes       string `json:"clothes"`
	ReadableText  []any  `json:"readable_text"`
	Malformed     []spot `json:"malformed"`
	SuddenChanges []spot `json:"sudden_changes"`
}
type spot struct {
	What    string    `json:"what"`
	Where   string    `json:"where"`
	Problem string    `json:"problem"`
	Frame   int       `json:"frame,omitempty"`
	Box     []float64 `json:"box,omitempty"`
	CloseUp *closeUp  `json:"close_up,omitempty"`
}
type closeUp struct {
	Seen    string `json:"seen"`
	Correct bool   `json:"correctly_formed"`
	Problem string `json:"problem"`
}

// cropBox cuts a box (0 to 1000 scale) out of a picture, with a margin so the object keeps its surroundings.
func cropBox(b adapter.Blob, box []float64) (adapter.Blob, error) {
	img, _, err := image.Decode(bytes.NewReader(b.Data))
	if err != nil {
		return b, err
	}
	if len(box) != 4 || box[2] <= box[0] || box[3] <= box[1] {
		return b, errors.New("not a box")
	}
	w, h := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	x1, y1, x2, y2 := box[0]*w/1000, box[1]*h/1000, box[2]*w/1000, box[3]*h/1000
	const least = 224 // smaller cuts show the viewer too little
	mx, my := max((x2-x1)*0.25, (least-(x2-x1))/2), max((y2-y1)*0.25, (least-(y2-y1))/2)
	r := image.Rect(int(x1-mx), int(y1-my), int(x2+mx), int(y2+my)).Intersect(img.Bounds())
	if r.Empty() {
		return b, errors.New("the box is outside the picture")
	}
	cut := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(cut, cut.Bounds(), img, r.Min, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, cut); err != nil {
		return b, err
	}
	return adapter.Blob{Mime: "image/png", Data: out.Bytes()}, nil
}

func (p *Pipeline) review(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	fr, err := p.frames(ctx, *l.take.Media, reviewWidth)
	if err != nil {
		return
	}
	s := typ("string")
	spotted := map[string]any{"what": s, "where": s, "problem": s}
	bad := maps.Clone(spotted)
	bad["frame"], bad["box"] = typ("integer"), arr(typ("number"))
	// The reviewer isn't told what was asked for: that would invite it to see it.
	ask := reviewPrompt
	if n := len(l.take.Spec.Cuts); n > 0 {
		ask += fmt.Sprintf(" The film cuts between %d camera positions. Compare frames only within the same position: what a cut leaves out or shows from another side has not vanished or changed. people_count is how many different people the whole clip shows: count somebody who returns after a cut once.", n)
	}
	x, err := chat[Review](ctx, l, adapter.ChatRequest{Images: fr, User: ask, Schema: obj(map[string]any{
		"people_count": typ("integer"), "people": arr(obj(map[string]any{"position": s, "visible_part": s, "clothes": s})),
		"clothes": s, "readable_text": arr(s), "malformed": arr(obj(bad)), "sudden_changes": arr(obj(spotted))})})
	if err != nil || len(x.Malformed) == 0 {
		return queue.Result{Output: x}, err
	}
	// Whole frames gave false alarms in our tests and close-ups didn't, so each defect gets a second look.
	// The close-up question doesn't mention the claim.
	big, err := p.frames(ctx, *l.take.Media, 1<<14)
	if err != nil {
		return
	}
	for i := range x.Malformed {
		m := &x.Malformed[i]
		if i >= maxCloseUps || m.Frame < 1 || m.Frame > len(big) {
			continue
		}
		cut, err := cropBox(big[m.Frame-1], m.Box)
		if err != nil {
			continue // without a usable place the claim stays unconfirmed, and only warns
		}
		cl := l
		cl.agent.Instructions = closeUpAsk
		look := func(about string) (closeUp, error) {
			return chat[closeUp](ctx, cl, adapter.ChatRequest{Images: []adapter.Blob{cut}, User: "Inspect this picture." + about, CloseUp: true, Schema: obj(map[string]any{"seen": s, "correctly_formed": typ("boolean"), "problem": s})})
		}
		c, err := look("")
		// Told of the props from the start, it called an eye wrong because no wand was in the picture. So they only
		// come up when something looks wrong without them, and may only clear it.
		if about := belongs(l.refs); err == nil && !c.Correct && about != "" {
			var again closeUp
			if again, err = look(about); err == nil && again.Correct {
				c = again
			}
		}
		if err != nil {
			return res, err
		}
		m.CloseUp = &c
	}
	return queue.Result{Output: x}, nil
}

// belongs names the props of a shot for the second look. The first look doesn't know them, but without their names
// a thin dark wand was taken for bent chopsticks, and a good take was thrown away.
func belongs(refs []RefItem) string {
	var b strings.Builder
	for _, r := range refs {
		if r.Item.Kind == domain.KindProp || r.Item.Kind == domain.KindJewellery {
			fmt.Fprintf(&b, "\n- %s: %s", r.Item.Name, r.Version.Description)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return " These things belong in the film and may be in it, whole or in part:" + b.String() + "\nOne of them that fits its words is correctly formed, also when it looks like something else at first. A part that a hand covers, that is turned away or that lies outside the picture is not a defect."
}

type RuleCheck struct {
	Rule   int    `json:"rule"`
	Seen   string `json:"seen"`
	Answer string `json:"answer"`
}
type ruleOutput struct {
	Rules  []string    `json:"rules"`
	Checks []RuleCheck `json:"checks"`
}

func (p *Pipeline) rules(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	out := ruleOutput{Rules: []string{}, Checks: []RuleCheck{}}
	var q strings.Builder
	for _, x := range l.refs {
		if x.Item.Kind == domain.KindVoice || x.Item.Kind == domain.KindSound {
			continue // nobody can see those
		}
		for _, rule := range x.Version.Rules {
			out.Rules = append(out.Rules, x.Item.Name+": "+rule)
			fmt.Fprintf(&q, "%d. %s: %s\n", len(out.Rules), x.Item.Name, rule)
		}
	}
	if len(out.Rules) == 0 {
		return queue.Result{Output: out}, nil
	}
	fr, err := p.frames(ctx, *l.take.Media, reviewWidth)
	if err != nil {
		return
	}
	a, err := chat[ruleOutput](ctx, l, adapter.ChatRequest{Images: fr, User: "Check each statement:\n" + q.String() + agesAsk, Schema: obj(map[string]any{
		"checks": arr(obj(map[string]any{"rule": typ("integer"), "seen": typ("string"), "answer": enum("yes", "no", "cannot_tell")}))})})
	if err != nil {
		return
	}
	if out.Checks = tidy(a.Checks, len(out.Rules)); out.Checks == nil {
		return res, fmt.Errorf("the answer covers too few of the %d rules", len(out.Rules))
	}
	return queue.Result{Output: out}, nil
}

// tidy makes sense of answers that count from 0, name a rule twice or skip one. It gives up when more than half is missing.
func tidy(checks []RuleCheck, rules int) []RuleCheck {
	shift := 0
	if slices.ContainsFunc(checks, func(c RuleCheck) bool { return c.Rule == 0 }) && !slices.ContainsFunc(checks, func(c RuleCheck) bool { return c.Rule == rules }) {
		shift = 1
	}
	out := []RuleCheck{}
	at := map[int]int{}
	for _, c := range checks {
		c.Rule += shift
		if c.Rule < 1 || c.Rule > rules {
			continue
		}
		if i, ok := at[c.Rule]; ok {
			if out[i].Answer != c.Answer {
				out[i].Answer = "cannot_tell"
			}
			continue
		}
		at[c.Rule] = len(out)
		out = append(out, c)
	}
	if 2*len(out) < rules {
		return nil
	}
	for r := 1; r <= rules; r++ {
		if _, ok := at[r]; !ok {
			out = append(out, RuleCheck{Rule: r, Seen: "No answer.", Answer: "cannot_tell"})
		}
	}
	return out
}

// agesAsk keeps real skin from failing an age: wrinkles, freckles and a grey hair in candlelight made the checker
// throw away a good take. Looking like a minor is never within the margin.
const agesAsk = "\nAn age is met when the person could be up to ten years older or younger than it says; wrinkles, freckles or a few grey hairs alone are no reason for a no. When the statement asks for an adult, somebody who looks under 18 is always a no."

// mostlyWrong reports whether the close-ups of one thing agree. One bad frame out of several is blur, not a defect.
func mostlyWrong(all []spot, what string) bool {
	bad, good := 0, 0
	for _, m := range all {
		if m.CloseUp == nil || m.What != what {
			continue
		}
		if m.CloseUp.Correct {
			good++
		} else {
			bad++
		}
	}
	return bad > good
}

// An age is a guess: the checker makes everybody with real skin and hard light older than they are, whatever it is told.
// So looking older only warns. Looking like a minor still fails.
var (
	ageRule  = regexp.MustCompile(`(?i)\b(twenties|thirties|forties|fifties|sixties|seventies|eighties|years old|year-old|middle-aged)\b`)
	tooYoung = regexp.MustCompile(`(?i)\b(child|children|childlike|kid|teen\w*|minor|underage|under 18|girl|boy|young\w*|adolescent|juvenile)\b`)
)

// Judge is the only place that turns observations into a verdict. It is plain code on purpose.
func Judge(people int, v Review, rl ruleOutput, m adapter.Measurement) []domain.Finding {
	out := []domain.Finding{}
	add := func(code, sev, src, f string, a ...any) {
		x := domain.Finding{Code: code, Severity: sev, Source: src, Detail: fmt.Sprintf(f, a...)}
		if !slices.Contains(out, x) { // the reviewer may report one thing for every frame
			out = append(out, x)
		}
	}
	if v.PeopleCount != people {
		add("R-PEOPLE", domain.SeverityFail, "reviewer", "The shot has %d people, and the reviewer saw %d.", people, v.PeopleCount)
	}
	for _, m := range v.Malformed {
		if m.CloseUp != nil && !m.CloseUp.Correct && mostlyWrong(v.Malformed, m.What) {
			add("R-MALFORMED", domain.SeverityFail, "reviewer", "%s (%s): %s", m.What, m.Where, m.CloseUp.Problem)
		} else {
			add("R-MALFORMED", domain.SeverityWarn, "reviewer", "%s (%s): %s A close-up did not confirm it.", m.What, m.Where, sentence(m.Problem))
		}
	}
	for _, m := range v.SuddenChanges { // real cuts in the action land here too, so this only warns
		add("R-CHANGE", domain.SeverityWarn, "reviewer", "%s (%s): %s", m.What, m.Where, m.Problem)
	}
	for _, c := range rl.Checks {
		if c.Answer == "no" {
			sev := domain.SeverityFail
			if ageRule.MatchString(rl.Rules[c.Rule-1]) && !tooYoung.MatchString(c.Seen) {
				sev = domain.SeverityWarn
			}
			add("L-RULE", sev, "rule checker", "%s Seen: %s", sentence(rl.Rules[c.Rule-1]), c.Seen)
		}
	}
	for _, f := range m.Findings {
		add(f.Code, f.Severity, "checker", "%s", f.Detail)
	}
	return out
}

func (p *Pipeline) decide(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var v Review
	var rl ruleOutput
	var m adapter.Measurement
	var words []adapter.Phrase
	var w Watch
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if words, err = placed(t, l.take.ID); err != nil {
			return
		}
		for _, d := range r.Job.DependsOn {
			j, err := t.Job(d)
			if err != nil {
				return err
			}
			if err := stepOutput(j, &v, &w, &rl, &m); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return
	}
	people := 0
	for _, x := range l.refs {
		if x.Item.Kind == domain.KindCharacter {
			people++
		}
	}
	if n := len(l.take.Spec.Cuts); n > 0 {
		m = plannedCuts(m, n-1)
	}
	for _, w := range words {
		if w.Off {
			m.Findings = append(m.Findings, domain.Finding{Code: "F-LIPS", Severity: domain.SeverityFail, Detail: fmt.Sprintf("Words are heard from %.1f to %.1f s, but the mouth stays closed.", w.To, w.To+w.End-w.Start)})
		}
	}
	m, murmur := soundSpeaks(m, l.take)
	find := append(Judge(people, v, rl, m), watched(w)...)
	if l.take.Quality != domain.QualityFinal { // a quick take is for looking at, so nothing fails it
		find = []domain.Finding{}
		for _, f := range m.Findings {
			find = append(find, domain.Finding{Code: f.Code, Severity: domain.SeverityWarn, Detail: f.Detail, Source: "checker"})
		}
		find = append(find, watched(w)...) // what goes wrong here goes wrong in the final too
	}
	if l.take.Quality == domain.QualityFinal {
		if find, err = p.weigh(ctx, l, find); err != nil {
			return
		}
	}
	fails := l.take.Quality == domain.QualityFinal && slices.ContainsFunc(find, func(f domain.Finding) bool { return f.Severity == domain.SeverityFail })
	next := "ask_you"
	if fails && l.take.Round < MaxRounds {
		next = "repair"
	}
	return queue.Result{Output: map[string]any{"passed": !fails, "findings": find, "next": next, "round": l.take.Round}, Apply: func(t *store.T) error {
		k, err := t.Take(l.take.ID)
		if err != nil {
			return err
		}
		k.Findings, k.Status = append(k.Findings, find...), domain.TakePassed
		if fails {
			k.Status = domain.TakeRejected
		}
		if err := t.SaveTake(k); err != nil {
			return err
		}
		if murmur && !fails {
			var busy domain.Conflict
			if _, err := p.Resound(t, k.ID, soundInput{SameSound: true}); err != nil && !errors.As(err, &busy) {
				return err
			}
		}
		s, err := t.Shot(k.ShotID)
		if err != nil {
			return err
		}
		if next == "repair" {
			_, err := p.enqueueRepair(t, s, k, k.Round+1, When{Priority: r.Job.Priority})
			return err
		}
		return settle(t, s, k.ID)
	}}, nil
}

// soundSpeaks finds words that only the sound step can have made: the lines of a take are recorded beforehand, so
// when all of them are heard, whatever else is heard was mumbled by the sound model. New sound takes minutes, a new
// picture takes half an hour. It comes from moving lips, so another seed mumbles in the same place.
func soundSpeaks(m adapter.Measurement, k domain.Take) (adapter.Measurement, bool) {
	heard, _ := m.Measured["heard"].(string)
	if k.Sound == nil || heard == "" || len(k.Spec.Dialogue) > 0 && k.Voice == nil {
		return m, false
	}
	script := ""
	for _, d := range k.Spec.Dialogue {
		script += " " + d.Line
	}
	if !strings.Contains(" "+onlyWords(heard)+" ", " "+onlyWords(script)+" ") && script != "" {
		return m, false
	}
	found := false
	m.Findings = slices.Clone(m.Findings)
	for i, f := range m.Findings {
		if f.Code == "F-WORDS" && f.Severity == domain.SeverityFail {
			m.Findings[i].Severity, found = domain.SeverityWarn, true
			m.Findings[i].Detail += " The other words came from the sound, not from the picture, so they are taken out of the sound."
		}
	}
	return m, found
}

var numbers = strings.Fields("zero one two three four five six seven eight nine ten eleven twelve")

// onlyWords leaves lower-case words with one space between them. Small numbers are written out, as in a script.
func onlyWords(s string) string {
	ws := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(s, "'", "")), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range ws {
		if n, err := strconv.Atoi(w); err == nil && n >= 0 && n < len(numbers) {
			ws[i] = numbers[n]
		}
	}
	return strings.Join(ws, " ")
}

// plannedCuts takes the cuts out of the findings that the shot asked for. A missing one only warns: a cut between
// two similar pictures is hard to measure.
func plannedCuts(m adapter.Measurement, want int) adapter.Measurement {
	m.Findings = slices.DeleteFunc(slices.Clone(m.Findings), func(f domain.Finding) bool { return f.Code == "F-CUT" })
	if got, ok := m.Measured["hard_cuts"].(float64); ok && int(got) != want {
		m.Findings = append(m.Findings, domain.Finding{Code: "F-CUT", Severity: domain.SeverityWarn, Detail: fmt.Sprintf("The shot has %d cuts, and %d were seen.", want, int(got))})
	}
	return m
}

type Fix struct {
	Field string `json:"field"`
	Value string `json:"value"`
	Why   string `json:"why"`
}

// apply changes one field. An unusable answer still gives a new take, with only a new seed.
func (f *Fix) apply(s domain.ShotSpec) domain.ShotSpec {
	if len(s.Cuts) > 0 && f.Field != "seed" { // the wording is in the cuts, which are the user's
		f.Field, f.Value, f.Why = "seed", "", f.Why+" The shot has cuts, so their wording was left alone."
		return s
	}
	field := map[string]*string{"action": &s.Action, "framing": &s.Framing, "camera": &s.Camera, "sound": &s.Sound}[f.Field]
	v := strings.TrimSpace(f.Value)
	if field == nil || v == "" || v == *field || negation.MatchString(v) {
		if f.Field != "seed" {
			f.Why = "The suggested change couldn't be used, so only the seed changed."
		}
		f.Field, f.Value = "seed", ""
		return s
	}
	*field = v
	return s
}

func (f Fix) String() string {
	if f.Field == "seed" {
		return "New seed, same wording. " + f.Why
	}
	return fmt.Sprintf("Changed the %s to %q. %s", f.Field, f.Value, f.Why)
}

func (p *Pipeline) repair(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in repairInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	k := l.take
	fix := Fix{Field: "seed", Why: "The wording is clear, and this take missed it."}
	if missed := planned(k.Findings); r.Job.Agent != nil && len(missed) > 0 { // the words are what can be changed about that
		spec, why, err := askReword(ctx, l, k.Spec, k.Spec, missed)
		if err != nil {
			return res, err
		}
		text := "Changed the words: " + why
		if store.SameSpec(spec, k.Spec) {
			text = "New seed, same wording. " + why
		}
		return queue.Result{Output: map[string]any{"why": why, "after": spec}, Apply: func(t *store.T) error {
			s, err := t.Shot(k.ShotID)
			if err != nil {
				return err
			}
			_, err = p.startTake(t, s, domain.Take{ShotID: s.ID, Round: in.Round, Seed: seed(), Change: text, Spec: spec, Quality: k.Quality}, When{Priority: r.Job.Priority})
			return err
		}}, nil
	}
	if r.Job.Agent != nil {
		if fix, err = p.askForFix(ctx, l); err != nil {
			return
		}
	}
	spec, sd := k.Spec, k.Seed
	spec = fix.apply(spec)
	if fix.Field == "seed" {
		sd = seed()
	}
	return queue.Result{Output: fix, Apply: func(t *store.T) error {
		s, err := t.Shot(k.ShotID)
		if err != nil {
			return err
		}
		_, err = p.startTake(t, s, domain.Take{ShotID: s.ID, Round: in.Round, Seed: sd, Change: fix.String(), Spec: spec, Quality: k.Quality}, When{Priority: r.Job.Priority})
		return err
	}}, nil
}

// planned picks the findings that say that the take doesn't show its plan.
func planned(fs []domain.Finding) (out []string) {
	for _, f := range fs {
		if f.Severity == domain.SeverityFail && strings.HasPrefix(f.Code, "W-") {
			out = append(out, f.Detail)
		}
	}
	return
}

func (p *Pipeline) askForFix(ctx context.Context, l loaded) (Fix, error) {
	k := l.take
	var q strings.Builder
	fmt.Fprintf(&q, "Current shot:\naction: %s\nframing: %s\ncamera: %s\nsound: %s\n\nFindings:\n", k.Spec.Action, k.Spec.Framing, k.Spec.Camera, k.Spec.Sound)
	for _, f := range k.Findings {
		if f.Severity == domain.SeverityFail {
			fmt.Fprintf(&q, "- %s\n", f.Detail)
		}
	}
	if k.Change != "" {
		fmt.Fprintf(&q, "\nThe previous change, which was not enough: %s\n", k.Change)
	}
	fields := []string{"action", "framing", "camera", "sound", "seed"}
	if stage(k.Spec, l.refs) != nil { // the set decides where the camera is
		fields = []string{"action", "sound", "seed"}
	}
	return chat[Fix](ctx, l, adapter.ChatRequest{User: q.String(), Schema: obj(map[string]any{"field": enum(fields...), "value": typ("string"), "why": typ("string")})})
}

// --- Library and story steps

type referenceInput struct {
	Role   string `json:"role"`
	Prompt string `json:"prompt"`
}

func (p *Pipeline) Generate(t *store.T, itemID, role, prompt string, w When) (domain.Job, error) {
	i, err := t.Item(itemID)
	if err != nil {
		return domain.Job{}, err
	}
	if i.Kind == domain.KindVoice && role == "audio" {
		return p.designVoice(t, i, prompt, w)
	}
	if role == "audio" || role == plateRole || !slices.Contains(domain.FileRoles, role) {
		return domain.Job{}, domain.Bad("Choose which picture to make: front, side, back, full, detail or other.")
	}
	if i.Kind == domain.KindVoice || i.Kind == domain.KindSound {
		return domain.Job{}, domain.Bad("%s is sound. Upload a sound file instead.", i.Name)
	}
	if i.Latest.Description == "" && strings.TrimSpace(prompt) == "" {
		return domain.Job{}, domain.Bad("Describe %s before you generate a picture.", i.Name)
	}
	return t.Enqueue(store.NewJob{ProjectID: i.ProjectID, ItemID: itemID, Type: "reference", Agent: domain.RoleCasting, Title: fmt.Sprintf("Make %s picture: %s", role, i.Name), Priority: w.Priority, RunAfter: w.RunAfter, DependsOn: w.after, Input: referenceInput{role, prompt}})
}

var viewText = map[string]string{
	"front": "Front view, chest-up, facing the camera", "side": "Three-quarter view from the side, waist-up", "back": "Seen from behind",
	"full": "Full-length view, everything from top to bottom in frame", "detail": "Close-up of the most distinctive detail", "other": "Clear overall view",
}

// Sheet makes the views of a person or their clothes that are still missing. Each one is made from those before it,
// so the back belongs to the same coat as the front.
func (p *Pipeline) Sheet(t *store.T, itemID string, w When) ([]domain.Job, error) {
	i, err := t.Item(itemID)
	if err != nil {
		return nil, err
	}
	views := map[string][]string{domain.KindCharacter: {"front", "side", "back"}, domain.KindOutfit: {"full", "back", "detail"}, domain.KindProp: {"full", "detail"}}[i.Kind]
	if views == nil {
		return nil, domain.Bad("A sheet is for characters, clothes and props.")
	}
	jobs := []domain.Job{}
	for _, v := range views {
		if slices.ContainsFunc(i.Latest.Files, func(f domain.AssetFile) bool { return f.Role == v }) {
			continue
		}
		if len(jobs) > 0 {
			w.after = []string{jobs[len(jobs)-1].ID}
		}
		j, err := p.Generate(t, itemID, v, "", w)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	if len(jobs) == 0 {
		return nil, domain.Bad("%s already has every view of a sheet.", i.Name)
	}
	return jobs, nil
}

func (p *Pipeline) reference(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in referenceInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var item domain.LibraryItem
	var parent *domain.LibraryItem
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if item, err = t.Item(*r.Job.ItemID); err == nil && item.ParentID != nil {
			var x domain.LibraryItem
			x, err = t.Item(*item.ParentID)
			parent = &x
		}
		return
	})
	if err != nil {
		return
	}
	pick := func(v domain.ItemVersion, max int) []domain.AssetFile {
		fs := slices.DeleteFunc(slices.Clone(v.Files), func(f domain.AssetFile) bool { return !strings.HasPrefix(f.Mime, "image/") })
		return byRole(fs)[:min(len(fs), max)]
	}
	own := pick(item.Latest, 2)
	files := slices.Clone(own)
	view := viewText[in.Role]
	if item.Kind == domain.KindCharacter && in.Role != "detail" { // a suit and tie in the photo of a face came back in a shot, under the right jacket
		view += ", wearing a plain grey crew-neck T-shirt"
	}
	if item.Kind == domain.KindPlace && in.Role == "front" {
		view = "Wide view of the whole place, empty of people"
	}
	var q strings.Builder
	if len(own) > 0 {
		q.WriteString("The same subject as in <Picture 1>, identical in every detail. ")
	}
	desc := noStop(item.Latest.Description)
	if parent != nil && (item.Kind == domain.KindOutfit || item.Kind == domain.KindJewellery) {
		pv := parent.Latest
		if parent.Approved != nil {
			pv = *parent.Approved
		}
		if pp := pick(pv, 1); len(pp) > 0 {
			files = append(files, pp...)
			fmt.Fprintf(&q, "The person from <Picture %d>, with the same face and hair, wearing ", len(files))
		} else {
			q.WriteString(noStop(pv.Description) + ", wearing ")
		}
	}
	q.WriteString(desc + ". " + view + ". ")
	if s := strings.TrimSpace(in.Prompt); s != "" {
		q.WriteString(sentence(s) + " ")
	}
	if item.Kind == domain.KindPlace {
		q.WriteString(sentence(l.project.Style))
	} else {
		q.WriteString(l.agent.Instructions)
	}
	m := adapter.MediaRequest{Kind: "image", Prompt: strings.TrimSpace(q.String()), Width: 1536, Height: 2048, Seed: seed()}
	if item.Kind == domain.KindPlace {
		m.Width, m.Height = 2048, 1152
	}
	if m.Images, err = p.blobs(files); err != nil {
		return
	}
	f, err := p.media(ctx, r, l, m, filepath.Join("library", store.Slug(item.Kind+"-"+item.Name)), in.Role)
	if err != nil {
		return
	}
	return queue.Result{Output: map[string]any{"prompt": m.Prompt, "seed": m.Seed, "file": f.Name}, Apply: func(t *store.T) error {
		_, err := t.AttachFile(item.ID, in.Role, f)
		return err
	}}, nil
}

type writeInput struct {
	SceneID string `json:"scene_id"`
	Brief   string `json:"brief"`
	Shots   int    `json:"shots"`
}

func (p *Pipeline) Write(t *store.T, sceneID, brief string, shots int, w When) (domain.Job, error) {
	s, err := t.Scene(sceneID)
	if err != nil {
		return domain.Job{}, err
	}
	if strings.TrimSpace(brief) == "" {
		return domain.Job{}, domain.Bad("Tell the writer what happens in this scene.")
	}
	if shots < 0 || shots > 20 {
		return domain.Job{}, domain.Bad("The writer makes up to 20 shots at a time.")
	}
	proj, err := t.SceneProject(sceneID)
	if err != nil {
		return domain.Job{}, err
	}
	return t.Enqueue(store.NewJob{ProjectID: proj.ID, Type: "write", Agent: domain.RoleWriter, Title: "Write shots: " + s.Title, Priority: w.Priority, RunAfter: w.RunAfter, Input: writeInput{sceneID, brief, shots}})
}

type written struct {
	Shots []struct {
		Title     string  `json:"title"`
		Action    string  `json:"action"`
		Framing   string  `json:"framing"`
		Camera    string  `json:"camera"`
		Sound     string  `json:"sound"`
		DurationS float64 `json:"duration_s"`
		Dialogue  []struct {
			Speaker string `json:"speaker"`
			Line    string `json:"line"`
			Manner  string `json:"manner"`
		} `json:"dialogue"`
		Items []string `json:"items"`
		Cuts  []struct {
			Seconds float64  `json:"seconds"`
			Seen    []string `json:"seen"`
			View    string   `json:"view"`
			Framing string   `json:"framing"`
			Camera  string   `json:"camera"`
			Start   string   `json:"start"`
			Action  string   `json:"action"`
			End     string   `json:"end"`
			Lines   []struct {
				Speaker string `json:"speaker"`
				Line    string `json:"line"`
				Manner  string `json:"manner"`
			} `json:"lines"`
		} `json:"cuts"`
	} `json:"shots"`
}

func (p *Pipeline) write(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in writeInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var scene domain.Scene
	var items []domain.LibraryItem
	var before []domain.Shot
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if scene, err = t.Scene(in.SceneID); err != nil {
			return
		}
		if before, err = t.Shots(in.SceneID); err != nil {
			return
		}
		all, err := t.Items(l.project.ID, "")
		for _, i := range all {
			if i.Approved != nil {
				items = append(items, i)
			}
		}
		return
	})
	if err != nil {
		return
	}
	byName, names, views := map[string]domain.LibraryItem{}, []string{}, []string{}
	var q strings.Builder
	fmt.Fprintf(&q, "%s\n\n%s\nProject: %s\n%s\n\nScene: %s\n%s\n\nLibrary items you can use:\n", writeRules, moveList(), l.project.Name, l.project.Description, scene.Title, scene.Description)
	for _, i := range items {
		n := i.Name
		if _, dup := byName[strings.ToLower(n)]; dup { // names are unique per kind only
			n += " (" + i.Kind + ")"
		}
		byName[strings.ToLower(n)] = i
		names = append(names, n)
		// With names alone the writer put a wooden bench into a kitchen of steel.
		fmt.Fprintf(&q, "- %s: %s — %s\n", i.Kind, n, noStop(i.Approved.Description))
		if i.Kind != domain.KindPlace {
			continue
		}
		w, h, err := store.FrameSize(l.project.Aspect)
		if err != nil {
			return res, err
		}
		for _, v := range plateNames(*i.Approved) {
			sees, err := inView(i.Approved.Set, v, w, h)
			if err != nil {
				continue // the set was changed after this picture
			}
			if !slices.Contains(views, v) {
				views = append(views, v)
			}
			fmt.Fprintf(&q, "  view %q shows: %s\n", v, strings.Join(sees, ", "))
		}
	}
	if len(before) > 0 {
		q.WriteString("\nShots already in this scene:\n")
		for _, s := range before {
			fmt.Fprintf(&q, "- %s: %s\n", s.Title, s.Spec.Action)
		}
	}
	if l.project.Aspect == "9:16" {
		q.WriteString("\nThe film is watched upright on a phone. Frame one person, or two people close together, in the upper two thirds, and prefer medium shots and close-ups. " +
			"The first shot of an episode shows a face and something at stake within two seconds, and the last shot ends on an open question.\n")
	}
	fmt.Fprintf(&q, "\nBrief: %s\n", in.Brief)
	if in.Shots > 0 {
		fmt.Fprintf(&q, "Write exactly %d shots.\n", in.Shots)
	}
	s, item, speaker := typ("string"), typ("string"), typ("string")
	people := []string{}
	for _, n := range names {
		if byName[strings.ToLower(n)].Kind == domain.KindCharacter {
			people = append(people, n)
		}
	}
	if len(names) > 0 {
		item = enum(names...)
	}
	lines := arr(inOrder{{"speaker", speaker}, {"line", s}, {"manner", s}})
	if len(people) > 0 {
		lines = arr(inOrder{{"speaker", enum(people...)}, {"line", s}, {"manner", s}})
	}
	seen := arr(speaker)
	if len(people) > 0 {
		seen = arr(enum(people...))
	}
	cut := inOrder{{"seen", seen}, {"view", enum(append(slices.Clone(views), "none")...)}, {"framing", s}, {"camera", s}, {"start", s}, {"action", s}, {"lines", lines}, {"end", s}, {"seconds", map[string]any{"type": "number", "minimum": 1.5, "maximum": 10}}}
	schema := inOrder{{"shots", arr(inOrder{{"title", s}, {"action", map[string]any{"type": "string", "description": "the whole shot in one sentence"}}, {"items", arr(item)}, {"sound", s}, {"cuts", arr(cut)}})}}
	var w written
	var bad []string
	ask, tries := q.String(), 0
	for tries = 1; ; tries++ {
		if w, err = chat[written](ctx, l, adapter.ChatRequest{User: ask, Schema: schema, MaxTokens: 8000}); err != nil {
			return
		}
		if len(w.Shots) == 0 {
			return res, errNoShots
		}
		bad = writingProblems(w, sceneSeconds(scene.Description))
		lost, err := p.lostFacts(ctx, l, strings.TrimSpace(scene.Description+"\n"+in.Brief), w)
		if err != nil {
			return res, err
		}
		if bad = append(bad, lost...); len(bad) == 0 || tries == writeTries {
			break
		}
		was, _ := json.Marshal(w)
		ask = fmt.Sprintf("%s\nYour last answer:\n%s\n\nCorrect only this and send all shots again:\n- %s\n", q.String(), was, strings.Join(bad, "\n- "))
	}
	out := map[string]any{"answer": w, "tries": tries, "left_wrong": bad}
	return queue.Result{Output: out, Apply: func(t *store.T) error {
		unknown, made := []string{}, []string{}
		for _, x := range w.Shots {
			spec := domain.ShotSpec{Action: x.Action, Framing: x.Framing, Camera: x.Camera, Sound: x.Sound, DurationS: min(max(x.DurationS, 4), 15)}
			ids := []string{}
			use := func(n string) (domain.LibraryItem, bool) {
				i, ok := byName[strings.ToLower(strings.TrimSpace(n))]
				if !ok {
					unknown = append(unknown, n)
				} else if !slices.Contains(ids, i.ID) {
					ids = append(ids, i.ID)
				}
				return i, ok
			}
			for _, n := range x.Items {
				use(n)
			}
			say := func(who, line, manner string, cut int) {
				if i, ok := use(who); ok && i.Kind == domain.KindCharacter && strings.TrimSpace(line) != "" {
					spec.Dialogue = append(spec.Dialogue, domain.DialogueLine{SpeakerItemID: i.ID, Line: line, Manner: manner, Cut: cut})
					for _, v := range items { // the character's voice comes along with the line
						if v.Kind == domain.KindVoice && v.ParentID != nil && *v.ParentID == i.ID {
							if !slices.Contains(ids, v.ID) {
								ids = append(ids, v.ID)
							}
						}
					}
				}
			}
			for _, d := range x.Dialogue {
				say(d.Speaker, d.Line, d.Manner, 0)
			}
			for n, c := range x.Cuts[:min(6, len(x.Cuts))] {
				cut := domain.Cut{Seconds: min(max(c.Seconds, 1.5), 10), Framing: c.Framing, Camera: c.Camera, Action: wholeAction(c.Start, c.Action, c.End)}
				if slices.Contains(views, c.View) {
					cut.View = rightSide(c.View, c.Framing, views)
				}
				for _, who := range c.Seen {
					if i, ok := use(who); ok && i.Kind == domain.KindCharacter {
						cut.Seen = append(cut.Seen, i.ID)
					}
				}
				spec.Cuts = append(spec.Cuts, cut)
				for _, d := range c.Lines {
					say(d.Speaker, d.Line, d.Manner, n+1)
				}
			}
			if len(spec.Cuts) == 1 {
				c := spec.Cuts[0]
				spec.Action, spec.Framing, spec.Camera, spec.View, spec.DurationS, spec.Cuts = c.Action, c.Framing, c.Camera, c.View, max(c.Seconds, 4), nil
			}
			ids = withClothes(ids, items)
			title := x.Title
			if strings.TrimSpace(title) == "" {
				title = "Untitled shot"
			}
			sh, err := t.CreateShot(in.SceneID, title, spec, ids)
			if err != nil {
				return err
			}
			made = append(made, sh.ID)
		}
		out["shot_ids"], out["unknown_items"] = made, unknown
		return nil
	}}, nil
}
