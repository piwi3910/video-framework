package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

const viewPixels = 400_000 // per picture, enough to see what is where

// needsViews tells whether a shot plays in a place with plates and doesn't say yet which one is behind each cut.
func needsViews(spec domain.ShotSpec, refs []RefItem) *RefItem {
	if spec.View != "" || slices.ContainsFunc(spec.Cuts, func(c domain.Cut) bool { return c.View != "" }) {
		return nil
	}
	for i, r := range refs {
		if r.Item.Kind == domain.KindPlace && slices.ContainsFunc(r.Version.Files, func(f domain.AssetFile) bool { return f.Role == plateRole }) {
			return &refs[i]
		}
	}
	return nil
}

// ChooseViews queues the choice of a plate for every cut of a shot.
func (p *Pipeline) ChooseViews(t *store.T, shotID string, w When) (domain.Job, error) {
	s, err := t.Shot(shotID)
	if err != nil {
		return domain.Job{}, err
	}
	proj, err := t.ShotProject(shotID)
	if err != nil {
		return domain.Job{}, err
	}
	refs, err := refsOf(t, s)
	if err != nil {
		return domain.Job{}, err
	}
	if needsViews(domain.ShotSpec{}, refs) == nil {
		return domain.Job{}, domain.Bad("The place of this shot has no pictures of its set yet.")
	}
	return t.Enqueue(store.NewJob{ProjectID: proj.ID, ShotID: s.ID, Type: "views", Agent: domain.RoleReviewer, Title: "Choose the views: " + s.Title, Priority: w.Priority, RunAfter: w.RunAfter})
}

func (p *Pipeline) chooseViews(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var s domain.Shot
	var refs []RefItem
	if err = p.S.Do(ctx, func(t *store.T) (err error) {
		if s, err = t.Shot(*r.Job.ShotID); err != nil {
			return
		}
		refs, err = refsOf(t, s)
		return
	}); err != nil {
		return
	}
	place := needsViews(domain.ShotSpec{}, refs)
	if place == nil {
		return res, queue.Permanent{Err: domain.Bad("The place of this shot has no pictures of its set yet.")}
	}
	names, files := plateNames(place.Version), []domain.AssetFile{}
	for _, n := range names {
		files = append(files, *plateOf(place.Version, n))
	}
	images, err := p.blobs(files)
	if err != nil {
		return
	}
	for i := range images {
		if images[i], err = adapter.Shrink(ctx, images[i], viewPixels); err != nil {
			return
		}
	}
	cuts := s.Spec.Cuts
	if len(cuts) == 0 {
		cuts = []domain.Cut{{Framing: s.Spec.Framing, Action: s.Spec.Action}}
	}
	var q strings.Builder
	for i, c := range cuts {
		fmt.Fprintf(&q, "Cut %d. Framing: %s Action: %s\n", i+1, sentence(c.Framing), sentence(c.Action))
	}
	str := typ("string")
	l.agent.Instructions = "You are the director of photography of a film. You decide where the camera stands."
	got, err := chat[struct {
		Cuts []struct {
			Cut  int    `json:"cut"`
			Why  string `json:"why"`
			View string `json:"view"`
		} `json:"cuts"`
	}](ctx, l, adapter.ChatRequest{Images: images, User: fmt.Sprintf("The pictures show one empty room from fixed camera positions, in this order: %s.\n\nThe cuts of a shot that plays in it:\n%s\nChoose for every cut the picture that will be behind the people. One person at one spot always gets the same picture. People who face each other get different ones. The name of a picture says what it shows: \"left person\" shows the left part of the room, which is behind whoever sits or stands on the left, and \"right person\" the right part. A cut that shows several people or the whole room gets the widest. \"none\" when the cut plays elsewhere, or when a thing fills the whole picture. why: a few words.", strings.Join(names, ", "), q.String()),
		Schema: inOrder{{"cuts", arr(inOrder{{"cut", typ("integer")}, {"why", str}, {"view", enum(append(slices.Clone(names), "none")...)}})}}})
	if err != nil {
		return
	}
	spec := s.Spec
	spec.Cuts = slices.Clone(s.Spec.Cuts)
	for _, c := range got.Cuts {
		if c.View == "none" || c.Cut < 1 || c.Cut > len(cuts) {
			continue
		}
		if len(spec.Cuts) == 0 {
			spec.View = c.View
		} else {
			spec.Cuts[c.Cut-1].View = c.View
		}
	}
	if len(spec.Cuts) == 0 {
		spec.View = rightSide(spec.View, spec.Framing, names)
	}
	for i, c := range spec.Cuts {
		spec.Cuts[i].View = rightSide(c.View, c.Framing, names)
	}
	return queue.Result{Output: got, Apply: func(t *store.T) error {
		now, err := t.Shot(s.ID)
		if err != nil {
			return err
		}
		a, _ := json.Marshal(now.Spec)
		if b, _ := json.Marshal(s.Spec); string(a) != string(b) {
			return domain.Bad("The shot was changed in the meantime, so its views were left alone.")
		}
		_, err = t.UpdateShot(s.ID, store.ShotPatch{Spec: &spec})
		return err
	}}, nil
}

var frameSide = regexp.MustCompile(`(?i)\b(?:on|at) the (left|right)\b(?: side)?(?: of the (?:frame|picture|bench|table|workbench))?`)

// rightSide corrects a view of one side when the framing puts its person on the other. The model mixed them up in one
// shot of three, and then two people talk with the same wall behind them.
func rightSide(view, framing string, names []string) string {
	sides := map[string]bool{}
	for _, m := range frameSide.FindAllStringSubmatch(framing, -1) {
		sides[strings.ToLower(m[1])] = true
	}
	if len(sides) != 1 { // nobody, or a cut with both of them
		return view
	}
	want, not := "left", "right"
	if sides["right"] {
		want, not = not, want
	}
	if !strings.Contains(strings.ToLower(view), not) {
		return view
	}
	other := regexp.MustCompile(`(?i)`+not).ReplaceAllString(view, want)
	if i := slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, other) }); i >= 0 {
		return names[i]
	}
	return view
}

// plateNames are the views of a place that have a picture.
func plateNames(v domain.ItemVersion) (names []string) {
	for _, f := range v.Files {
		if f.Role == plateRole && !slices.Contains(names, f.Name) && len(names) < 8 {
			names = append(names, f.Name)
		}
	}
	return
}
