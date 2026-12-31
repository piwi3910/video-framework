package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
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
	for _, c := range cameras {
		if !slices.ContainsFunc(code.Cameras, func(x struct{ Name string }) bool { return x.Name == c }) {
			return nil, domain.Bad("The set of %s has no camera called %q.", i.Name, c)
		}
		j, err := t.Enqueue(store.NewJob{ProjectID: i.ProjectID, ItemID: itemID, Type: "plate", Agent: domain.RoleCasting, Title: fmt.Sprintf("Picture of %s: %s", i.Name, c), Priority: w.Priority, RunAfter: w.RunAfter, Input: plateInput{c, strings.TrimSpace(note)}})
		if err != nil {
			return nil, err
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

func platePrompt(i domain.LibraryItem, code domain.SetCode, style, note string) string {
	names := []string{}
	for _, l := range [][]struct{ Name string }{code.Openings, code.Objects} {
		for _, x := range l {
			names = append(names, x.Name)
		}
	}
	keep := "the walls, the floor and the ceiling"
	if len(names) > 0 {
		keep += ", " + strings.Join(names, ", ")
	}
	s := fmt.Sprintf("Edit : turn this plain 3D render into a real photograph of the same place, taken from the same spot. Keep the exact camera angle, perspective, crop and room shape, and the position, size and outline of everything in view: %s. Only the plain surfaces change, into real materials and real light: %s. The place is empty of people, and tables and shelves stay as bare as they are.", keep, noStop(i.Latest.Description))
	if note != "" {
		s += " " + sentence(note)
	}
	if style != "" {
		s += " " + sentence(style)
	}
	return s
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
	code, err := i.Latest.SetCode()
	if err != nil {
		return
	}
	m := adapter.MediaRequest{Kind: "image", Prompt: platePrompt(i, code, l.project.Style, in.Note), Width: q.Width * 3 / 2, Height: q.Height * 3 / 2, Seed: seed()}
	if m.Images, err = p.blobs([]domain.AssetFile{plain}); err != nil {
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
