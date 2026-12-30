package pipeline

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
)

// Loose things come and go between cuts when nobody keeps a list. A wide view once had a flowerpot and a second
// candle on a table that was bare in five other cuts: they stood in the picture of the room, no text named them, and
// looking at the shots in pairs didn't show it.

const (
	looseWidth = 768
	looseMost  = 4 // things of one place that are looked into
)

type view struct {
	still
	big    adapter.Blob
	places []string // the places in the references of its shot
	Tops   []string `json:"surfaces"`
	Things []struct {
		Thing string `json:"thing"`
		On    string `json:"on"`
		Look  string `json:"look"`
	} `json:"things"`
}

// oddThing is a loose thing that no text names, and the views in which its surface can be seen.
type oddThing struct {
	Thing   string `json:"thing"`
	Look    string `json:"look"`
	Surface string `json:"surface"`
	Views   []int  `json:"views"`
}

// loose finds things that stand somewhere in some cuts of a place and are missing in the others.
func (p *Pipeline) loose(ctx context.Context, l loaded, vs []view) ([]Break, error) {
	s := typ("string")
	l.agent.Instructions = "You are the props master of a film. You look closely and describe plainly."
	for i := range vs {
		got, err := chat[view](ctx, l, adapter.ChatRequest{Images: []adapter.Blob{vs[i].big}, User: "One picture of a film. surfaces: the tables, shelves, ledges and floors of which at least a hand's width can be seen, each in one or two words. things: every loose thing that stands or lies on one of them and that somebody could pick up, one by one. on: the surface. look: size, colour and where in the picture. Leave out people, what they wear or hold in their hands, furniture, and parts of a thing you already named, such as the holder of a candle. Empty lists are fine.",
			Schema: inOrder{{"surfaces", arr(s)}, {"things", arr(inOrder{{"thing", s}, {"on", s}, {"look", s}})}}})
		if err != nil {
			return nil, err
		}
		vs[i].Tops, vs[i].Things = got.Tops, got.Things
	}
	out := []Break{}
	seen := map[string]bool{}
	for _, v := range vs {
		for _, place := range v.places {
			if seen[place] {
				continue
			}
			seen[place] = true
			here := []view{}
			for _, x := range vs {
				if slices.Contains(x.places, place) {
					here = append(here, x)
				}
			}
			more, err := p.looseIn(ctx, l, here)
			if err != nil {
				return nil, err
			}
			for _, b := range more {
				if !slices.ContainsFunc(out, func(o Break) bool { return o.Shot == b.Shot && o.Problem == b.Problem }) {
					out = append(out, b)
				}
			}
		}
	}
	return out, nil
}

func (p *Pipeline) looseIn(ctx context.Context, l loaded, vs []view) ([]Break, error) {
	some := false
	var q strings.Builder
	for i, v := range vs {
		fmt.Fprintf(&q, "Picture %d. Text: %s\nsurfaces: %s\nthings:", i+1, v.framing, strings.Join(v.Tops, ", "))
		for _, x := range v.Things {
			some = true
			fmt.Fprintf(&q, " %s on the %s (%s);", x.Thing, x.On, x.Look)
		}
		q.WriteString("\n")
	}
	if !some || len(vs) < 3 { // two views don't tell which one is right
		return nil, nil
	}
	s := typ("string")
	got, err := chat[struct {
		Odd []oddThing `json:"odd"`
	}](ctx, l, adapter.ChatRequest{User: "Pictures of one place in a film, in playing order, each with its text and with the surfaces and loose things that somebody noted.\n\n" + q.String() +
		"\nList the things that stand or lie on a surface in some pictures and that no text names. The same thing can have another name in another picture. A thing that a text names, with any word, doesn't belong in the list, also when it is noted in a picture whose own text doesn't name it. thing: the plainest name. look: how to recognise it, in a few words, and how it differs from a thing of the same kind that the texts name. surface: on what it stands. views: the numbers of all pictures in which a part of that same surface can be seen, with or without the thing.",
		Schema: inOrder{{"odd", arr(inOrder{{"thing", s}, {"look", s}, {"surface", s}, {"views", arr(typ("integer"))}})}}})
	if err != nil {
		return nil, err
	}
	out := []Break{}
	for _, o := range got.Odd[:min(looseMost, len(got.Odd))] {
		with, without := []int{}, []int{}
		slices.Sort(o.Views)
		for _, n := range slices.Compact(o.Views) {
			if n < 1 || n > len(vs) {
				continue
			}
			a, err := chat[struct {
				Surface string `json:"surface"`
				On      string `json:"on_it"`
				There   string `json:"there"`
			}](ctx, l, adapter.ChatRequest{Images: []adapter.Blob{vs[n-1].big}, User: fmt.Sprintf("Look at the %s in this picture. First say how much of it can be seen. Then name what stands or lies on it. Then answer: is there %s (%s) on it? \"yes\", \"no\", or \"cannot_tell\" when hardly anything of the %s can be seen or it is too dark.", o.Surface, article(o.Thing), o.Look, o.Surface),
				Schema: inOrder{{"surface", s}, {"on_it", s}, {"there", enum("yes", "no", "cannot_tell")}}})
			if err != nil {
				return nil, err
			}
			switch a.There {
			case "yes":
				with = append(with, n-1)
			case "no":
				without = append(without, n-1)
			}
		}
		out = append(out, oddOnes(vs, o, with, without)...)
	}
	return out, nil
}

// oddOnes says which shots have to change: those of the smaller side. One view against one other proves nothing.
func oddOnes(vs []view, o oddThing, with, without []int) []Break {
	if len(with) == 0 || len(without) == 0 || len(with)+len(without) < 3 {
		return nil
	}
	odd, other := with, without
	problem := fmt.Sprintf("%s stands on the %s (%s), and in %d other views of it there is none.", upper(article(o.Thing)), o.Surface, o.Look, len(without))
	should := fmt.Sprintf("The %s is bare and empty, and the only thing on it is what the text of this cut names. Say so in the framing.", o.Surface)
	if len(with) > len(without) {
		odd, other = without, with
		problem = fmt.Sprintf("The %s is missing on the %s. It stands there in %d other views (%s).", o.Thing, o.Surface, len(with), o.Look)
		should = fmt.Sprintf("%s stands on the %s. Name it in the framing.", upper(article(o.Thing)), o.Surface)
	}
	out := []Break{}
	for _, i := range odd {
		x := vs[i]
		text := problem
		if len(x.shot.Spec.Cuts) > 0 {
			text = fmt.Sprintf("Cut %d: %s", x.cut, problem)
		}
		out = append(out, Break{Shot: x.shot.ID, Other: vs[other[0]].shot.ID, Kind: "thing", Problem: text, Should: should, Sure: true})
	}
	return out
}

// noted is what the views showed, for the record.
func noted(vs []view) []string {
	out := []string{}
	for _, v := range vs {
		x := fmt.Sprintf("%s, cut %d: %s:", v.shot.Title, v.cut, strings.Join(v.Tops, ", "))
		for _, t := range v.Things {
			x += " " + t.Thing + " on " + t.On + ";"
		}
		out = append(out, x)
	}
	return out
}

func article(s string) string {
	s = strings.TrimSpace(s)
	for _, a := range []string{"a ", "an ", "the ", "some ", "two ", "three "} {
		if strings.HasPrefix(strings.ToLower(s), a) {
			return s
		}
	}
	if s != "" && strings.ContainsRune("aeiouAEIOU", rune(s[0])) {
		return "an " + s
	}
	return "a " + s
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// placesOf names the places among the references of a shot.
func placesOf(refs []RefItem) []string {
	out := []string{}
	for _, r := range refs {
		if r.Item.Kind == domain.KindPlace {
			out = append(out, r.Item.ID)
		}
	}
	return out
}
