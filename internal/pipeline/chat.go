package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// How many earlier messages the model reads again.
const chatMemory = 16

const chatFirst = 100 // somebody is waiting for the answer

// persona is what each agent answers for. It speaks through the Chat agent's model,
// because most agents run on models that can't hold a conversation.
var persona = map[string]string{
	domain.RoleWriter:      "You are the writer. You talk about story, shots, order, pace and spoken lines.",
	domain.RoleCasting:     "You are the casting agent. You make the reference pictures of people, clothes, places and props, and keep their descriptions exact.",
	domain.RoleDrafter:     "You are the director of photography for quick drafts. You talk about framing, camera, action and light.",
	domain.RoleRenderer:    "You are the director of photography. You talk about framing, camera, action and light in the finished shot.",
	domain.RoleReviewer:    "You are the reviewer. You look for mistakes in pictures and say what you see, also when the user missed it or is wrong about it.",
	domain.RoleRuleChecker: "You are the rule checker. You turn comments into rules that can be checked on a picture, such as: the jacket ends at the waist.",
	domain.RoleChecker:     "You explain the measurements of faces, voices and words.",
	domain.RoleRepair:      "You are the repair agent. You pick the one change most likely to fix a take.",
}

type chatInput struct {
	MessageID string `json:"message_id"`
	AnswerID  string `json:"answer_id"`
}

// Say adds the user's message to a conversation and queues the answer.
func (p *Pipeline) Say(t *store.T, m domain.Message) ([]domain.Message, error) {
	if _, ok := persona[m.Agent]; !ok {
		return nil, domain.Bad("Choose an agent to talk to.")
	}
	m.Text = strings.TrimSpace(m.Text)
	if m.Text == "" && m.Marked == nil {
		return nil, domain.Bad("Write a comment, or mark something on a picture.")
	}
	title, project, err := p.target(t, m.Target, m.TargetID)
	if err != nil {
		return nil, err
	}
	if m.ProjectID != project {
		return nil, domain.ErrNotFound
	}
	a, err := t.AgentFor(project, domain.RoleChat)
	if err != nil {
		return nil, err
	}
	if a.ModelID == nil {
		return nil, domain.Busy("Point the Chat agent to a model first, under Agents and models.")
	}
	m.Author, m.State, m.Changes, m.Error, m.JobID = "you", domain.MessageDone, nil, "", nil
	if m, err = t.AddMessage(m); err != nil {
		return nil, err
	}
	r, err := t.AddMessage(domain.Message{ProjectID: project, Agent: m.Agent, Target: m.Target, TargetID: m.TargetID, Author: "agent", State: domain.MessageThinking})
	if err != nil {
		return nil, err
	}
	j, err := t.Enqueue(store.NewJob{ProjectID: project, Type: "chat", Agent: domain.RoleChat, Title: fmt.Sprintf("Answer about %s", title), Priority: chatFirst, Input: chatInput{m.ID, r.ID}})
	if err != nil {
		return nil, err
	}
	r.JobID = &j.ID
	return []domain.Message{m, r}, t.SaveMessage(r)
}

func (p *Pipeline) target(t *store.T, kind, id string) (title, project string, err error) {
	switch kind {
	case domain.TargetEpisode:
		e, err := t.Episode(id)
		return e.Title, e.ProjectID, err
	case domain.TargetShot:
		s, err := t.Shot(id)
		if err != nil {
			return "", "", err
		}
		pr, err := t.ShotProject(id)
		return s.Title, pr.ID, err
	case domain.TargetItem:
		i, err := t.Item(id)
		return i.Name, i.ProjectID, err
	}
	return "", "", domain.Bad("You can talk about an episode, a shot or a library item.")
}

// chatFailed puts the reason in the conversation, where the user is looking.
func chatFailed(t *store.T, j domain.Job) error {
	var in chatInput
	if err := json.Unmarshal(j.Input, &in); err != nil {
		return err
	}
	r, err := t.Message(in.AnswerID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	cur, err := t.Job(j.ID)
	if err != nil {
		return err
	}
	r.State, r.Error = domain.MessageError, cur.Error
	if r.Error == "" {
		r.Error = "The answer was cancelled."
	}
	return t.SaveMessage(r)
}

// desk is everything in view during a conversation, with the labels the model may use for it.
type desk struct {
	text   strings.Builder
	scenes map[string]domain.Scene       // "1"
	shots  map[string]domain.Shot        // "1.2"
	items  map[string]domain.LibraryItem // by name
	names  map[string]string             // item id -> name
	voices map[string]string             // character id -> voice item id
	target string                        // the label of the shot this is about
	item   *domain.LibraryItem
}

func keysOf[V any](m map[string]V) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func lines(ds []domain.DialogueLine, names map[string]string) string {
	out := []string{}
	for _, d := range ds {
		s := names[d.SpeakerItemID]
		if d.Manner != "" {
			s += " (" + d.Manner + ")"
		}
		out = append(out, s+": "+d.Line)
	}
	return strings.Join(out, "\n")
}

func (d *desk) addShot(label string, s domain.Shot) {
	d.shots[label] = s
	fmt.Fprintf(&d.text, "\nShot %s %q, %g s, %s\naction: %s\nframing: %s\ncamera: %s\nsound: %s\n", label, s.Title, s.Spec.DurationS, s.Status, s.Spec.Action, s.Spec.Framing, s.Spec.Camera, s.Spec.Sound)
	if l := lines(s.Spec.Dialogue, d.names); l != "" {
		fmt.Fprintf(&d.text, "lines:\n%s\n", l)
	}
	in := []string{}
	for _, r := range s.Refs {
		in = append(in, r.ItemName)
	}
	fmt.Fprintf(&d.text, "uses: %s\n", strings.Join(in, ", "))
}

func openDesk(t *store.T, pr domain.Project, kind, id string) (*desk, error) {
	d := &desk{scenes: map[string]domain.Scene{}, shots: map[string]domain.Shot{}, items: map[string]domain.LibraryItem{}, names: map[string]string{}, voices: map[string]string{}}
	fmt.Fprintf(&d.text, "Project: %s\n%s\nStyle: %s\nPicture shape: %s\n", pr.Name, pr.Description, pr.Style, pr.Aspect)
	all, err := t.Items(pr.ID, "")
	if err != nil {
		return nil, err
	}
	d.text.WriteString("\nLibrary:\n")
	for _, i := range all {
		d.names[i.ID] = i.Name
		if i.Kind == domain.KindVoice && i.ParentID != nil {
			d.voices[*i.ParentID] = i.ID
		}
		if i.Approved != nil {
			d.items[i.Name] = i
			fmt.Fprintf(&d.text, "- %s (%s): %s\n", i.Name, i.Kind, i.Approved.Description)
		}
	}
	switch kind {
	case domain.TargetItem:
		i, err := t.Item(id)
		if err != nil {
			return nil, err
		}
		d.item = &i
		fmt.Fprintf(&d.text, "\nThis conversation is about the library item %s (%s).\ndescription: %s\nrules:\n- %s\npictures: %d\n", i.Name, i.Kind, i.Latest.Description, strings.Join(i.Latest.Rules, "\n- "), len(i.Latest.Files))
		return d, nil
	case domain.TargetShot:
		s, err := t.Shot(id)
		if err != nil {
			return nil, err
		}
		sc, err := t.Scene(s.SceneID)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&d.text, "\nScene %d: %s. %s\n", sc.Number, sc.Title, sc.Description)
		d.target = fmt.Sprintf("%d.%d", sc.Number, s.Number)
		d.addShot(d.target, s)
		if k := s.LatestTake; k != nil {
			fmt.Fprintf(&d.text, "Its newest take is a %s, %s.\n", k.Quality, k.Status)
			for _, f := range k.Findings {
				fmt.Fprintf(&d.text, "- %s: %s\n", f.Source, f.Detail)
			}
		}
		fmt.Fprintf(&d.text, "\nThis conversation is about shot %s.\n", d.target)
		return d, nil
	}
	e, err := t.Episode(id)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&d.text, "\nEpisode %d: %s\n%s\n", e.Number, e.Title, e.Synopsis)
	scs, err := t.Scenes(id)
	if err != nil {
		return nil, err
	}
	for _, sc := range scs {
		d.scenes[fmt.Sprint(sc.Number)] = sc
		fmt.Fprintf(&d.text, "\nScene %d: %s. %s\n", sc.Number, sc.Title, sc.Description)
		ss, err := t.Shots(sc.ID)
		if err != nil {
			return nil, err
		}
		for _, s := range ss {
			d.addShot(fmt.Sprintf("%d.%d", sc.Number, s.Number), s)
		}
	}
	return d, nil
}

// inOrder is an object whose fields the model fills in this order. A plain map is sorted by name, so the model
// had to write the details of a change before it could choose what kind of change it is.
type inOrder []field

type field struct {
	Name string
	Of   any
}

func (o inOrder) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	names := []string{}
	b.WriteString(`{"type":"object","properties":{`)
	for i, f := range o {
		v, err := json.Marshal(f.Of)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%q:%s", f.Name, v)
		names = append(names, f.Name)
	}
	req, err := json.Marshal(names)
	fmt.Fprintf(&b, `},"required":%s,"additionalProperties":false}`, req)
	return b.Bytes(), err
}

func constant(v string) map[string]any { return map[string]any{"const": v} }

// schema only offers changes that make sense for what is on the desk.
func (d *desk) schema() json.RawMessage {
	s, num := typ("string"), map[string]any{"type": "number", "minimum": 4, "maximum": 15}
	who := []string{}
	for n, i := range d.items {
		if i.Kind == domain.KindCharacter {
			who = append(who, n)
		}
	}
	slices.Sort(who)
	speaker, item := s, s
	if len(who) > 0 {
		speaker = enum(who...)
	}
	if len(d.items) > 0 {
		item = enum(keysOf(d.items)...)
	}
	line := inOrder{{"speaker", speaker}, {"line", s}, {"manner", s}}
	op := func(name string, fs ...field) inOrder { return append(inOrder{{"op", constant(name)}}, fs...) }
	ops := []any{}
	if len(d.shots) > 0 {
		shot := field{"shot", enum(keysOf(d.shots)...)}
		what, most := []string{"title", "action", "framing", "camera", "sound"}, 0
		for _, x := range d.shots {
			most = max(most, len(x.Spec.Dialogue))
		}
		for i := range most {
			what = append(what, fmt.Sprintf("line %d", i+1))
		}
		most = 0
		for _, x := range d.shots {
			most = max(most, len(x.Spec.Cuts))
		}
		for i := range most {
			what = append(what, fmt.Sprintf("cut %d", i+1))
		}
		ops = append(ops,
			op("edit_shot", shot, field{"field", enum(what...)}, field{"value", s}),
			op("lines", shot, field{"lines", arr(line)}),
			op("duration", shot, field{"seconds", num}),
			op("items", shot, field{"items", arr(item)}),
			op("new_take", shot, field{"quality", enum(domain.QualityStoryboard, domain.QualityDraft, domain.QualityFinal)}))
		if len(d.scenes) > 0 {
			ops = append(ops, op("move_shot", shot, field{"number", typ("integer")}), op("remove_shot", shot))
		}
	}
	if len(d.scenes) > 0 {
		ops = append(ops, op("add_shot", field{"scene", enum(keysOf(d.scenes)...)}, field{"number", typ("integer")}, field{"title", s}, field{"action", s}, field{"framing", s},
			field{"camera", s}, field{"sound", s}, field{"seconds", num}, field{"lines", arr(line)}, field{"items", arr(item)}))
	}
	if d.item != nil {
		ops = append(ops, op("describe", field{"value", s}), op("rules", field{"rules", arr(s)}))
		if d.item.Kind != domain.KindVoice && d.item.Kind != domain.KindSound {
			ops = append(ops, op("picture", field{"view", enum("front", "side", "back", "full", "detail", "other")}, field{"value", s}))
		}
	} else if len(d.items) > 0 {
		ops = append(ops, op("library", field{"item", item}, field{"value", s}))
	}
	ops = append(ops, op("instructions", field{"value", s}))
	b, err := json.Marshal(inOrder{{"reply", s}, {"todo", map[string]any{"type": "array", "maxItems": 12, "items": s}}, {"changes", map[string]any{"type": "array", "maxItems": 12, "items": map[string]any{"anyOf": ops}}}})
	if err != nil {
		panic(err) // only plain values go in
	}
	return b
}

const chatGuide = `Changes you can propose. The user sees each one and decides.
- edit_shot: replace one field of an existing shot with its complete new text. "line 1" is the first spoken line of the shot: give only the words that are said. "cut 1" is what happens in the first cut of the shot. Keep what the comment is not about. Never add a shot to change one.
- duration, lines, items, move_shot, add_shot, remove_shot: for shots. "lines" replaces all spoken lines of the shot, to add or remove one. A shot number is scene.shot.
- new_take: make the shot again: storyboard is a still in seconds, draft a small quick clip, final the full render.
- describe, rules, picture: for a library item. "picture" makes a new reference picture and "value" says what must be different.
- library: a new description for a library item. Use it when the fault is in the item itself, because a shot copies how its items look: a coat that is too long, a prop that is missing a detail. Changing the framing only hides such a fault.
- instructions: a lasting instruction for you in this whole project. Only when the user asks for something from now on.
In descriptions say what is visible, never what is absent. Return an empty list when nothing has to change. When a prop has to stay the same between shots, describe it in the same words in each of them.
Write the reply first: what you see or think, then what you change. Then list in "todo" each separate change in a few words, with its shot or item. Then write one change for every entry in "todo", in the same order.`

type said struct {
	Reply   string   `json:"reply"`
	Todo    []string `json:"todo"`
	Changes []struct {
		Op      string   `json:"op"`
		Shot    string   `json:"shot"`
		Scene   string   `json:"scene"`
		Item    string   `json:"item"`
		Field   string   `json:"field"`
		Value   string   `json:"value"`
		View    string   `json:"view"`
		Quality string   `json:"quality"`
		Seconds float64  `json:"seconds"`
		Number  int      `json:"number"`
		Title   string   `json:"title"`
		Action  string   `json:"action"`
		Framing string   `json:"framing"`
		Camera  string   `json:"camera"`
		Sound   string   `json:"sound"`
		Rules   []string `json:"rules"`
		Items   []string `json:"items"`
		Lines   []struct {
			Speaker string `json:"speaker"`
			Line    string `json:"line"`
			Manner  string `json:"manner"`
		} `json:"lines"`
	} `json:"changes"`
}

func specText(s domain.ShotSpec, names map[string]string) string {
	out := s.Action + "\nFraming: " + s.Framing + "\nCamera: " + s.Camera + "\nSound: " + s.Sound
	for i, c := range s.Cuts {
		out += fmt.Sprintf("\nCut %d, %g s: %s. %s. %s", i+1, c.Seconds, noStop(c.Framing), noStop(c.Action), noStop(c.Camera))
	}
	if l := lines(s.Dialogue, names); l != "" {
		out += "\n" + l
	}
	return fmt.Sprintf("%s\n%g seconds", out, s.DurationS)
}

// changes turns the model's labels into real things, and drops what doesn't exist or changes nothing.
// The second result names library items that already are what the model wanted.
func (d *desk) changes(x said, instructions string) ([]domain.Change, []string) {
	out, already := []domain.Change{}, []string{}
	seen := map[string]bool{}
	for _, c := range x.Changes {
		s, shot := d.shots[c.Shot]
		if !shot && slices.Contains([]string{"edit_shot", "duration", "lines", "items", "new_take", "remove_shot", "move_shot"}, c.Op) {
			continue
		}
		n := domain.Change{Op: c.Op, ShotID: s.ID, Field: c.Field, Value: strings.TrimSpace(c.Value)}
		name := fmt.Sprintf("Shot %s, %s", c.Shot, s.Title)
		ids := []string{}
		use := func(id string) {
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		say := []domain.DialogueLine{}
		for _, l := range c.Lines {
			if i, ok := d.items[l.Speaker]; ok && strings.TrimSpace(l.Line) != "" {
				say = append(say, domain.DialogueLine{SpeakerItemID: i.ID, Line: strings.TrimSpace(l.Line), Manner: l.Manner})
			}
		}
		switch c.Op {
		case "edit_shot":
			old := map[string]string{"title": s.Title, "action": s.Spec.Action, "framing": s.Spec.Framing, "camera": s.Spec.Camera, "sound": s.Spec.Sound}
			var at int
			if _, err := fmt.Sscanf(c.Field, "line %d", &at); err == nil {
				if at < 1 || at > len(s.Spec.Dialogue) {
					continue
				}
				n.Op, n.Lines = "lines", slices.Clone(s.Spec.Dialogue)
				for _, r := range s.Refs {
					n.ItemIDs = append(n.ItemIDs, r.ItemID)
				}
				old[c.Field], n.Lines[at-1].Line = n.Lines[at-1].Line, strings.Trim(n.Value, `"`)
				n.Value = n.Lines[at-1].Line
			}
			if _, err := fmt.Sscanf(c.Field, "cut %d", &at); err == nil {
				if at < 1 || at > len(s.Spec.Cuts) {
					continue
				}
				old[c.Field] = s.Spec.Cuts[at-1].Action
			}
			n.Label, n.Before, n.After = name+": "+c.Field, old[c.Field], n.Value
		case "duration":
			n.Value = fmt.Sprint(c.Seconds)
			n.Label, n.Before, n.After = name+": length", fmt.Sprintf("%g seconds", s.Spec.DurationS), n.Value+" seconds"
		case "lines":
			for _, r := range s.Refs {
				use(r.ItemID)
			}
			for _, l := range say {
				use(l.SpeakerItemID)
				use(d.voices[l.SpeakerItemID])
			}
			n.Lines, n.ItemIDs = say, ids
			n.Label, n.Before, n.After = name+": spoken lines", lines(s.Spec.Dialogue, d.names), lines(say, d.names)
			if n.After == "" {
				n.After = "Nobody speaks"
			}
		case "items":
			was, now := []string{}, []string{}
			for _, r := range s.Refs {
				was = append(was, r.ItemName)
			}
			for _, l := range s.Spec.Dialogue { // who speaks has to stay
				use(l.SpeakerItemID)
				use(d.voices[l.SpeakerItemID])
			}
			for _, x := range c.Items {
				if i, ok := d.items[x]; ok {
					use(i.ID)
				}
			}
			for _, id := range ids {
				now = append(now, d.names[id])
			}
			slices.Sort(was)
			slices.Sort(now)
			n.ItemIDs, n.Label, n.Before, n.After = ids, name+": items", strings.Join(was, ", "), strings.Join(now, ", ")
		case "new_take":
			n.Quality, n.Label, n.After = c.Quality, name, map[string]string{"storyboard": "Make a new storyboard picture", "draft": "Make a quick draft", "final": "Render in final quality"}[c.Quality]
		case "remove_shot":
			n.Label, n.Before, n.After = name, specText(s.Spec, d.names), "Remove this shot"
		case "move_shot":
			n.Place, n.Label, n.Before, n.After = c.Number, name, fmt.Sprintf("Place %d", s.Number), fmt.Sprintf("Place %d", c.Number)
		case "add_shot":
			sc, ok := d.scenes[c.Scene]
			if !ok || strings.TrimSpace(c.Action) == "" {
				continue
			}
			for _, x := range c.Items {
				if i, ok := d.items[x]; ok {
					use(i.ID)
				}
			}
			for _, l := range say {
				use(l.SpeakerItemID)
				use(d.voices[l.SpeakerItemID])
			}
			n.SceneID, n.Title, n.Place, n.ItemIDs = sc.ID, strings.TrimSpace(c.Title), c.Number, ids
			if n.Title == "" {
				n.Title = "New shot"
			}
			n.Spec = &domain.ShotSpec{Action: c.Action, Framing: c.Framing, Camera: c.Camera, Sound: c.Sound, DurationS: min(max(c.Seconds, 4), 15), Dialogue: say}
			n.Label, n.After = fmt.Sprintf("New shot in scene %s, place %d: %s", c.Scene, c.Number, n.Title), specText(*n.Spec, d.names)
		case "describe", "rules", "picture":
			if d.item == nil {
				continue
			}
			n.ItemID, n.Label = d.item.ID, d.item.Name
			switch c.Op {
			case "describe":
				n.Label, n.Before, n.After = n.Label+": description", d.item.Latest.Description, n.Value
			case "rules":
				n.Rules = c.Rules
				n.Label, n.Before, n.After = n.Label+": rules", strings.Join(d.item.Latest.Rules, "\n"), strings.Join(c.Rules, "\n")
			case "picture":
				n.Role, n.Label, n.After = c.View, n.Label+": new "+c.View+" picture", n.Value
			}
		case "library":
			i, ok := d.items[c.Item]
			if !ok {
				continue
			}
			n.Op, n.ItemID = "describe", i.ID
			n.Label, n.Before, n.After = i.Name+" in the library: description", i.Latest.Description, n.Value
		case "instructions":
			n.Label, n.Before, n.After = "What this agent is told in this project", instructions, n.Value
		default:
			continue
		}
		if strings.TrimSpace(n.After) == "" {
			continue
		}
		if n.After == n.Before {
			if n.ItemID != "" && !slices.Contains(already, n.Label) {
				already = append(already, n.Label)
			}
			continue
		}
		if key := n.Op + n.Label + n.After; !seen[key] {
			seen[key] = true
			out = append(out, n)
		}
	}
	return out, already
}

func (p *Pipeline) chat(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in chatInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var ask domain.Message
	var thread []domain.Message
	var d *desk
	var self domain.Agent
	var look []domain.AssetFile
	err = p.S.Do(ctx, func(t *store.T) (err error) {
		if ask, err = t.Message(in.MessageID); err != nil {
			return
		}
		if thread, err = t.Thread(ask.Agent, ask.TargetID); err != nil {
			return
		}
		if self, err = t.AgentFor(l.project.ID, ask.Agent); err != nil {
			return
		}
		d, err = openDesk(t, l.project, ask.Target, ask.TargetID)
		return
	})
	if err != nil {
		return
	}
	var q strings.Builder
	switch {
	case ask.Marked != nil:
		if ask.Picture != nil {
			look = append(look, *ask.Picture)
		}
		look = append(look, *ask.Marked)
		fmt.Fprintf(&q, "Frame %d is the picture with the user's red marks on it. The comment is about what is inside the marks. The marks are not part of the picture.\n", len(look))
		for i, m := range ask.Marks {
			fmt.Fprintf(&q, "Mark %d (%s): x %d to %d, y %d to %d, in thousandths of the picture.\n", i+1, m.Shape, m.Box[0], m.Box[2], m.Box[1], m.Box[3])
		}
	case d.item != nil:
		for _, f := range d.item.Latest.Files {
			if strings.HasPrefix(f.Mime, "image/") && len(look) < 3 {
				look = append(look, f)
			}
		}
	}
	pics, err := p.blobs(look)
	if err != nil {
		return
	}
	if ask.Marked == nil && d.target != "" {
		if k := d.shots[d.target].LatestTake; k != nil && k.Media != nil { // what the user is looking at
			fr := []adapter.Blob{}
			if isPicture(k.Media) {
				fr, err = p.blobs([]domain.AssetFile{*k.Media})
			} else {
				fr, err = p.frames(ctx, *k.Media, 512)
			}
			if err != nil {
				return
			}
			for i := 0; i < len(fr) && len(pics) < 4; i += max(1, len(fr)/4) {
				pics = append(pics, fr[i])
			}
			q.WriteString("The frames are from the newest take of this shot, in order.\n")
		}
	}
	q.WriteString("\n" + d.text.String() + "\nConversation so far:\n")
	before := []domain.Message{}
	for _, m := range thread {
		if m.ID == ask.ID {
			break
		}
		if m.State != domain.MessageThinking && m.State != domain.MessageError {
			before = append(before, m)
		}
	}
	for _, m := range before[max(0, len(before)-chatMemory):] {
		fmt.Fprintf(&q, "%s: %s\n", m.Author, m.Text)
		for _, c := range m.Changes {
			did := "not applied"
			if m.State == domain.MessageApplied {
				did = "applied"
			}
			fmt.Fprintf(&q, "  (proposed %s, %s)\n", c.Label, did)
		}
	}
	text := ask.Text
	if text == "" {
		text = "Look at what I marked."
	}
	fmt.Fprintf(&q, "\nThe user now says: %s\n", text)

	l.agent.Instructions = persona[ask.Agent] + "\n" + l.agent.Instructions + "\n\n" + chatGuide
	if s := strings.TrimSpace(self.Instructions); s != "" {
		l.agent.Instructions += "\n\nYour standing instructions:\n" + s
	}
	x, err := chat[said](ctx, l, adapter.ChatRequest{User: q.String(), Images: pics, Schema: d.schema()})
	if err != nil {
		return
	}
	if n := len(x.Changes); n < len(x.Todo) { // small models announce changes and then forget to write them
		q.WriteString("\nYou answered: " + x.Reply + "\nThese changes are still missing. Write one change for each, and nothing else:\n- " + strings.Join(x.Todo[n:], "\n- ") + "\n")
		more, err := chat[said](ctx, l, adapter.ChatRequest{User: q.String(), Images: pics, Schema: d.schema()})
		if err != nil {
			return res, err
		}
		x.Changes = append(x.Changes, more.Changes...)
	}
	cs, already := d.changes(x, self.Instructions)
	if len(already) > 0 {
		x.Reply = strings.TrimSpace(x.Reply) + "\n\nThis already says so: " + strings.Join(already, "; ") + ". If the picture shows something else, the reference pictures are the reason. Make a new one on the item's page."
	}
	return queue.Result{Output: x, Apply: func(t *store.T) error {
		m, err := t.Message(in.AnswerID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		m.Text, m.Changes, m.State = strings.TrimSpace(x.Reply), cs, domain.MessageDone
		if len(cs) > 0 {
			m.State = domain.MessageProposed
		}
		return t.SaveMessage(m)
	}}, nil
}

// ApplyMessage does what an agent proposed: all of it, or nothing when one part can't be done.
// With a quality it also makes a new take of every shot that changed.
func (p *Pipeline) ApplyMessage(t *store.T, id, quality string) (domain.Message, error) {
	m, err := t.Message(id)
	if err != nil {
		return m, err
	}
	if m.State != domain.MessageProposed {
		return m, domain.Busy("There is nothing here to apply any more.")
	}
	touched, takes := []string{}, map[string]string{}
	touch := func(id string) {
		if !slices.Contains(touched, id) {
			touched = append(touched, id)
		}
	}
	for _, c := range m.Changes {
		if err := p.applyChange(t, m, c, touch, takes); err != nil {
			return m, err
		}
	}
	if quality != "" {
		for _, s := range touched {
			if takes[s] == "" {
				takes[s] = quality
			}
		}
	}
	for _, s := range keysOf(takes) {
		if _, err := p.RunShot(t, s, When{Quality: takes[s]}); err != nil {
			return m, err
		}
	}
	m.State = domain.MessageApplied
	if err := t.SaveMessage(m); err != nil {
		return m, err
	}
	return t.Message(id)
}

func (p *Pipeline) applyChange(t *store.T, m domain.Message, c domain.Change, touch func(string), takes map[string]string) error {
	if c.ShotID != "" {
		s, err := t.Shot(c.ShotID)
		if err != nil {
			return domain.Busy("%s no longer exists.", c.Label)
		}
		spec := s.Spec
		patch := store.ShotPatch{Spec: &spec}
		switch c.Op {
		case "edit_shot":
			switch c.Field {
			case "title":
				patch.Title = &c.Value
			case "action":
				spec.Action = c.Value
			case "framing":
				spec.Framing = c.Value
			case "camera":
				spec.Camera = c.Value
			case "sound":
				spec.Sound = c.Value
			default:
				var at int
				if fmt.Sscanf(c.Field, "cut %d", &at); at >= 1 && at <= len(spec.Cuts) {
					spec.Cuts = slices.Clone(spec.Cuts)
					spec.Cuts[at-1].Action = c.Value
				}
			}
		case "duration":
			if _, err := fmt.Sscan(c.Value, &spec.DurationS); err != nil {
				return domain.Bad("%q is not a number of seconds.", c.Value)
			}
		case "lines":
			spec.Dialogue, patch.ItemIDs = c.Lines, &c.ItemIDs
		case "items":
			patch.ItemIDs = &c.ItemIDs
		case "new_take":
			takes[s.ID] = c.Quality
			return nil
		case "remove_shot":
			return t.DeleteShot(s.ID)
		case "move_shot":
			return t.MoveShot(s.ID, c.Place)
		}
		touch(s.ID)
		_, err = t.UpdateShot(s.ID, patch)
		return err
	}
	switch c.Op {
	case "add_shot":
		s, err := t.CreateShot(c.SceneID, c.Title, *c.Spec, c.ItemIDs)
		if err != nil {
			return err
		}
		touch(s.ID)
		return t.MoveShot(s.ID, c.Place)
	case "describe":
		_, err := t.UpdateItem(c.ItemID, store.ItemPatch{Description: &c.Value})
		return err
	case "rules":
		_, err := t.UpdateItem(c.ItemID, store.ItemPatch{Rules: &c.Rules})
		return err
	case "picture":
		_, err := p.Generate(t, c.ItemID, c.Role, c.Value, When{Priority: quickFirst})
		return err
	case "instructions":
		os, err := t.Overrides(m.ProjectID)
		if err != nil {
			return err
		}
		o := domain.AgentOverride{Role: m.Agent}
		for _, x := range os {
			if x.Role == m.Agent {
				o = x
			}
		}
		o.Instructions = &c.Value
		return t.SaveOverride(m.ProjectID, o)
	}
	return domain.Bad("Unknown change %q.", c.Op)
}
