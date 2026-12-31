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

// prop is a thing that belongs to the story.
type prop struct{ name, look string }

type view struct {
	still
	big    adapter.Blob
	places []string // the places in the references of its shot
	props  []prop   // and the props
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
		for _, x := range got.Things { // it names the candle on the table and forgets the table
			if on := plain(x.On); on != "" && !slices.ContainsFunc(vs[i].Tops, func(t string) bool { return plain(t) == on }) {
				vs[i].Tops = append(vs[i].Tops, on)
			}
		}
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
	odd := []oddThing{}
	for _, o := range candidates(vs) {
		if len(odd) == looseMost {
			break
		}
		var q strings.Builder
		for i, v := range vs {
			fmt.Fprintf(&q, "%d. %s\n", i+1, v.framing)
		}
		s := typ("string")
		if ok, err := isProp(ctx, l, vs, o); err != nil {
			return nil, err
		} else if ok {
			continue
		}
		got, err := chat[struct {
			Quote string `json:"quote"`
			Named string `json:"named"`
		}](ctx, l, adapter.ChatRequest{User: fmt.Sprintf("The texts of the cuts of a film that play in one place:\n%s\nIn a picture somebody noted this on the %s: %s (%s).\nquote: the words of the texts that name this thing, also under another name, or \"none\". named: \"yes\" when a text names it, \"part\" when it is a part of something that a text names, such as the holder of a candle, \"no\" when no text does. A second thing of a kind of which the texts only know one isn't named.", q.String(), o.Surface, article(o.Thing), o.Look),
			Schema: inOrder{{"quote", s}, {"named", enum("yes", "part", "no")}}})
		if err != nil {
			return nil, err
		}
		if got.Named == "no" {
			odd = append(odd, o)
		}
	}
	s := typ("string")
	out := []Break{}
	for _, o := range odd {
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
			}](ctx, l, adapter.ChatRequest{Images: []adapter.Blob{vs[n-1].big}, User: fmt.Sprintf("Look at the %s in this picture. First say how much of it can be seen. Then name what stands or lies on it. Then answer: is there %s on it? It would look like this: %s. \"yes\", \"no\", or \"cannot_tell\" when hardly anything of the %s can be seen or it is too dark.", o.Surface, article(o.Thing), o.Look, o.Surface),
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

// isProp looks at a thing once more, beside the list of what belongs to the scene. The texts say "bakery peel", the
// eye says "scoop", and three good takes were thrown away for a thing that was the point of the scene.
func isProp(ctx context.Context, l loaded, vs []view, o oddThing) (bool, error) {
	names, list := []string{}, ""
	for _, v := range vs {
		for _, p := range v.props {
			if !slices.Contains(names, p.name) {
				names = append(names, p.name)
				list += fmt.Sprintf("- %s: %s\n", p.name, p.look)
			}
		}
	}
	at := slices.IndexFunc(vs, func(v view) bool { // the view it was noted in
		n := 0
		for _, x := range v.Things {
			if plain(x.Thing) == strings.TrimPrefix(o.Thing, "second ") {
				n++
			}
		}
		return n > 1 || n == 1 && !strings.HasPrefix(o.Thing, "second ")
	})
	if len(names) == 0 || at < 0 {
		return false, nil
	}
	s := typ("string")
	got, err := chat[struct {
		Looks string `json:"looks"`
		Is    string `json:"is"`
	}](ctx, l, adapter.ChatRequest{Images: []adapter.Blob{vs[at].big}, User: fmt.Sprintf("Somebody noted %s on the %s in this picture: %s. The text of the picture: %s\n\nThese props belong to the scene:\n%s\nlooks: what the thing in the picture looks like. text_puts: what the text of this picture has somebody put, hold or leave there, or \"nothing\". beside: whether that prop can also be seen, apart from the noted thing. is: the prop that the noted thing stands for. The film draws props a little differently each time, shorter, folded, open or with another handle, so a thing in the place where the text puts a prop is that prop. \"none\" when it is a different kind of thing altogether, such as a flowerpot when the text only has a candle, or one more beside the prop itself.", article(o.Thing), o.Surface, o.Look, vs[at].framing, list),
		Schema: inOrder{{"looks", s}, {"text_puts", s}, {"beside", enum("yes", "no")}, {"is", enum(append(slices.Clone(names), "none")...)}}})
	return err == nil && got.Is != "none" && got.Is != "", err
}

// candidates lists every kind of thing that is noted in some views and not in others where its surface can be seen.
func candidates(vs []view) []oddThing {
	out := []oddThing{}
	for _, v := range vs {
		count := map[string]int{}
		for _, x := range v.Things {
			name, on := plain(x.Thing), plain(x.On)
			if count[name]++; count[name] > 1 {
				name = "second " + name
			}
			if name == "" || slices.ContainsFunc(out, func(o oddThing) bool { return o.Thing == name && o.Surface == on }) {
				continue
			}
			o := oddThing{Thing: name, Look: x.Look, Surface: on}
			has := 0
			for i, w := range vs {
				if !slices.ContainsFunc(w.Tops, func(t string) bool { return plain(t) == on }) {
					continue
				}
				o.Views = append(o.Views, i+1)
				n := 0
				for _, y := range w.Things {
					if plain(y.Thing) == strings.TrimPrefix(name, "second ") {
						n++
					}
				}
				if n > 1 || n == 1 && !strings.HasPrefix(name, "second ") {
					has++
				}
			}
			if len(o.Views) >= 3 && has < len(o.Views) {
				out = append(out, o)
			}
		}
	}
	return out
}

func plain(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, a := range []string{"a ", "an ", "the "} {
		s = strings.TrimPrefix(s, a)
	}
	return s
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

func propsOf(refs []RefItem) []prop {
	out := []prop{}
	for _, r := range refs {
		if r.Item.Kind == domain.KindProp {
			out = append(out, prop{r.Item.Name, noStop(r.Version.Description)})
		}
	}
	return out
}
