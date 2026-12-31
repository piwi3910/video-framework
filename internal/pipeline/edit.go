package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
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

// An edit changes one thing in a picture of the library. With marks, only the marked places are taken from the new
// picture and everything else stays as it was, to the pixel: no image model leaves the rest alone by itself.

type editInput struct {
	FileID string        `json:"file_id"`
	Note   string        `json:"note"`
	Marks  []domain.Mark `json:"marks,omitempty"`
}

// EditPicture queues an edit. The new picture is added beside the old one and goes before it.
func (p *Pipeline) EditPicture(t *store.T, itemID, fileID, note string, marks []domain.Mark, w When) (domain.Job, error) {
	i, err := t.Item(itemID)
	if err != nil {
		return domain.Job{}, err
	}
	at := slices.IndexFunc(i.Latest.Files, func(f domain.AssetFile) bool { return f.ID == fileID })
	if at < 0 {
		return domain.Job{}, domain.ErrNotFound
	}
	if !strings.HasPrefix(i.Latest.Files[at].Mime, "image/") {
		return domain.Job{}, domain.Bad("Only pictures can be edited.")
	}
	if note = strings.TrimSpace(note); note == "" {
		return domain.Job{}, domain.Bad("Say what should change.")
	}
	for _, m := range marks {
		if len(marks) > 20 || m.Box[0] < 0 || m.Box[1] < 0 || m.Box[2] > 1000 || m.Box[3] > 1000 || m.Box[0] >= m.Box[2] || m.Box[1] >= m.Box[3] {
			return domain.Job{}, domain.Bad("The marks can't be read.")
		}
	}
	role := domain.RolePictureEditor
	if a, err := t.AgentFor(i.ProjectID, role); err != nil {
		return domain.Job{}, err
	} else if a.ModelID == nil {
		role = domain.RoleCasting
	}
	return t.Enqueue(store.NewJob{ProjectID: i.ProjectID, ItemID: itemID, Type: "picture_edit", Agent: role, Title: "Edit a picture of " + i.Name, Priority: w.Priority, RunAfter: w.RunAfter, Input: editInput{fileID, note, marks}})
}

func (p *Pipeline) pictureEdit(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in editInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var i domain.LibraryItem
	if err = p.S.Do(ctx, func(t *store.T) (err error) { i, err = t.Item(*r.Job.ItemID); return }); err != nil {
		return
	}
	at := slices.IndexFunc(i.Latest.Files, func(f domain.AssetFile) bool { return f.ID == in.FileID })
	if at < 0 {
		return res, queue.Permanent{Err: errors.New("the picture was deleted")}
	}
	old := i.Latest.Files[at]
	b, err := p.blobs([]domain.AssetFile{old})
	if err != nil {
		return
	}
	before, _, err := image.Decode(bytes.NewReader(b[0].Data))
	if err != nil {
		return res, queue.Permanent{Err: fmt.Errorf("open the picture: %w", err)}
	}
	q := adapter.MediaRequest{Kind: "image", Images: b, Seed: seed(), Prompt: editPrompt(in.Note, len(in.Marks) > 0)}
	q.Width, q.Height = editSize(before.Bounds().Dx(), before.Bounds().Dy())
	if len(in.Marks) > 0 {
		m, err := marked(before, in.Marks)
		if err != nil {
			return res, err
		}
		q.Images = append(q.Images, m)
	}
	dir := filepath.Join("library", store.Slug(i.Kind+"-"+i.Name))
	f, err := p.media(ctx, r, l, q, dir, old.Role)
	if err != nil {
		return
	}
	defer func() {
		if err != nil {
			p.S.RemoveFile(f)
		}
	}()
	if b, err = p.blobs([]domain.AssetFile{f}); err != nil {
		return
	}
	after, _, err := image.Decode(bytes.NewReader(b[0].Data))
	if err != nil {
		return
	}
	whole, drift := join(before, after, in.Marks)
	if len(in.Marks) > 0 {
		var out bytes.Buffer
		if err = png.Encode(&out, whole); err != nil {
			return
		}
		p.S.RemoveFile(f)
		if f, err = p.S.WriteFile(l.project, dir, old.Role, &out); err != nil {
			return
		}
	}
	if old.Role == plateRole {
		f.Name = old.Name
	}
	return queue.Result{Output: map[string]any{"prompt": q.Prompt, "seed": q.Seed, "file": f.Name, "file_id": f.ID, "from": old.ID, "drift": round3(drift)}, Apply: func(t *store.T) error {
		_, err := t.AttachFile(i.ID, old.Role, f)
		return err
	}}, nil
}

func editPrompt(note string, marks bool) string {
	s := "Edit : " + sentence(note)
	if marks {
		s += " Change this only at the place that is marked in red in <Picture 2>. <Picture 2> is <Picture 1> with red marks on it, and the marks are not part of the result."
	}
	return s + " Keep everything else of <Picture 1> exactly as it is: the camera angle, the crop, the position and shape of every thing, the faces, the colours and the light."
}

// editSize is the size of the old picture in steps of 32, which the image models need.
func editSize(w, h int) (int, int) {
	f := math.Min(1, 2048/float64(max(w, h)))
	step := func(n int) int { return max(32, int(math.Round(float64(n)*f/32))*32) }
	return step(w), step(h)
}

// marked draws the marks on a copy.
func marked(im image.Image, marks []domain.Mark) (adapter.Blob, error) {
	b := im.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), im, b.Min, draw.Src)
	red, pen := color.RGBA{255, 45, 45, 255}, float64(max(b.Dx(), b.Dy()))/440
	for _, m := range marks {
		x0, y0, x1, y1 := corners(m, b.Dx(), b.Dy())
		dot := func(x, y float64) {
			for yy := int(y - pen); yy <= int(y+pen); yy++ {
				for xx := int(x - pen); xx <= int(x+pen); xx++ {
					if image.Pt(xx, yy).In(out.Bounds()) {
						out.SetRGBA(xx, yy, red)
					}
				}
			}
		}
		if m.Shape == "circle" {
			for a := 0.0; a < 2*math.Pi; a += 0.002 {
				dot((x0+x1)/2+(x1-x0)/2*math.Cos(a), (y0+y1)/2+(y1-y0)/2*math.Sin(a))
			}
			continue
		}
		for t := 0.0; t <= 1; t += 0.001 {
			dot(x0+(x1-x0)*t, y0)
			dot(x0+(x1-x0)*t, y1)
			dot(x0, y0+(y1-y0)*t)
			dot(x1, y0+(y1-y0)*t)
		}
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, out)
	return adapter.Blob{Mime: "image/png", Data: buf.Bytes()}, err
}

func corners(m domain.Mark, w, h int) (x0, y0, x1, y1 float64) {
	return float64(m.Box[0]) * float64(w) / 1000, float64(m.Box[1]) * float64(h) / 1000, float64(m.Box[2]) * float64(w) / 1000, float64(m.Box[3]) * float64(h) / 1000
}

// join puts the marked places of the new picture into the old one, with a soft edge. drift is how much the picture
// changed elsewhere, from 0 to 255, before the old one was put back there. Without marks the new picture stays whole.
func join(before, after image.Image, marks []domain.Mark) (*image.RGBA, float64) {
	b, a := before.Bounds(), after.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	soft := float64(max(w, h)) / 40
	var sum, n float64
	for y := range h {
		for x := range w {
			take := 0.0 // how much of the new picture
			for _, m := range marks {
				x0, y0, x1, y1 := corners(m, w, h)
				dx, dy := math.Max(math.Max(x0-float64(x), float64(x)-x1), 0), math.Max(math.Max(y0-float64(y), float64(y)-y1), 0)
				take = math.Max(take, 1-math.Hypot(dx, dy)/soft)
			}
			o := rgb(before, b.Min.X+x, b.Min.Y+y)
			c := smooth(after, a, (float64(x)+0.5)*float64(a.Dx())/float64(w)-0.5, (float64(y)+0.5)*float64(a.Dy())/float64(h)-0.5)
			if take <= 0 {
				sum += (math.Abs(c[0]-o[0]) + math.Abs(c[1]-o[1]) + math.Abs(c[2]-o[2])) / 3
				n++
			}
			take = max(take, 0)
			if len(marks) == 0 {
				take = 1
			}
			out.SetRGBA(x, y, color.RGBA{uint8(o[0] + (c[0]-o[0])*take + 0.5), uint8(o[1] + (c[1]-o[1])*take + 0.5), uint8(o[2] + (c[2]-o[2])*take + 0.5), 255})
		}
	}
	if n == 0 {
		return out, 0
	}
	return out, sum / n
}

func rgb(im image.Image, x, y int) vec {
	r, g, b, _ := im.At(x, y).RGBA()
	return vec{float64(r >> 8), float64(g >> 8), float64(b >> 8)}
}

// smooth reads a picture between its pixels.
func smooth(im image.Image, b image.Rectangle, x, y float64) (v vec) {
	x, y = min(max(x, 0), float64(b.Dx()-1)), min(max(y, 0), float64(b.Dy()-1))
	x0, y0 := int(x), int(y)
	fx, fy := x-float64(x0), y-float64(y0)
	if fx == 0 && fy == 0 {
		return rgb(im, b.Min.X+x0, b.Min.Y+y0)
	}
	x1, y1 := min(x0+1, b.Dx()-1), min(y0+1, b.Dy()-1)
	p, q, r, s := rgb(im, b.Min.X+x0, b.Min.Y+y0), rgb(im, b.Min.X+x1, b.Min.Y+y0), rgb(im, b.Min.X+x0, b.Min.Y+y1), rgb(im, b.Min.X+x1, b.Min.Y+y1)
	for i := range v {
		v[i] = (p[i]*(1-fx)+q[i]*fx)*(1-fy) + (r[i]*(1-fx)+s[i]*fx)*fy
	}
	return
}
