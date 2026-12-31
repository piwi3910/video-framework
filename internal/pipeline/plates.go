package pipeline

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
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

const (
	plateRole  = "plate"
	plateTries = 5
	plateFit   = 1.8 // see follows
)

type plateInput struct {
	Camera  string `json:"camera"`
	Note    string `json:"note"`
	Approve bool   `json:"approve"`
}

// Plates queues a plate for each camera, or for those of the set that have none yet.
func (p *Pipeline) Plates(t *store.T, itemID string, cameras []string, note string, w When) ([]domain.Job, error) {
	return p.plates(t, itemID, cameras, note, false, w)
}

// plates can also approve the place when its last picture is there.
func (p *Pipeline) plates(t *store.T, itemID string, cameras []string, note string, approve bool, w When) ([]domain.Job, error) {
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
		j, err := t.Enqueue(store.NewJob{ProjectID: i.ProjectID, ItemID: itemID, Type: "plate", Agent: domain.RoleCasting, Title: fmt.Sprintf("Picture of %s: %s", i.Name, c), Priority: w.Priority, RunAfter: w.RunAfter, DependsOn: after, Input: plateInput{c, strings.TrimSpace(note), approve}})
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
		Name, Shape string
		At, Size    [3]float64
	}
	Cameras []struct {
		Name string
		domain.SetCamera
	}
}

type vec = [3]float64

// lens is a camera of a set as far as projecting points needs it.
type lens struct {
	at, front, right, up vec
	hx, hy               float64 // half the picture at a distance of 1
}

func minus(a, b vec) vec   { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func dot(a, b vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func cross(a, b vec) vec {
	return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func unit(a vec) vec { l := math.Sqrt(dot(a, a)); return vec{a[0] / l, a[1] / l, a[2] / l} }

func (c roomCode) lens(camera string, w, h int) (l lens, err error) {
	for _, x := range c.Cameras {
		if !strings.EqualFold(x.Name, camera) {
			continue
		}
		l = lens{at: x.At, front: unit(minus(x.LookAt, x.At)), right: vec{1, 0, 0}}
		if math.Abs(l.front[2]) < 0.999 {
			l.right = unit(cross(l.front, vec{0, 0, 1}))
		}
		l.up = cross(l.right, l.front)
		half := 18 / x.Lens // the long side of the picture is 36 mm
		l.hx, l.hy = half*float64(w)/float64(max(w, h)), half*float64(h)/float64(max(w, h))
		return l, nil
	}
	return l, domain.Bad("The set has no camera called %q.", camera)
}

type solid struct {
	name     string
	from, to vec
}

// solids are the openings and the objects as boxes. Openings are as thick as a wall.
func (c roomCode) solids() (out []solid) {
	const deep = 0.02
	for _, o := range c.Openings {
		a, b := vec{o.Center - o.Width/2, -deep, o.Bottom}, vec{o.Center + o.Width/2, deep, o.Bottom + o.Height}
		switch o.Wall {
		case "back":
			a[1], b[1] = c.Room.Depth-deep, c.Room.Depth+deep
		case "left":
			a, b = vec{-deep, a[0], a[2]}, vec{deep, b[0], b[2]}
		case "right":
			a, b = vec{c.Room.Width - deep, a[0], a[2]}, vec{c.Room.Width + deep, b[0], b[2]}
		}
		out = append(out, solid{name: o.Name, from: a, to: b})
	}
	for _, o := range c.Objects {
		under := o.At[2]
		if o.Shape == "table" { // one sees the floor between its legs
			under += o.Size[2] * 0.85
		}
		out = append(out, solid{name: o.Name, from: vec{o.At[0] - o.Size[0]/2, o.At[1] - o.Size[1]/2, under}, to: vec{o.At[0] + o.Size[0]/2, o.At[1] + o.Size[1]/2, o.At[2] + o.Size[2]}})
	}
	return
}

// hit names what a ray through a point of the picture meets first. x and y run from 0 to 1, y downwards.
func (c roomCode) hit(l lens, solids []solid, x, y float64) string {
	d := vec{}
	for i := range 3 {
		d[i] = l.front[i] + l.right[i]*(2*x-1)*l.hx + l.up[i]*(1-2*y)*l.hy
	}
	// The room is hit from the inside.
	size := vec{c.Room.Width, c.Room.Depth, c.Room.Height}
	name, far := "walls", math.Inf(1)
	for i := range 3 {
		if d[i] == 0 {
			continue
		}
		wall := 0.0
		if d[i] > 0 {
			wall = size[i]
		}
		if t := (wall - l.at[i]) / d[i]; t > 0 && t < far {
			far, name = t, "walls"
			if i == 2 {
				name = "floor"
				if d[i] > 0 {
					name = "ceiling"
				}
			}
		}
	}
	for _, s := range solids {
		near, out := 0.0, math.Inf(1)
		for i := range 3 {
			if d[i] == 0 {
				if l.at[i] < s.from[i] || l.at[i] > s.to[i] {
					near = math.Inf(1)
				}
				continue
			}
			a, b := (s.from[i]-l.at[i])/d[i], (s.to[i]-l.at[i])/d[i]
			near, out = max(near, min(a, b)), min(out, max(a, b))
		}
		if near <= out && near > 0 && near < far+0.05 {
			far, name = near, s.name
		}
	}
	return name
}

const cells = 48 // rays along the long side of the picture

// seen is what every ray through the picture meets.
func (c roomCode) seen(camera string, w, h int) (grid [][]string, err error) {
	l, err := c.lens(camera, w, h)
	if err != nil {
		return nil, err
	}
	nx, ny := cells*w/max(w, h), cells*h/max(w, h)
	solids := c.solids()
	for y := range ny {
		row := []string{}
		for x := range nx {
			row = append(row, c.hit(l, solids, (float64(x)+0.5)/float64(nx), (float64(y)+0.5)/float64(ny)))
		}
		grid = append(grid, row)
	}
	return
}

// inView names what a camera sees. Naming what is outside the picture draws it: a view of a bare wall came out with
// the windows, the table and the herbs of the whole room.
func inView(set json.RawMessage, camera string, w, h int) ([]string, error) {
	var c roomCode
	if err := json.Unmarshal(set, &c); err != nil {
		return nil, err
	}
	grid, err := c.seen(camera, w, h)
	if err != nil {
		return nil, err
	}
	least := len(grid) * len(grid[0]) / 25 // naming a sliver draws the whole thing
	count := map[string]int{}
	for _, row := range grid {
		for _, n := range row {
			count[n]++
		}
	}
	out := []string{}
	for n, s := range c.solids() {
		need := least
		if n < len(c.Openings) { // a small window without a word stays white
			need = max(4, least/6)
		}
		if count[s.name] >= need && !slices.Contains(out, s.name) {
			out = append(out, s.name)
		}
	}
	for _, n := range []string{"floor", "ceiling", "walls"} {
		if count[n] >= least {
			out = append(out, n)
		}
	}
	return out, nil
}

// follows measures how well a plate keeps to its set: how much the colours change where one thing ends and another
// begins, compared with the changes inside things. Around 1 the edges are somewhere else. 0 means that the view has
// too few edges to tell.
func follows(plate []byte, set json.RawMessage, camera string) (float64, error) {
	im, _, err := image.Decode(bytes.NewReader(plate))
	if err != nil {
		return 0, err
	}
	var c roomCode
	if err := json.Unmarshal(set, &c); err != nil {
		return 0, err
	}
	b := im.Bounds()
	grid, err := c.seen(camera, b.Dx(), b.Dy())
	if err != nil {
		return 0, err
	}
	ny, nx := len(grid), len(grid[0])
	mean := func(x, y int) (v vec) {
		n := 0.0
		for py := b.Min.Y + y*b.Dy()/ny; py < b.Min.Y+(y+1)*b.Dy()/ny; py += 2 {
			for px := b.Min.X + x*b.Dx()/nx; px < b.Min.X+(x+1)*b.Dx()/nx; px += 2 {
				r, g, bl, _ := im.At(px, py).RGBA()
				v[0], v[1], v[2], n = v[0]+float64(r>>8), v[1]+float64(g>>8), v[2]+float64(bl>>8), n+1
			}
		}
		return vec{v[0] / n, v[1] / n, v[2] / n}
	}
	cell := make([][]vec, ny)
	for y := range cell {
		for x := range nx {
			cell[y] = append(cell[y], mean(x, y))
		}
	}
	var edge, inside, ne, ni float64
	pair := func(y, x, v, u int) {
		if v+(v-y) >= ny || u+(u-x) >= nx || y-(v-y) < 0 || x-(u-x) < 0 {
			return
		}
		// One cell further on both sides, because an edge can run through the cells beside it.
		d := minus(cell[y-(v-y)][x-(u-x)], cell[v+(v-y)][u+(u-x)])
		if l := math.Sqrt(dot(d, d)); grid[y][x] != grid[v][u] {
			edge, ne = edge+l, ne+1
		} else {
			inside, ni = inside+l, ni+1
		}
	}
	for y := range ny {
		for x := range nx {
			if y+1 < ny {
				pair(y, x, y+1, x)
			}
			if x+1 < nx {
				pair(y, x, y, x+1)
			}
		}
	}
	if ne < 10 || ni == 0 || inside == 0 {
		return 0, nil
	}
	return edge / ne / (inside / ni), nil
}

// swatches cuts a square of each surface out of a finished plate and puts them side by side. A whole plate as a
// sample of the stone brought its window along.
func swatches(plate []byte, set json.RawMessage, camera string, names []string) (*adapter.Blob, []string, error) {
	im, _, err := image.Decode(bytes.NewReader(plate))
	if err != nil {
		return nil, nil, err
	}
	var c roomCode
	if err := json.Unmarshal(set, &c); err != nil {
		return nil, nil, err
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	grid, err := c.seen(camera, w, h)
	if err != nil {
		return nil, nil, err
	}
	const side = 512
	type cut struct {
		name string
		at   image.Rectangle
	}
	cuts := []cut{}
	for _, name := range names {
		best := cut{name: name}
		for y := range grid { // the largest square that shows nothing else
			for x := range grid[y] {
				n := best.at.Dx() + 1
				for ; y+n <= len(grid) && x+n <= len(grid[y]); n++ {
					clean := true
					for i := y; i < y+n && clean; i++ {
						clean = !slices.ContainsFunc(grid[i][x:x+n], func(s string) bool { return s != name })
					}
					if !clean {
						break
					}
					best.at = image.Rect(x, y, x+n, y+n)
				}
			}
		}
		if best.at.Dx() >= 3 {
			cuts = append(cuts, best)
		}
	}
	if len(cuts) == 0 {
		return nil, nil, nil
	}
	out := image.NewRGBA(image.Rect(0, 0, side*len(cuts), side))
	got := []string{}
	for i, x := range cuts {
		got = append(got, x.name)
		cell := float64(w) / float64(len(grid[0]))
		rim := cell / 2 // what is drawn a little past its place stays out
		x0, y0 := float64(x.at.Min.X)*cell+rim, float64(x.at.Min.Y)*cell+rim
		span := float64(x.at.Dx())*cell - 2*rim
		for yy := range side {
			for xx := range side {
				out.Set(i*side+xx, yy, im.At(im.Bounds().Min.X+int(x0+span*float64(xx)/side), im.Bounds().Min.Y+int(y0+span*float64(yy)/side)))
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, out); err != nil {
		return nil, nil, err
	}
	return &adapter.Blob{Mime: "image/png", Data: b.Bytes()}, got, nil
}

func platePrompt(names []string, looks, style, note string) string {
	s := fmt.Sprintf("Edit : turn this plain 3D render into a real photograph of the same place, taken from the same spot, so that the photo laid over the render has every edge in the same place. Keep the exact camera angle, perspective, crop and room shape, and the position, size, outline and number of everything in the picture: %s. Change only the plain surfaces, into real materials in real light: %s. The place is empty of people. Everything that is bare in the render stays bare.", strings.Join(names, ", "), noStop(looks))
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
	for _, n := range append(slices.Clone(all), "light") {
		props = append(props, field{n, s})
	}
	got, err := chat[map[string]string](ctx, l, adapter.ChatRequest{User: fmt.Sprintf("A place in a film: %s\n\nThe image model needs the surface of these things: %s. For each one write its material, colour and wear in 4 to 12 words, as a label on a sample of that material would. For a window: its frame, the pattern of its panes and the sky outside. Name nothing else that is in the place, no other object and no opening. light: the colour and strength of the light that falls on these surfaces, in up to 6 words, such as \"soft dim blue light\". It has no source, no sky and no time of day.", i.Latest.Description, strings.Join(all, ", ")), Schema: props})
	if err != nil {
		return "", err
	}
	out := []string{}
	for _, n := range names { // only what was asked for
		if x := noStop(got[n]); x != "" {
			out = append(out, n+" — "+x)
		}
	}
	return strings.Join(append(out, noStop(got["light"])), "; "), nil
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
	if m.Images, err = p.blobs([]domain.AssetFile{plain}); err != nil {
		return
	}
	if master := code.Cameras[0].Name; !strings.EqualFold(master, in.Camera) {
		if f := plateOf(i.Latest, master); f != nil {
			b, err := p.blobs([]domain.AssetFile{*f})
			if err != nil {
				return res, err
			}
			sample, got, err := swatches(b[0].Data, i.Latest.Set, master, names)
			if err != nil {
				return res, fmt.Errorf("cut samples out of the first picture: %w", err)
			}
			if sample != nil {
				m.Images = append(m.Images, *sample)
				m.Prompt += fmt.Sprintf(" <Picture 1> is the render to change. <Picture 2> is a board with samples of the materials, from left to right: %s. Use exactly these materials on the same things in <Picture 1>, at a natural scale. The board itself is not in the picture.", strings.Join(got, ", "))
			}
		}
	}
	// The image model keeps to the render most of the time. The best of a few tries counts.
	var f domain.AssetFile
	var fit float64
	fits := []float64{}
	for try := range plateTries {
		if try > 0 {
			m.Seed = seed()
			r.Job.ExternalID = ""
		}
		x, err := p.media(ctx, r, l, m, filepath.Join("library", store.Slug(i.Kind+"-"+i.Name)), plateRole)
		if err != nil {
			if f.ID != "" {
				p.S.RemoveFile(f)
			}
			return res, err
		}
		b, err := p.blobs([]domain.AssetFile{x})
		if err != nil {
			return res, err
		}
		now, err := follows(b[0].Data, i.Latest.Set, in.Camera)
		if err != nil {
			return res, err
		}
		fits = append(fits, round3(now))
		if f.ID == "" || now > fit {
			if f.ID != "" {
				p.S.RemoveFile(f)
			}
			f, fit = x, now
		} else {
			p.S.RemoveFile(x)
		}
		if fit == 0 || fit >= plateFit {
			break
		}
	}
	f.Name = in.Camera
	return queue.Result{Output: map[string]any{"prompt": m.Prompt, "seed": m.Seed, "file": f.Name, "set": plain.Name, "fits": fits}, Apply: func(t *store.T) error {
		x, err := t.AttachFile(i.ID, plateRole, f)
		if err != nil || !in.Approve || slices.ContainsFunc(code.Cameras, func(c struct{ Name string }) bool { return plateOf(x.Latest, c.Name) == nil }) {
			return err
		}
		_, err = t.ApproveItem(i.ID)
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
