package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// A plate is a photo of an empty place through one camera of its set. Blender decides where everything is, and the
// image model only changes the plain surfaces into real ones. Every cut with that view gets the same plate, so walls,
// windows and furniture stay where they are.
//
// The plain picture can't be a reference beside a photo of the place: the photo wins, and all views come out with the
// photo's own angle. So it goes in alone, as the picture to edit.

const plateRole = "plate"

type plateInput struct {
	Camera string `json:"camera"`
	Note   string `json:"note"`
}

// Plates queues a plate for each camera, or for those of the set that have none yet.
func (p *Pipeline) Plates(t *store.T, itemID string, cameras []string, note string, w When) ([]domain.Job, error) {
	i, err := t.Item(itemID)
	if err != nil {
		return nil, err
	}
	if i.Kind != domain.KindPlace || !i.Latest.HasSet() {
		return nil, domain.Bad("Build the set of %s first. Its cameras decide what the pictures show.", i.Name)
	}
	if _, err := setModel(t, i.ProjectID); err != nil {
		return nil, err
	}
	code, err := i.Latest.SetCode()
	if err != nil {
		return nil, err
	}
	if len(cameras) == 0 {
		for _, c := range code.Cameras {
			if plateOf(i.Latest, c.Name) == nil {
				cameras = append(cameras, c.Name)
			}
		}
		if len(cameras) == 0 {
			return nil, domain.Bad("Every camera of %s has its picture. Name the ones to make again.", i.Name)
		}
	}
	jobs := []domain.Job{}
	master := code.Cameras[0].Name // the other views take their materials from this one
	slices.SortStableFunc(cameras, func(a, b string) int { return cmp.Compare(btoi(a != master), btoi(b != master)) })
	var after []string
	for _, c := range cameras {
		if !slices.ContainsFunc(code.Cameras, func(x struct{ Name string }) bool { return x.Name == c }) {
			return nil, domain.Bad("The set of %s has no camera called %q.", i.Name, c)
		}
		j, err := t.Enqueue(store.NewJob{ProjectID: i.ProjectID, ItemID: itemID, Type: "plate", Agent: domain.RoleCasting, Title: fmt.Sprintf("Picture of %s: %s", i.Name, c), Priority: w.Priority, RunAfter: w.RunAfter, DependsOn: after, Input: plateInput{c, strings.TrimSpace(note)}})
		if err != nil {
			return nil, err
		}
		if c == master {
			after = []string{j.ID}
		}
		jobs = append(jobs, j)
	}
	return jobs, nil
}

// plateOf is the newest plate of a camera.
func plateOf(v domain.ItemVersion, camera string) *domain.AssetFile {
	for i := len(v.Files) - 1; i >= 0; i-- {
		if v.Files[i].Role == plateRole && strings.EqualFold(v.Files[i].Name, camera) {
			return &v.Files[i]
		}
	}
	return nil
}

// roomCode is what tells what a camera sees.
type roomCode struct {
	Room struct {
		Width, Depth, Height float64
	}
	Openings []struct {
		Name, Wall                    string
		Center, Bottom, Width, Height float64
	}
	Objects []struct {
		Name     string
		At, Size [3]float64
	}
	Cameras []struct {
		Name string
		domain.SetCamera
	}
}

// inView names the openings and objects that a camera sees a real part of. Naming what is outside the picture
// draws it: a view of a bare wall came out with the windows, the table and the herbs of the whole room.
func inView(set json.RawMessage, camera string, w, h int) ([]string, error) {
	var c roomCode
	if err := json.Unmarshal(set, &c); err != nil {
		return nil, err
	}
	n := slices.IndexFunc(c.Cameras, func(x struct {
		Name string
		domain.SetCamera
	}) bool {
		return strings.EqualFold(x.Name, camera)
	})
	if n < 0 {
		return nil, domain.Bad("The set has no camera called %q.", camera)
	}
	cam := c.Cameras[n]
	type vec = [3]float64
	minus := func(a, b vec) vec { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
	dot := func(a, b vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	unit := func(a vec) vec { l := math.Sqrt(dot(a, a)); return vec{a[0] / l, a[1] / l, a[2] / l} }
	cross := func(a, b vec) vec { return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]} }
	front := unit(minus(cam.LookAt, cam.At))
	right := vec{1, 0, 0}
	if math.Abs(front[2]) < 0.999 {
		right = unit(cross(front, vec{0, 0, 1}))
	}
	up := cross(right, front)
	half := 18 / cam.Lens // the long side of the picture is 36 mm
	hx, hy := half*float64(w)/float64(max(w, h)), half*float64(h)/float64(max(w, h))
	sees := func(from, to vec) bool { // a tenth of its points is enough
		in, all := 0, 0
		for i := range 5 {
			for j := range 5 {
				for k := range 5 {
					q := vec{}
					for d, s := range []int{i, j, k} {
						q[d] = from[d] + (to[d]-from[d])*float64(s)/4
					}
					all++
					v := minus(q, cam.At)
					if z := dot(v, front); z > 0.05 && math.Abs(dot(v, right)/z) < hx && math.Abs(dot(v, up)/z) < hy {
						in++
					}
				}
			}
		}
		return in*10 >= all
	}
	out := []string{}
	for _, o := range c.Openings {
		a, b := vec{o.Center - o.Width/2, 0, o.Bottom}, vec{o.Center + o.Width/2, 0, o.Bottom + o.Height}
		switch o.Wall {
		case "back":
			a[1], b[1] = c.Room.Depth, c.Room.Depth
		case "left":
			a, b = vec{0, a[0], a[2]}, vec{0, b[0], b[2]}
		case "right":
			a, b = vec{c.Room.Width, a[0], a[2]}, vec{c.Room.Width, b[0], b[2]}
		}
		if sees(a, b) {
			out = append(out, o.Name)
		}
	}
	for _, o := range c.Objects {
		if sees(vec{o.At[0] - o.Size[0]/2, o.At[1] - o.Size[1]/2, o.At[2]}, vec{o.At[0] + o.Size[0]/2, o.At[1] + o.Size[1]/2, o.At[2] + o.Size[2]}) {
			out = append(out, o.Name)
		}
	}
	for _, x := range []struct {
		name     string
		from, to vec
	}{{"floor", vec{}, vec{c.Room.Width, c.Room.Depth, 0}}, {"ceiling", vec{0, 0, c.Room.Height}, vec{c.Room.Width, c.Room.Depth, c.Room.Height}}} {
		if sees(x.from, x.to) {
			out = append(out, x.name)
		}
	}
	return append(out, "walls"), nil
}

func platePrompt(names []string, looks, style, note string) string {
	s := fmt.Sprintf("Edit : turn this plain 3D render into a real photograph of the same place, taken from the same spot. Keep the exact camera angle, perspective, crop and room shape, and the position, size, outline and number of everything in the picture: %s. Change only the plain surfaces, into real materials in real light: %s. The place is empty of people. Everything that is bare in the render stays bare.", strings.Join(names, ", "), noStop(looks))
	if note != "" {
		s += " " + sentence(note)
	}
	if style != "" {
		s += " " + sentence(style)
	}
	return s
}

// materials asks a text model what the things in view are made of. The description of the whole place would add
// what the camera doesn't see.
//
// It is always asked about the whole set, so that every view of a wall gets the same stone.
func (p *Pipeline) materials(ctx context.Context, i domain.LibraryItem, names []string) (string, error) {
	var l loaded
	err := p.S.Do(ctx, func(t *store.T) (err error) {
		if l.agent, err = t.AgentFor(i.ProjectID, domain.RoleSetBuilder); err != nil {
			return
		}
		if l.agent.ModelID == nil {
			return domain.Busy("The Set builder has no model yet. Choose one under Agents and models.")
		}
		l.model, err = t.Model(*l.agent.ModelID)
		return
	})
	if err != nil {
		return "", err
	}
	var c roomCode
	if err := json.Unmarshal(i.Latest.Set, &c); err != nil {
		return "", err
	}
	all := []string{"walls", "floor", "ceiling"}
	for _, o := range c.Openings {
		all = append(all, o.Name)
	}
	for _, o := range c.Objects {
		all = append(all, o.Name)
	}
	s, props := typ("string"), inOrder{}
	for _, n := range append(slices.Clone(all), "daylight") {
		props = append(props, field{n, s})
	}
	got, err := chat[map[string]string](ctx, l, adapter.ChatRequest{User: fmt.Sprintf("A place in a film: %s\n\nThe image model needs the surface of these things: %s. For each one write its material, colour and wear in 4 to 12 words, as a label on a sample of that material would. For a window: its frame, the pattern of its panes and the sky outside. Name nothing else that is in the place, no other object and no opening. daylight: the colour and strength of the daylight and the time of day, in up to 8 words.", i.Latest.Description, strings.Join(all, ", ")), Schema: props})
	if err != nil {
		return "", err
	}
	out := []string{}
	for _, n := range names { // only what was asked for
		if x := noStop(got[n]); x != "" {
			out = append(out, n+" — "+x)
		}
	}
	return strings.Join(append(out, noStop(got["daylight"])), "; "), nil
}

func (p *Pipeline) plate(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in plateInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var i domain.LibraryItem
	var sets domain.Model
	if err = p.S.Do(ctx, func(t *store.T) (err error) {
		if i, err = t.Item(*r.Job.ItemID); err != nil {
			return
		}
		sets, err = setModel(t, l.project.ID)
		return
	}); err != nil {
		return
	}
	q, err := setRequest(RefItem{i, i.Latest}, domain.Staging{Camera: in.Camera}, nil)
	if err != nil {
		return
	}
	if q.Width, q.Height, err = store.FrameSize(l.project.Aspect); err != nil {
		return
	}
	plain, err := p.setPicture(ctx, sets, l.project, q)
	if err != nil {
		return
	}
	names, err := inView(i.Latest.Set, in.Camera, q.Width, q.Height)
	if err != nil {
		return
	}
	looks, err := p.materials(ctx, i, names)
	if err != nil {
		return
	}
	code, err := i.Latest.SetCode()
	if err != nil {
		return
	}
	m := adapter.MediaRequest{Kind: "image", Prompt: platePrompt(names, looks, l.project.Style, in.Note), Width: q.Width * 3 / 2, Height: q.Height * 3 / 2, Seed: seed()}
	files := []domain.AssetFile{plain}
	if master := code.Cameras[0].Name; !strings.EqualFold(master, in.Camera) {
		if f := plateOf(i.Latest, master); f != nil {
			files = append(files, *f)
			m.Prompt += " <Picture 1> is the render to change. <Picture 2> is a sample of the materials only: the same stone, wood, plaster, wear and colour of light. Its camera angle, windows, furniture and everything else in it stay out of the picture."
		}
	}
	if m.Images, err = p.blobs(files); err != nil {
		return
	}
	f, err := p.media(ctx, r, l, m, filepath.Join("library", store.Slug(i.Kind+"-"+i.Name)), plateRole)
	if err != nil {
		return
	}
	f.Name = in.Camera
	return queue.Result{Output: map[string]any{"prompt": m.Prompt, "seed": m.Seed, "file": f.Name, "set": plain.Name}, Apply: func(t *store.T) error {
		_, err := t.AttachFile(i.ID, plateRole, f)
		return err
	}}, nil
}

// views are the plates that a shot uses: per cut, the number of the plate in the list, or -1.
func views(spec domain.ShotSpec, refs []RefItem) (place *RefItem, plates []domain.AssetFile, per []int) {
	want := []string{spec.View}
	if len(spec.Cuts) > 0 {
		want = nil
		for _, c := range spec.Cuts {
			want = append(want, c.View)
		}
	}
	for n := range refs {
		if refs[n].Item.Kind != domain.KindPlace {
			continue
		}
		per, plates = nil, nil
		for _, w := range want {
			at := -1
			if f := plateOf(refs[n].Version, w); w != "" && f != nil {
				if at = slices.IndexFunc(plates, func(x domain.AssetFile) bool { return x.ID == f.ID }); at < 0 {
					at = len(plates)
					plates = append(plates, *f)
				}
			}
			per = append(per, at)
		}
		if len(plates) > 0 {
			return &refs[n], plates, per
		}
	}
	return nil, nil, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
