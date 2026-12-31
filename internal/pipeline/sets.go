package pipeline

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
	"github.com/piwi3910/video-framework/sets"
)

// setLook goes into the names of stored set pictures. Raise it when sets/render.py draws differently.
const setLook = 2

// Mannequins get these colours in the order of the actors, and the prompt names them.
var mannequins = []struct{ name, color string }{
	{"red", "#d33a2c"}, {"blue", "#2f5fd0"}, {"yellow", "#e0b32a"}, {"green", "#3c9a4a"}, {"purple", "#7d4bb3"}, {"orange", "#e07b28"}, {"pink", "#e387b4"}, {"black", "#2b2b2e"},
}

func refsOf(t *store.T, s domain.Shot) (out []RefItem, err error) {
	for _, r := range s.Refs {
		x := RefItem{}
		if x.Item, err = t.Item(r.ItemID); err != nil {
			return
		}
		if x.Version, err = t.Version(r.VersionID); err != nil {
			return
		}
		out = append(out, x)
	}
	return
}

// stage is the pinned place whose set the shot is staged in, or nil.
func stage(spec domain.ShotSpec, refs []RefItem) *RefItem {
	if spec.Staging == nil {
		return nil
	}
	i := slices.IndexFunc(refs, func(r RefItem) bool { return r.Item.Kind == domain.KindPlace && r.Version.HasSet() })
	if i < 0 {
		return nil
	}
	return &refs[i]
}

// setRequest turns a staging into a render request. It names what is missing in the set.
func setRequest(place RefItem, g domain.Staging, refs []RefItem) (q adapter.SetRequest, err error) {
	code, err := place.Version.SetCode()
	if err != nil {
		return q, domain.Bad("The set of %s can't be read: %v", place.Item.Name, err)
	}
	has := func(l []struct{ Name string }, n string) bool {
		return slices.ContainsFunc(l, func(x struct{ Name string }) bool {
			return strings.EqualFold(strings.TrimSpace(x.Name), strings.TrimSpace(n))
		})
	}
	q = adapter.SetRequest{Action: adapter.SetStill, Set: place.Version.Set, Camera: g.Camera}
	if g.Camera == "" {
		if g.CustomCamera == nil {
			return q, domain.Bad("Choose a camera for the staging.")
		}
		q.Camera = g.CustomCamera
	} else if !has(code.Cameras, g.Camera) {
		return q, domain.Bad("The set of %s has no camera called %q. Choose another one in the staging.", place.Item.Name, g.Camera)
	}
	if len(g.Actors) > len(mannequins) {
		return q, domain.Bad("A staging takes up to %d actors.", len(mannequins))
	}
	names := map[string]string{}
	for _, r := range refs {
		if r.Item.Kind == domain.KindCharacter {
			names[r.Item.ID] = r.Item.Name
		}
	}
	seen := map[string]bool{}
	for i, a := range g.Actors {
		n := names[a.ItemID]
		if n == "" {
			return q, domain.Bad("Someone in the staging isn't pinned to this shot. Pin the character, or remove them from the staging.")
		}
		if seen[a.ItemID] {
			return q, domain.Bad("%s is in the staging twice.", n)
		}
		seen[a.ItemID] = true
		for _, m := range append([]string{a.Mark}, a.Path...) {
			if !has(code.Marks, m) {
				return q, domain.Bad("The set of %s has no mark called %q. Choose another one for %s.", place.Item.Name, m, n)
			}
		}
		x := adapter.SetActor{Name: n, Mark: a.Mark, Color: mannequins[i].color, Facing: a.Facing, Height: a.Height, Path: a.Path}
		if other := names[a.Facing]; other != "" {
			x.Facing = other
		}
		q.Actors = append(q.Actors, x)
	}
	return
}

// staged reports whether a new take needs its set rendered first, and refuses a staging that can't work.
func (p *Pipeline) staged(t *store.T, proj domain.Project, s domain.Shot, spec domain.ShotSpec) (bool, error) {
	if spec.Staging == nil {
		return false, nil
	}
	refs, err := refsOf(t, s)
	if err != nil {
		return false, err
	}
	place := stage(spec, refs)
	if place == nil {
		return false, nil
	}
	if _, err := setRequest(*place, *spec.Staging, refs); err != nil {
		return false, err
	}
	_, err = setModel(t, proj.ID)
	return err == nil, err
}

// setModel is the service that a project uses for sets.
func setModel(t *store.T, projectID string) (m domain.Model, err error) {
	a, err := t.AgentFor(projectID, domain.RoleSetRenderer)
	if err != nil {
		return
	}
	if a.ModelID == nil {
		return m, domain.Busy("The Set renderer has no model yet. Choose one under Agents and models.")
	}
	return t.Model(*a.ModelID)
}

// layoutText tells the video model what the plain picture or clip is for. n is the picture's number.
// The looks have to come from the photos: without this the model draws the grey room and the mannequins.
func layoutText(g *domain.Staging, n, place int, subject map[string]int) (def, keep, shot string) {
	it, what := fmt.Sprintf("<Picture %d>", n), "3D layout"
	if g.Motion {
		it, what = "<Video 1>", "3D blocking clip"
	}
	who := []string{}
	for i, a := range g.Actors {
		if s := subject[a.ItemID]; s > 0 && i < len(mannequins) {
			who = append(who, fmt.Sprintf("the %s mannequin marks <Subject %d>", mannequins[i].name, s))
		}
	}
	def = fmt.Sprintf("%s is a plain %s of <Subject %d>", it, what, place)
	if len(who) > 0 {
		def += ": " + strings.Join(who, ", ")
	}
	def += "."
	const standIns = "its plain surfaces and mannequins are only stand-ins, replaced by the real people, materials and light described here"
	if g.Motion {
		return def, it + " (camera movement and blocking): fully_preserved — camera path, framing, positions, timing and who is in front of whom follow " + it + "; " + standIns + ".",
			"The camera and every person move as in " + it + "."
	}
	return def, it + " (image): reference — positions, room layout and camera angle follow " + it + "; " + standIns + ".",
		"The camera angle, the room layout and every position match " + it + "."
}

// setPictures is how many of the prompt's pictures are rendered from the set.
func (pr Prompt) setPictures() int {
	if pr.Layout == "still" {
		return 1
	}
	return 0
}

// SetFile finds a stored set picture.
func (p *Pipeline) SetFile(proj domain.Project, name string) domain.AssetFile {
	id, ext, _ := strings.Cut(name, ".")
	mime := map[string]string{"png": "image/png", "mp4": "video/mp4"}[ext]
	return domain.AssetFile{ID: id, Role: "other", Name: name, Mime: mime, URL: "/api/projects/" + proj.ID + "/set-files/" + name, Path: "projects/" + proj.Slug + "/sets/" + name}
}

// setPicture renders a still or a clip once. The same request gives the stored file, so nothing in the database points to it.
func (p *Pipeline) setPicture(ctx context.Context, m domain.Model, proj domain.Project, q adapter.SetRequest) (f domain.AssetFile, err error) {
	key, err := json.Marshal([]any{setLook, m.Adapter, q})
	if err != nil {
		return
	}
	id := fmt.Sprintf("%x", sha256.Sum256(key))
	for _, ext := range []string{".png", ".mp4"} { // the practice model answers a clip with a picture
		f = p.SetFile(proj, id+ext)
		if st, e := os.Stat(p.S.Abs(f)); e == nil {
			f.Size = st.Size()
			return f, nil
		}
	}
	a, err := adapter.For(m)
	if err != nil {
		return f, queue.Permanent{Err: err}
	}
	b, err := a.Set(ctx, m, q)
	if err != nil {
		if errors.Is(err, adapter.ErrUnsupported) {
			err = queue.Permanent{Err: err}
		}
		return
	}
	ext := map[string]string{"image/png": ".png", "video/mp4": ".mp4"}[store.Sniff(b.Data)]
	if ext == "" {
		return f, fmt.Errorf("%s sent neither a picture nor a video", m.Name)
	}
	f = p.SetFile(proj, id+ext)
	f.Size = int64(len(b.Data))
	full := p.S.Abs(f)
	if err = os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".in-*")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b.Data)
	if err = errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return
	}
	return f, os.Rename(tmp.Name(), full)
}

// renderSet makes the still or the clip that guides a take.
func (p *Pipeline) renderSet(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	place := stage(l.take.Spec, l.refs)
	if place == nil {
		return res, queue.Permanent{Err: errors.New("the place of this shot has no set")}
	}
	q, err := setRequest(*place, *l.take.Spec.Staging, l.refs)
	if err != nil {
		return
	}
	size := store.FrameSize // a clip has to be exactly as big as the take
	if l.take.Quality == domain.QualityDraft {
		size = store.DraftSize
	}
	if q.Width, q.Height, err = size(l.project.Aspect); err != nil {
		return
	}
	if l.take.Spec.Staging.Motion {
		// As long as the take: a shorter clip would leave the end without a guide.
		q.Action, q.Frames = adapter.SetClip, Frames(l.take.Spec.DurationS)
		if l.take.Voice != nil { // the spoken lines can make a take longer
			sec, err := wavSeconds(p.S.Abs(*l.take.Voice))
			if err != nil {
				return res, err
			}
			q.Frames = int(math.Round(sec * exportFPS))
		}
	}
	f, err := p.setPicture(ctx, l.model, l.project, q)
	return queue.Result{Output: f}, err
}

// addSet adds what the set_render job made to the request for the video model.
func (p *Pipeline) addSet(ctx context.Context, j domain.Job, proj domain.Project, pr Prompt, q *adapter.MediaRequest) error {
	if pr.Layout == "" {
		return nil
	}
	var out domain.AssetFile
	err := p.S.Do(ctx, func(t *store.T) error {
		for _, d := range j.DependsOn {
			dep, err := t.Job(d)
			if err != nil {
				return err
			}
			if dep.Type == "set_render" {
				return json.Unmarshal(dep.Output, &out)
			}
		}
		return queue.Permanent{Err: errors.New("the set of this take was not rendered")}
	})
	if err != nil {
		return err
	}
	b, err := p.blobs([]domain.AssetFile{p.SetFile(proj, out.Name)})
	if err != nil {
		return err
	}
	if pr.Layout == "still" {
		q.Images = append(q.Images, b...)
	} else if b[0].Mime == "video/mp4" { // the practice model has only a picture, which no video model could use
		q.Videos = b
	}
	return nil
}

// --- Previews: the GUI waits for these, so they are small and don't go through the queue.

func (p *Pipeline) preview(ctx context.Context, m domain.Model, proj domain.Project, q adapter.SetRequest) (f domain.AssetFile, err error) {
	if q.Width, q.Height, err = store.FrameSize(proj.Aspect); err != nil {
		return
	}
	q.Width, q.Height = q.Width/2, q.Height/2
	return p.setPicture(ctx, m, proj, q)
}

// PreviewSet shows the empty set through one of its cameras. Without a version it is the latest one.
func (p *Pipeline) PreviewSet(ctx context.Context, itemID, versionID, camera string) (f domain.AssetFile, err error) {
	var i domain.LibraryItem
	var v domain.ItemVersion
	var proj domain.Project
	var m domain.Model
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if i, err = t.Item(itemID); err != nil {
			return
		}
		v = i.Latest
		if versionID != "" {
			if v, err = t.Version(versionID); err != nil {
				return
			}
		}
		if v.ItemID != itemID || !v.HasSet() {
			return domain.Bad("%s has no set yet.", i.Name)
		}
		if proj, err = t.Project(i.ProjectID); err != nil {
			return
		}
		m, err = setModel(t, proj.ID)
		return
	})
	if err != nil {
		return
	}
	q, err := setRequest(RefItem{i, v}, domain.Staging{Camera: camera}, nil)
	if err != nil {
		return
	}
	return p.preview(ctx, m, proj, q)
}

// PreviewShot shows a staging before it is saved.
func (p *Pipeline) PreviewShot(ctx context.Context, shotID string, g domain.Staging) (f domain.AssetFile, err error) {
	var proj domain.Project
	var m domain.Model
	var refs []RefItem
	err = p.S.Do(ctx, func(t *store.T) error {
		s, err := t.Shot(shotID)
		if err != nil {
			return err
		}
		if proj, err = t.ShotProject(shotID); err != nil {
			return err
		}
		if refs, err = refsOf(t, s); err != nil {
			return err
		}
		m, err = setModel(t, proj.ID)
		return err
	})
	if err != nil {
		return
	}
	place := stage(domain.ShotSpec{Staging: &g}, refs)
	if place == nil {
		return f, domain.Bad("No place in this shot has a set. Build one in the library, approve it and update the shot's items.")
	}
	q, err := setRequest(*place, g, refs)
	if err != nil {
		return
	}
	return p.preview(ctx, m, proj, q)
}

// --- Making a set

func (p *Pipeline) askSets(ctx context.Context, projectID string, q adapter.SetRequest) (adapter.Blob, error) {
	var m domain.Model
	if err := p.S.Do(ctx, func(t *store.T) (err error) { m, err = setModel(t, projectID); return }); err != nil {
		return adapter.Blob{}, err
	}
	a, err := adapter.For(m)
	if err != nil {
		return adapter.Blob{}, err
	}
	return a.Set(ctx, m, q)
}

// SaveSet stores a set that a person edited, after the service has checked it. nil removes the set.
func (p *Pipeline) SaveSet(ctx context.Context, itemID string, set json.RawMessage) (i domain.LibraryItem, err error) {
	if err = p.S.Do(ctx, func(t *store.T) (err error) { i, err = t.Item(itemID); return }); err != nil {
		return
	}
	if (domain.ItemVersion{Set: set}).HasSet() {
		if _, err = p.askSets(ctx, i.ProjectID, adapter.SetRequest{Action: adapter.SetCheck, Set: set}); err != nil {
			return
		}
	}
	err = p.S.Do(ctx, func(t *store.T) (err error) { i, err = t.SaveSet(itemID, set); return })
	return
}

type setInput struct {
	Note    string `json:"note"`
	Plates  bool   `json:"plates"`
	Approve bool   `json:"approve"`
}

// BuildSet queues the set builder for a place.
func (p *Pipeline) BuildSet(t *store.T, itemID, note string, plates bool, w When) (domain.Job, error) {
	return p.buildSetAfter(t, itemID, setInput{strings.TrimSpace(note), plates, plates}, w)
}

// canBuildSets tells whether the agents that make sets have their models.
func canBuildSets(t *store.T, projectID string) (bool, error) {
	for _, role := range []string{domain.RoleSetBuilder, domain.RoleSetRenderer} {
		if a, err := t.AgentFor(projectID, role); err != nil || a.ModelID == nil {
			return false, err
		}
	}
	return true, nil
}

func (p *Pipeline) buildSetAfter(t *store.T, itemID string, in setInput, w When) (domain.Job, error) {
	i, err := t.Item(itemID)
	if err != nil {
		return domain.Job{}, err
	}
	if i.Kind != domain.KindPlace {
		return domain.Job{}, domain.Bad("Only places have a set.")
	}
	if i.Latest.Description == "" {
		return domain.Job{}, domain.Bad("Describe %s before you build its set.", i.Name)
	}
	if _, err := setModel(t, i.ProjectID); err != nil {
		return domain.Job{}, err
	}
	return t.Enqueue(store.NewJob{ProjectID: i.ProjectID, ItemID: itemID, Type: "set_build", Agent: domain.RoleSetBuilder, Title: "Build set: " + i.Name, Priority: w.Priority, RunAfter: w.RunAfter, DependsOn: w.after, Input: in})
}

// setRules are what went wrong with sets before.
const setRules = `- Tables, shelves and ledges are bare: loose things such as cups and candles are props of the shots.
- Beams, posts, steps and ledges are boxes. A counter is only for kitchen units.
- Windows stand where the pictures show them. The main window is in the back wall when people sit or stand in front of it.
- People need room to stand and walk: at least 0.8 m of free floor on every side of the main table where somebody stands. Make a narrow room wider for it. One mark on each side where two people talk to each other.
- The first camera is called "wide". It stands near the front wall, 1.5 high, looks straight at the back wall and shows the main furniture and the places of all people.
- Then one camera for each place of a person, such as "left person" and "right person": 1.45 high, on the front side, 2 to 3 metres away, lens 35 to 45. It looks past the opposite side at that place, with a part of the main furniture along the lower edge.
- Then one camera for the door or another corner that matters. 3 to 5 cameras in all, every one inside the room with nothing in front of it.`

const (
	maxSetPictures = 4
	setTries       = 6 // each takes seconds, and most refusals are one object a little too far
	setLooks       = 2 // times the builder compares a render with the pictures
)

// setViews renders the set from its first two cameras.
func (p *Pipeline) setViews(ctx context.Context, projectID string, set json.RawMessage) (out []adapter.Blob, err error) {
	var code struct {
		Cameras []struct {
			Name string `json:"name"`
		} `json:"cameras"`
	}
	if err = json.Unmarshal(set, &code); err != nil {
		return
	}
	for _, c := range code.Cameras[:min(2, len(code.Cameras))] {
		b, err := p.askSets(ctx, projectID, adapter.SetRequest{Action: adapter.SetStill, Set: set, Camera: c.Name, Width: 768, Height: 768})
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return
}

func (p *Pipeline) buildSet(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in setInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var i domain.LibraryItem
	if err = p.S.Do(ctx, func(t *store.T) (err error) { i, err = t.Item(*r.Job.ItemID); return }); err != nil {
		return
	}
	b, err := p.askSets(ctx, l.project.ID, adapter.SetRequest{Action: adapter.SetSchema})
	if err != nil {
		return
	}
	schema := json.RawMessage(b.Data) // as it is, because the model answers in this order: the room before what stands in it
	if !json.Valid(schema) {
		return res, errors.New("the sets service sent no usable schema")
	}
	pics := slices.DeleteFunc(slices.Clone(i.Latest.Files), func(f domain.AssetFile) bool { return !strings.HasPrefix(f.Mime, "image/") || f.Role == plateRole })
	slices.SortStableFunc(pics, func(a, b domain.AssetFile) int { return roleRank[a.Role] - roleRank[b.Role] })
	images, err := p.blobs(pics[:min(len(pics), maxSetPictures)])
	if err != nil {
		return
	}
	real := images
	var q strings.Builder
	var example bytes.Buffer
	if err = json.Compact(&example, sets.Example); err != nil {
		return
	}
	fmt.Fprintf(&q, "This is how a finished set of another kitchen looks. Follow its form, not its contents:\n%s\n\nNow build this place with 4 to 20 objects. Use at most two decimals.\n"+setRules+"\n", example.Bytes())
	fmt.Fprintf(&q, "Place: %s\n%s\n", i.Name, i.Latest.Description)
	for _, rule := range i.Latest.Rules {
		fmt.Fprintf(&q, "- %s\n", rule)
	}
	if i.Latest.HasSet() && in.Note != "" {
		fmt.Fprintf(&q, "\nThe set so far:\n%s\n\nKeep it as it is and keep all names, but change this: %s\n", i.Latest.Set, in.Note)
	} else if in.Note != "" {
		fmt.Fprintf(&q, "\n%s\n", sentence(in.Note))
	}
	ask := q.String()
	looks, best, notes := 0, json.RawMessage(nil), []string{}
	done := func(try int) (queue.Result, error) {
		set := best
		return queue.Result{Output: map[string]any{"tries": try, "looks": looks, "stopped": notes, "set": set}, Apply: func(t *store.T) error {
			if _, err := t.SaveSet(i.ID, set); err != nil || !in.Plates {
				return err
			}
			code, err := (domain.ItemVersion{Set: set}).SetCode()
			if err != nil {
				return err
			}
			all := []string{}
			for _, c := range code.Cameras {
				all = append(all, c.Name)
			}
			_, err = p.plates(t, i.ID, all, "", in.Approve, When{Priority: r.Job.Priority})
			return err
		}}, nil
	}
	for try := 1; ; try++ {
		set, err := chat[json.RawMessage](ctx, l, adapter.ChatRequest{User: ask, Images: images, Schema: schema, MaxTokens: 8000})
		if err != nil && best != nil && ctx.Err() == nil { // a correction may fail: the set before it is fine
			notes = append(notes, err.Error())
			return done(try)
		}
		if err != nil {
			return res, err
		}
		var buf, buf2 bytes.Buffer
		if json.Compact(&buf, set) == nil {
			set = buf.Bytes()
		}
		fitted, err := p.askSets(ctx, l.project.ID, adapter.SetRequest{Action: adapter.SetFit, Set: set})
		var bad domain.BadInput
		if errors.As(err, &bad) && try < setTries { // another chance, with the reason
			ask = fmt.Sprintf("%s\nYour last answer was refused: %s\nSend the whole set again. Move or resize that object so it fits, or leave it out if it isn't needed. The refused answer:\n%s\n", q.String(), bad.Msg, set)
			continue
		}
		if err != nil && best != nil && ctx.Err() == nil {
			notes = append(notes, err.Error())
			return done(try)
		}
		if err != nil {
			return res, err
		}
		if err = json.Compact(&buf2, fitted.Data); err != nil {
			return res, fmt.Errorf("the sets service sent a set that can't be read: %w", err)
		}
		set = buf2.Bytes()
		same := bytes.Equal(best, set)
		best = set
		if looks == setLooks || same || try >= setTries || len(images) == 0 {
			return done(try)
		}
		// The model can't see what its numbers look like, so it gets a render beside the real pictures.
		seen, err := p.setViews(ctx, l.project.ID, set)
		if err != nil {
			notes = append(notes, err.Error())
			return done(try)
		}
		looks++
		images = append(slices.Clip(real), seen...)
		ask = fmt.Sprintf("%s\nThis is your set so far:\n%s\n\nThe last %d pictures are plain renders of it. The pictures before them show the real place. Compare them part by part: what covers something it shouldn't, floats, stands at the wrong height or on the wrong side, has the wrong size or colour, or is missing? Correct that, keep what is right, and send the whole set again.\n", q.String(), set, len(seen))
	}
}
