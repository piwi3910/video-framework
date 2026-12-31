package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

// The rules of this file and of the writer are the ones that the open short drama projects agree on, see docs/LEARNED.md.
// What can be counted is checked here, and the model gets its own mistakes back. Taste stays in the instructions.
const (
	wordsPerSecond = 2.6
	lineWords      = 18 // what a person says in one breath
	planTries      = 4
	writeTries     = 4
)

type planInput struct {
	EpisodeID string  `json:"episode_id"`
	Idea      string  `json:"idea"`
	Seconds   float64 `json:"seconds"`
}

// Plan turns an idea into the outline of an episode: its scenes, and library items for everything that must stay the same.
func (p *Pipeline) Plan(t *store.T, episodeID, idea string, seconds float64, w When) (j domain.Job, err error) {
	e, err := t.Episode(episodeID)
	if err != nil {
		return
	}
	if idea = strings.TrimSpace(idea); idea == "" {
		return j, domain.Bad("Tell the writer what the story is about.")
	}
	if seconds == 0 {
		seconds = 60
	}
	if seconds < 15 || seconds > 180 {
		return j, domain.Bad("An episode lasts 15 to 180 seconds. Longer videos reach fewer new viewers on Shorts and Reels.")
	}
	if ss, err := t.Scenes(episodeID); err != nil {
		return j, err
	} else if len(ss) > 0 {
		return j, domain.Busy("This episode has scenes already. Delete them first, or plan a new episode.")
	}
	return t.Enqueue(store.NewJob{ProjectID: e.ProjectID, Type: "plan", Agent: domain.RoleWriter, Title: fmt.Sprintf("Plan episode %d: %s", e.Number, e.Title), Priority: w.Priority, RunAfter: w.RunAfter, Input: planInput{e.ID, idea, seconds}})
}

type outline struct {
	Secret     string   `json:"what_really_happened"`
	Wants      string   `json:"what_each_person_wants"`
	Turns      []string `json:"turning_points"`
	Title      string   `json:"title"`
	Logline    string   `json:"logline"`
	Hook       string   `json:"hook"`
	Ending     string   `json:"ending"`
	Characters []struct {
		Name    string `json:"name"`
		Look    string `json:"look"`
		Clothes string `json:"clothes"`
		Voice   string `json:"voice"`
	} `json:"characters"`
	Places []thing `json:"places"`
	Props  []thing `json:"props"`
	Scenes []struct {
		Title      string   `json:"title"`
		Place      string   `json:"place"`
		Characters []string `json:"characters"`
		Happens    string   `json:"what_happens"`
		Turn       string   `json:"what_changes"`
		Seconds    float64  `json:"seconds"`
	} `json:"scenes"`
}
type thing struct {
	Name string `json:"name"`
	Look string `json:"look"`
}

const planRules = `You plan one episode of a short drama that is watched upright on a phone.
- The hook is the first picture: somebody already moving, with something at stake that shows without words. Never a still object, never people greeting each other.
- First decide what really happened before the story starts, and what each person wants and hides. It has to be concrete: a debt, a letter, a child, a lie about one evening. "Something" and "the past" are not answers.
- turning_points: 3 to 5 moments in which the viewer learns something new that turns the story, each in one sentence with the actual fact. One of them turns around who is in the right.
- A scene is one place and one time. People who go on talking in the same room are still in the same scene, so an episode of a minute has 1 to 3 scenes.
- what_happens tells the story: who says, hides or finds out what, in order. Which way somebody walks is not story.
- Every scene changes something between the people in it. Cut small talk, travel and explanations.
- The ending is a picture or a sentence that opens a question.
- Few people and few places: 1 to 3 characters who matter, 1 or 2 places for a minute. At most two people are in the picture together.
- Only actions that everybody has seen a thousand times: walking, sitting down, handing something over, opening a door, turning away. No fights, no crowds, no tricks with tools, no small print that has to be read.
- look: what a camera sees, in one or two sentences, and nothing about feelings or story. A person: age, face, hair, build and one feature that only this person has. Leave clothes out of it. A place: size, materials, colours, where the light comes from and two landmarks that are fixed, such as a window, a fireplace or a beam. Nothing loose that somebody could pick up: tables and shelves are bare, and a cup or a candle that matters is a prop.
- clothes: every piece with its colour and cut, the same for the whole episode.
- voice: sex, age, pitch, pace and texture, such as "a woman of 40, low and dry, slow, with a slight rasp".
- props: only objects that somebody handles and that matter to the story.
- Names in normal writing, such as "Mara", not in capitals.
- Use what the library already has, by its exact name, and don't describe it again under a new name.`

func (o outline) problems(seconds float64, have map[string]string) (out []string) {
	add := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	who, where := map[string]bool{}, map[string]bool{}
	for n, k := range have {
		who[n], where[n] = who[n] || k == domain.KindCharacter, where[n] || k == domain.KindPlace
	}
	key := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	seen := map[string]bool{}
	name := func(n, kind string) {
		k := key(n)
		if k == "" {
			add("A %s has no name.", kind)
		} else if seen[k] {
			add("%q is used twice. Every person, place and object needs its own name.", n)
		}
		seen[k] = true
	}
	for _, c := range o.Characters {
		name(c.Name, "character")
		who[key(c.Name)] = true
		if have[key(c.Name)] == "" && (len(strings.Fields(c.Look)) < 8 || len(strings.Fields(c.Clothes)) < 4 || len(strings.Fields(c.Voice)) < 4) {
			add("%s needs a full look, clothes and voice.", c.Name)
		}
	}
	for _, x := range o.Places {
		name(x.Name, "place")
		where[key(x.Name)] = true
		if have[key(x.Name)] == "" && len(strings.Fields(x.Look)) < 10 {
			add("The place %s needs a fuller look.", x.Name)
		}
	}
	for _, x := range o.Props {
		name(x.Name, "prop")
	}
	if len(o.Characters) > 4 {
		add("There are %d characters. Use at most 4.", len(o.Characters))
	}
	if most := 1 + int(math.Ceil(seconds/45)); len(o.Places) > most {
		add("There are %d places. Use at most %d in %.0f seconds.", len(o.Places), most, seconds)
	}
	if strings.TrimSpace(o.Hook) == "" || strings.TrimSpace(o.Ending) == "" {
		add("The hook and the ending are both needed.")
	}
	if len(o.Turns) < 3 {
		add("There are %d turning points. Give 3 to 5.", len(o.Turns))
	}
	if len(strings.Fields(o.Secret)) < 12 || len(strings.Fields(o.Wants)) < 12 {
		add("Say in full sentences what really happened, and what each person wants.")
	}
	total := 0.0
	if len(o.Scenes) == 0 {
		add("There are no scenes.")
	}
	for i, s := range o.Scenes {
		total += s.Seconds
		if i > 0 && key(s.Place) == key(o.Scenes[i-1].Place) && strings.EqualFold(strings.Join(s.Characters, "|"), strings.Join(o.Scenes[i-1].Characters, "|")) {
			add("Scenes %d and %d are in the same place with the same people. Join them into one longer scene.", i, i+1)
		}
		if len(strings.Fields(s.Happens)) < int(s.Seconds) {
			add("Scene %d lasts %.0f seconds and is told in %d words. Tell what they say, hide and find out.", i+1, s.Seconds, len(strings.Fields(s.Happens)))
		}
		if !where[key(s.Place)] {
			add("Scene %d plays in %q, which is not among the places.", i+1, s.Place)
		}
		for _, c := range s.Characters {
			if !who[key(c)] {
				add("Scene %d has %q, who is not among the characters.", i+1, c)
			}
		}
		if len(s.Characters) == 0 {
			add("Scene %d has nobody in it.", i+1)
		}
		if s.Seconds < 8 {
			add("Scene %d lasts %g seconds. A scene needs at least 8, so join it with another one.", i+1, s.Seconds)
		}
	}
	if len(o.Scenes) > 0 && math.Abs(total-seconds) > seconds*0.2 {
		add("The scenes last %.0f seconds together, and the episode should last about %.0f.", total, seconds)
	}
	return
}

func (p *Pipeline) plan(ctx context.Context, r queue.Run) (res queue.Result, err error) {
	l, err := p.load(ctx, r.Job)
	if err != nil {
		return
	}
	var in planInput
	if err = json.Unmarshal(r.Job.Input, &in); err != nil {
		return
	}
	var e domain.Episode
	var items []domain.LibraryItem
	before := []domain.Episode{}
	if err = p.S.Do(ctx, func(t *store.T) (err error) {
		if e, err = t.Episode(in.EpisodeID); err != nil {
			return
		}
		if before, err = t.Episodes(e.ProjectID); err != nil {
			return
		}
		items, err = t.Items(e.ProjectID, "")
		return
	}); err != nil {
		return
	}
	var q strings.Builder
	fmt.Fprintf(&q, "%s\n\nProject: %s\n%s\nLanguage of the spoken lines: %s\n", planRules, l.project.Name, l.project.Description, l.project.Language)
	for _, x := range before {
		if x.Number < e.Number && x.Synopsis != "" {
			fmt.Fprintf(&q, "Episode %d, %s: %s\n", x.Number, x.Title, x.Synopsis)
		}
	}
	have := map[string]string{}
	q.WriteString("\nThe library already has:\n")
	for _, i := range items {
		if slices.Contains([]string{domain.KindCharacter, domain.KindPlace, domain.KindProp}, i.Kind) {
			have[strings.ToLower(i.Name)] = i.Kind
			fmt.Fprintf(&q, "- %s %s: %s\n", i.Kind, i.Name, noStop(i.Latest.Description))
		}
	}
	if len(have) == 0 {
		q.WriteString("nothing yet\n")
	}
	fmt.Fprintf(&q, "\nThe episode lasts about %.0f seconds.\nThe idea: %s\n", in.Seconds, in.Idea)

	s, list := typ("string"), func(of any) map[string]any { return arr(of) }
	look := inOrder{{"name", s}, {"look", s}}
	schema := inOrder{{"what_really_happened", s}, {"what_each_person_wants", s}, {"turning_points", list(s)}, {"title", s}, {"logline", s}, {"hook", s}, {"ending", s},
		{"characters", list(inOrder{{"name", s}, {"look", s}, {"clothes", s}, {"voice", s}})}, {"places", list(look)}, {"props", list(look)},
		{"scenes", list(inOrder{{"title", s}, {"place", s}, {"characters", list(s)}, {"what_happens", s}, {"what_changes", s}, {"seconds", typ("number")}})}}
	var o outline
	var bad []string
	ask, tries := q.String(), 0
	for tries = 1; ; tries++ {
		if o, err = chat[outline](ctx, l, adapter.ChatRequest{User: ask, Schema: schema, MaxTokens: 6000}); err != nil {
			return
		}
		if bad = o.problems(in.Seconds, have); len(bad) == 0 {
			break
		}
		if tries == planTries {
			return res, fmt.Errorf("the outline still has mistakes after %d tries: %s", tries, strings.Join(bad, " "))
		}
		was, _ := json.Marshal(o)
		ask = fmt.Sprintf("%s\nYour last outline:\n%s\n\nCorrect only this and send the whole outline again:\n- %s\n", q.String(), was, strings.Join(bad, "\n- "))
	}
	// A second reader finds what counting can't. Its notes get one round, and a version with new mistakes is not used.
	notes, err := p.editorial(ctx, l, in, o)
	if err != nil {
		return
	}
	if len(notes) > 0 {
		was, _ := json.Marshal(o)
		better, err := chat[outline](ctx, l, adapter.ChatRequest{Schema: schema, MaxTokens: 6000,
			User: fmt.Sprintf("%s\nYour outline:\n%s\n\nThe script editor says:\n- %s\n\nImprove the outline with these notes and send the whole outline again.\n", q.String(), was, strings.Join(notes, "\n- "))})
		if err != nil {
			return res, err
		}
		if len(better.problems(in.Seconds, have)) == 0 {
			o = better
		}
	}
	out := map[string]any{"tries": tries, "outline": o, "editor": notes}
	return queue.Result{Output: out, Apply: func(t *store.T) error { return p.applyPlan(t, e, o, out) }}, nil
}

// editorial reads an outline the way a viewer would who can leave at any second.
func (p *Pipeline) editorial(ctx context.Context, l loaded, in planInput, o outline) ([]string, error) {
	b, _ := json.Marshal(o)
	l.agent.Instructions = "You are a script editor for short dramas on phones. You are strict and concrete, and you never praise."
	s := typ("string")
	x, err := chat[struct {
		Notes []string `json:"notes"`
	}](ctx, l, adapter.ChatRequest{MaxTokens: 2500, Schema: inOrder{
		{"viewer_understands", s}, {"weakest_moment", s}, {"notes", map[string]any{"type": "array", "items": s, "maxItems": 5}}},
		User: fmt.Sprintf("The idea was: %s\n\nThe outline of the episode:\n%s\n\nWrite what a viewer understands who only sees and hears the scenes, and where they would swipe away. Then give up to 5 notes that say exactly what to change. Look at this: is the hook a person in motion with something at stake? Is every turning point really told in a scene, with the fact itself? Does each scene end differently from how it began? Is the ending a question that makes people want the next episode? Can everything be shown with everyday actions?", in.Idea, b)})
	return x.Notes, err
}

// applyPlan makes the scenes and the drafts in the library, and has pictures made of what is new.
func (p *Pipeline) applyPlan(t *store.T, e domain.Episode, o outline, out map[string]any) error {
	now, err := t.Scenes(e.ID)
	if err != nil {
		return err
	}
	if len(now) > 0 {
		return domain.Busy("Somebody added scenes to this episode while it was planned.")
	}
	items, err := t.Items(e.ProjectID, "")
	if err != nil {
		return err
	}
	made := []string{}
	var after []string // what the next picture waits for: clothes are drawn on the face from the picture before
	var last string    // the job of the last picture
	item := func(kind, name string, parent *string, look, picture string) (string, error) {
		for _, i := range items {
			if i.Kind == kind && strings.EqualFold(i.Name, strings.TrimSpace(name)) {
				return i.ID, nil
			}
		}
		i, err := t.CreateItem(e.ProjectID, kind, name, parent, look, nil)
		if err != nil {
			return "", err
		}
		made = append(made, i.ID)
		if a, err := t.AgentFor(e.ProjectID, domain.RoleCasting); err != nil {
			return "", err
		} else if picture != "" && a.ModelID != nil {
			j, err := p.Generate(t, i.ID, picture, "", When{after: after})
			if err != nil {
				return "", err
			}
			last = j.ID
		}
		return i.ID, nil
	}
	for _, c := range o.Characters {
		id, err := item(domain.KindCharacter, c.Name, nil, c.Look, "front")
		if err != nil {
			return err
		}
		if !slices.Contains(made, id) {
			continue // somebody we know keeps their own clothes and voice
		}
		if last != "" {
			after = []string{last}
		}
		if _, err = item(domain.KindOutfit, c.Name+"'s clothes", &id, c.Clothes, "full"); err != nil {
			return err
		}
		after = nil
		if id, err = item(domain.KindVoice, c.Name+"'s voice", &id, c.Voice, ""); err != nil {
			return err
		}
		if a, err := t.AgentFor(e.ProjectID, domain.RoleVoiceDesign); err != nil {
			return err
		} else if a.ModelID != nil {
			if _, err := p.Generate(t, id, "audio", "", When{}); err != nil {
				return err
			}
		}
	}
	for _, x := range o.Places {
		last = ""
		id, err := item(domain.KindPlace, x.Name, nil, x.Look, "full")
		if err != nil {
			return err
		}
		if last == "" { // it was there before, or there are no pictures
			continue
		}
		if ok, err := canBuildSets(t, e.ProjectID); err != nil {
			return err
		} else if ok { // from the start, so that no shot is made before its room stands still
			if _, err := p.buildSetAfter(t, id, setInput{Plates: true}, When{after: []string{last}}); err != nil {
				return err
			}
		}
	}
	for _, x := range o.Props {
		if _, err := item(domain.KindProp, x.Name, nil, x.Look, "full"); err != nil {
			return err
		}
	}
	for i, s := range o.Scenes {
		text := fmt.Sprintf("Place: %s. Characters: %s. About %.0f seconds.\n%s\nWhat changes: %s\nWhat really happened: %s\nWhat they want: %s", s.Place, strings.Join(s.Characters, ", "), s.Seconds, s.Happens, s.Turn, o.Secret, o.Wants)
		if i == 0 {
			text += "\nThe episode opens with: " + o.Hook
		}
		if i == len(o.Scenes)-1 {
			text += "\nThe episode ends with: " + o.Ending
		}
		if _, err := t.SaveScene(domain.Scene{EpisodeID: e.ID, Title: s.Title, Description: text}); err != nil {
			return err
		}
	}
	if e.Synopsis == "" {
		e.Synopsis = o.Logline
	}
	if _, err := t.SaveEpisode(e); err != nil {
		return err
	}
	out["item_ids"] = made
	return nil
}

// --- The writer's rules

const writeRules = `Everything the brief says happens or is said in the shots, in as many shots as that takes. Its facts stay exact: who did it, whose thing it is, who is whose relative.
Write shots. A shot is one clip of 6 to 14 seconds that the video model makes in one go, and it holds 2 to 5 cuts.
- A cut is one camera position. It lasts 2 to 4 seconds, longer only when somebody is still speaking. Mix short and long ones.
- In a conversation, cut to the face of the one who speaks, and then to the one who hears it. A reaction without words says more than another line.
- After a wide cut comes a close one. Two cuts in a row never have the same framing.
- An important action gets a cut of its own, close on the hands or the object.
- Each cut shows something new: another person, object, side or moment. To come closer to the same thing, let the camera push in within the cut.
- framing: size and angle, the lens, what is behind the person and where the light comes from, and where the person is in the picture, such as "Close-up at eye level, 85 mm lens, the dark stone wall out of focus behind her, candlelight from below, she is on the left and looks right". Keep people on their own side of the picture during a scene.
- camera: one movement or none, in plain words, such as "The camera pushes in toward her face". Leave out how far and how fast. "The camera holds still" or "The camera is slightly handheld" is the normal case.
- items: every person, place and thing that can be seen, and what each person wears.
- seen: everybody whose face or body is in the picture, and nobody else. Somebody who speaks but isn't in seen is a voice from outside the picture, over the face of the one who listens. Use that at most once in a shot.
- view: which side of the place is behind the people, from the list with the place. One person at one spot always has the same view. "none" only for a close-up of a thing.
- framing names everybody in seen by name, and says where each one is: left or right, sitting, standing or walking, at what piece of furniture, facing whom. It uses the materials and things that the place really has. Leave out faces, hair and clothes: the pictures of the people show them.
- start: the first picture of the cut in one sentence: where each hand is, where each important thing lies, what is open or closed, lit or dark. It continues from the end of the cut before.
- end: the last picture of the cut, in the same way. What a hand took is still in that hand in the next cut, or somebody has put it down.
- action: one thing that is finished within the cut, the way from start to end. Describe bodies, not feelings: a jaw tightens, shoulders drop, fingers close around a cup. Say only what is there, never what is missing. In the last cut, say in what position it ends.
- Magic and other effects are physical: say where the light starts, what it touches, how it moves dust, hair, cloth or flames, and what the person does because of it. One effect in a cut.
- Never have three people in one cut.
- Lines are short, one breath each, and sound like that person. Leave half unsaid. After two or three lines somebody does something.
- Somebody who doesn't speak in a cut has closed lips.
- manner: how it is said, with what lies under it.
- sound: what is heard besides voices, in the order in which it happens.`

func speechSeconds(line string) float64 {
	return max(0.6, float64(len(strings.Fields(line)))/wordsPerSecond+0.2)
}

// writingProblems counts what can be counted. seconds is how long the scene should last, 0 when nobody said so.
func writingProblems(w written, seconds float64) (out []string) {
	add := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	total, quiet := 0.0, false
	for i, s := range w.Shots {
		if len(s.Cuts) == 0 {
			continue
		}
		if len(s.Cuts) > 6 {
			add("Shot %d has %d cuts. Use at most 6.", i+1, len(s.Cuts))
		}
		length, away := 0.0, 0
		for k, c := range s.Cuts {
			need := c.Seconds
			if len(c.Lines) == 0 {
				quiet = true
			} else {
				say := cutLead + cutTail
				for n, x := range c.Lines {
					say += speechSeconds(x.Line)
					if n > 0 {
						say += voiceGap
					}
					if words := len(strings.Fields(x.Line)); words > lineWords {
						add("Shot %d, cut %d: a line has %d words. Use at most %d, or split it.", i+1, k+1, words, lineWords)
					}
				}
				need = max(need, say)
			}
			for _, who := range c.Seen {
				if !named(c.Framing, who) {
					add("Shot %d, cut %d: the framing doesn't say where %s is. Name everybody who is seen.", i+1, k+1, who)
				}
			}
			for _, x := range c.Lines {
				if len(c.Seen) > 0 && !slices.Contains(c.Seen, x.Speaker) {
					away++
				}
			}
			if strings.TrimSpace(c.Action) == "" || strings.TrimSpace(c.Framing) == "" {
				add("Shot %d, cut %d needs both framing and action.", i+1, k+1)
			}
			if k > 0 && strings.EqualFold(strings.TrimSpace(c.Framing), strings.TrimSpace(s.Cuts[k-1].Framing)) {
				add("Shot %d: cuts %d and %d have the same framing.", i+1, k, k+1)
			}
			length += need
		}
		if away > 1 {
			add("Shot %d has %d lines from people outside the picture. Show the one who speaks.", i+1, away)
		}
		if length > 14 {
			add("Shot %d needs about %.0f seconds with its lines. Use at most 14, so move cuts to another shot.", i+1, length)
		}
		total += length
	}
	if total == 0 {
		return
	}
	if !quiet {
		add("Every cut has a line. Add cuts in which somebody acts or listens.")
	}
	if seconds > 0 && math.Abs(total-seconds) > seconds*0.3 {
		add("The shots last about %.0f seconds together, and the scene should last about %.0f.", total, seconds)
	}
	return
}

var aboutSeconds = regexp.MustCompile(`About (\d+) seconds`)

// sceneSeconds reads the length that the planner wrote into a scene.
func sceneSeconds(text string) float64 {
	var n float64
	if m := aboutSeconds.FindStringSubmatch(text); m != nil {
		fmt.Sscan(m[1], &n)
	}
	return n
}

var errNoShots = errors.New("the writer sent no shots")

// withClothes adds what a person wears when the writer forgot it, if there is only one possibility.
// Without it the clothes change from shot to shot.
func withClothes(ids []string, items []domain.LibraryItem) []string {
	for _, who := range items {
		if who.Kind != domain.KindCharacter || !slices.Contains(ids, who.ID) {
			continue
		}
		own := []string{}
		for _, x := range items {
			if x.Kind == domain.KindOutfit && x.ParentID != nil && *x.ParentID == who.ID && x.Approved != nil {
				own = append(own, x.ID)
			}
		}
		if len(own) == 1 && !slices.Contains(ids, own[0]) {
			ids = append(ids, own[0])
		}
	}
	return ids
}

// wholeAction joins the way from the first to the last picture of a cut.
func wholeAction(start, action, end string) string {
	out := sentence(action)
	if s := strings.TrimSpace(start); s != "" {
		out = "At the start: " + sentence(s) + " " + out
	}
	if e := strings.TrimSpace(end); e != "" {
		out += " At the end: " + sentence(e)
	}
	return strings.TrimSpace(out)
}
