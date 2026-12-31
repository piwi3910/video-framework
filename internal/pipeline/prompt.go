package pipeline

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/domain"
)

// Reference limits of MiniMax H3.
const (
	maxPictures = 9
	maxVoices   = 3
)

// RefItem is a pinned library item, with its parent and the voice that belongs to it.
type RefItem struct {
	Item    domain.LibraryItem
	Version domain.ItemVersion
}

type Prompt struct {
	Text     string             `json:"prompt"`
	Pictures []domain.AssetFile `json:"pictures"`
	Minor    []bool             `json:"-"` // per picture: anything but the first picture of a person
	Voices   []domain.AssetFile `json:"voices"`
	LeftOut  []string           `json:"left_out"`
	Warnings []domain.Finding   `json:"-"`
	Layout   string             `json:"layout,omitempty"` // still or clip: what the set guides the render with
}

var kindRank = map[string]int{domain.KindCharacter: 0, domain.KindOutfit: 1, domain.KindPlace: 2, domain.KindJewellery: 3, domain.KindProp: 4, domain.KindStyle: 5}
var roleRank = map[string]int{"front": 0, "full": 1, "side": 2, "detail": 3, "back": 4, "other": 5}

// Naming something draws it, so "no scars" adds scars. In our tests "holds back tears" drew tears.
var negation = regexp.MustCompile(`(?i)\b(no|not|never|without|avoid|avoids|don't|doesn't|isn't|aren't|(?:holds?|holding|fights?|fighting) back)\b[^.,;]*`)

// Frames converts seconds to H3's allowed lengths: 17k+5 frames at 24 fps, rounded up.
func Frames(seconds float64) int {
	k := int(math.Ceil((math.Round(seconds*24) - 5) / 17))
	return 17*k + 5
}

func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s != "" && !strings.ContainsAny(s[len(s)-1:], ".!?") {
		s += "."
	}
	return s
}

// cutMark starts a cut the way the model learned it.
func cutMark(n int, at float64) string {
	ms := int(math.Round(at * 1000))
	return fmt.Sprintf("[Shot %d] At %02d:%02d.%03d, the shot cuts to:", n, ms/60000, ms/1000%60, ms%1000)
}

var cutMarks = regexp.MustCompile(`\[Shot (\d+)\] At [\d:.]+, the shot cuts to:`)

// retime moves the cuts in a prompt to where the recorded lines need them. starts holds one time per cut.
func retime(prompt string, starts []float64) string {
	return cutMarks.ReplaceAllStringFunc(prompt, func(m string) string {
		var n int
		fmt.Sscanf(m, "[Shot %d]", &n)
		if n < 1 || n > len(starts) {
			return m
		}
		return cutMark(n, starts[n-1])
	})
}

// People look made when their skin is perfect and nothing moves between the words.
const realPeople = "Unretouched skin with fine pores, natural blinking and breathing"

var realistic = regexp.MustCompile(`(?i)\b(real|realistic|photorealistic|photograph|footage)\b`)

// byRole puts the most useful view first. Of two pictures of the same view, the newer one goes first.
func byRole(fs []domain.AssetFile) []domain.AssetFile {
	slices.Reverse(fs)
	slices.SortStableFunc(fs, func(a, b domain.AssetFile) int { return roleRank[a.Role] - roleRank[b.Role] })
	// Another view tells more than a second picture of the same one.
	seen := map[string]bool{}
	first, again := []domain.AssetFile{}, []domain.AssetFile{}
	for _, f := range fs {
		if seen[f.Role] {
			again = append(again, f)
		} else {
			first = append(first, f)
		}
		seen[f.Role] = true
	}
	return append(first, again...)
}

func noStop(s string) string { return strings.TrimRight(strings.TrimSpace(s), ".") }

// BuildPrompt writes the six-part prompt H3 was trained on. Free-form prompts made it invent words.
func BuildPrompt(p domain.Project, spec domain.ShotSpec, refs []RefItem) (out Prompt, err error) {
	spec.Cuts = slices.Clone(spec.Cuts) // names are replaced below
	away := []bool{}
	for _, d := range spec.Dialogue {
		away = append(away, offScreen(spec, d, refs))
	}
	out.Pictures, out.Voices, out.LeftOut = []domain.AssetFile{}, []domain.AssetFile{}, []string{}
	visual := []RefItem{}
	for _, r := range refs {
		if _, ok := kindRank[r.Item.Kind]; ok {
			visual = append(visual, r)
		}
	}
	slices.SortStableFunc(visual, func(a, b RefItem) int { return kindRank[a.Item.Kind] - kindRank[b.Item.Kind] })

	st := stage(spec, refs)
	slots := maxPictures
	if st != nil {
		out.Layout = "clip"
		if !spec.Staging.Motion {
			out.Layout = "still"
			slots--
		}
	}

	home, plates, per := views(spec, refs)
	plates = plates[:min(len(plates), max(0, slots-1))]
	slots -= len(plates)

	// Hand out the picture slots in rounds, so every item gets one before any gets two.
	pics := make([][]domain.AssetFile, len(visual))
	left := make([][]domain.AssetFile, len(visual))
	for i, r := range visual {
		for _, f := range r.Version.Files {
			if f.Role == plateRole || home != nil && r.Item.ID == home.Item.ID { // a photo from another angle would win over the plates
				continue
			}
			if strings.HasPrefix(f.Mime, "image/") {
				left[i] = append(left[i], f)
			}
		}
		left[i] = byRole(left[i])
	}
	for used, more := 0, true; more; {
		more = false
		for i := range left {
			if len(left[i]) > 0 && used < slots {
				pics[i], left[i] = append(pics[i], left[i][0]), left[i][1:]
				used++
				more = true
			}
		}
	}
	for i, r := range visual {
		for _, f := range left[i] {
			out.LeftOut = append(out.LeftOut, fmt.Sprintf("%s: %s picture", r.Item.Name, f.Role))
		}
	}

	// Outfits and jewellery that belong to a character are described as part of that character.
	owner := map[string]int{}
	subject := map[string]int{}
	n := 0
	for i, r := range visual {
		if r.Item.ParentID != nil && r.Item.Kind != domain.KindPlace {
			if j := slices.IndexFunc(visual, func(v RefItem) bool { return v.Item.ID == *r.Item.ParentID }); j >= 0 {
				owner[r.Item.ID] = j
				continue
			}
		}
		if r.Item.Kind != domain.KindStyle {
			n++
			subject[visual[i].Item.ID] = n
		}
	}
	// The model knows <Subject 1>, not Vanessa. Longer names go first, so "Vanessa Reed" isn't cut in half.
	byLen := slices.Clone(visual)
	slices.SortStableFunc(byLen, func(a, b RefItem) int { return len(b.Item.Name) - len(a.Item.Name) })
	for _, r := range byLen {
		if n, ok := subject[r.Item.ID]; ok {
			re := regexp.MustCompile(`(?i)(^|[^\pL\pN])(?:the )?` + regexp.QuoteMeta(r.Item.Name) + `($|[^\pL\pN])`)
			texts := []*string{&spec.Action, &spec.Framing, &spec.Camera}
			for c := range spec.Cuts {
				texts = append(texts, &spec.Cuts[c].Action, &spec.Cuts[c].Framing, &spec.Cuts[c].Camera)
			}
			for _, f := range texts {
				*f = re.ReplaceAllString(*f, fmt.Sprintf("${1}<Subject %d>${2}", n))
			}
		}
	}
	num := map[int][]string{}
	for i := range visual {
		for _, f := range pics[i] {
			out.Minor = append(out.Minor, visual[i].Item.Kind != domain.KindCharacter || len(num[i]) > 0)
			out.Pictures = append(out.Pictures, f)
			num[i] = append(num[i], fmt.Sprintf("Picture %d", len(out.Pictures)))
		}
	}
	seen := make([]string, len(plates))
	for n, f := range plates {
		out.Minor = append(out.Minor, false)
		out.Pictures = append(out.Pictures, f)
		seen[n] = fmt.Sprintf("Picture %d", len(out.Pictures))
		for i := range visual {
			if visual[i].Item.ID == home.Item.ID {
				num[i] = append(num[i], seen[n])
			}
		}
	}
	// where says which plate is behind a cut.
	where := func(cut int) string {
		if cut >= len(per) || per[cut] < 0 || per[cut] >= len(seen) {
			return ""
		}
		return fmt.Sprintf(" The room and the camera angle of <%s>, exactly.", seen[per[cut]])
	}
	var defs, keep []string
	room := 0 // the first place
	for _, r := range visual {
		if r.Item.Kind == domain.KindPlace && room == 0 {
			room = subject[r.Item.ID]
		}
	}
	style := noStop(p.Style)
	for i, r := range visual {
		desc := noStop(r.Version.Description)
		if r.Item.Kind == domain.KindStyle {
			if style != "" {
				style += ". "
			}
			style += desc
			continue
		}
		s, ok := subject[r.Item.ID]
		if !ok {
			continue
		}
		what := map[string]string{domain.KindCharacter: "the person", domain.KindPlace: "the place", domain.KindOutfit: "the clothing", domain.KindJewellery: "the jewellery", domain.KindProp: "the object"}[r.Item.Kind]
		if len(num[i]) > 0 {
			what += " in " + strings.Join(num[i], " and ")
		}
		line := fmt.Sprintf("<Subject %d> is %s: %s", s, what, desc)
		if len(plates) > 0 && r.Item.ID == home.Item.ID { // "a small window on the left" put the wrong picture behind a cut
			line = fmt.Sprintf("<Subject %d> is %s, one room seen from different sides", s, what)
		}
		for j, o := range visual {
			if k, ok := owner[o.Item.ID]; ok && k == i {
				verb := "wearing"
				if o.Item.Kind == domain.KindProp {
					verb = "carrying"
				}
				line += ", " + verb + " " + noStop(o.Version.Description)
				if len(num[j]) > 0 {
					line += " as in " + strings.Join(num[j], " and ")
				}
			}
		}
		defs = append(defs, line+".")
		if len(num[i]) > 0 {
			k := "shape, colours and details all retained"
			if r.Item.Kind == domain.KindCharacter {
				k = "face, hairstyle and clothing all retained"
			}
			if len(plates) > 0 && r.Item.ID == home.Item.ID {
				for n, x := range seen {
					in := []string{}
					for c, v := range per {
						if v == n {
							in = append(in, fmt.Sprintf("[Shot %d]", c+1))
						}
					}
					keep = append(keep, fmt.Sprintf("<%s> (image): fully_preserved — the composition anchor of %s: camera angle, perspective, walls, windows and furniture stay exactly where they are in it; the people and things of the shot are added, and the light follows the description.", x, strings.Join(in, " and ")))
				}
				continue
			}
			if r.Item.Kind == domain.KindPlace { // things that stood in the picture of a room turned up in one cut of six
				k = "walls, windows, beams, furniture and colours all retained; what stands on tables, shelves and the floor follows the shots described below"
			}
			if room > 0 && r.Item.Kind != domain.KindPlace { // or the wall of the studio photo turns up in close-ups
				k += fmt.Sprintf("; the plain background of the picture is not used, everything happens in <Subject %d>", room)
			}
			keep = append(keep, fmt.Sprintf("<Subject %d> (image): fully_preserved — %s.", s, k))
		}
	}

	layout := ""
	if st != nil {
		var def, how string
		if out.Layout == "still" {
			out.Pictures = append(out.Pictures, domain.AssetFile{Role: "set", Name: "set"}) // rendered later, always last
		}
		def, how, layout = layoutText(spec.Staging, len(out.Pictures), subject[st.Item.ID], subject)
		defs, keep = append(defs, def), append(keep, how)
	}

	// Voices: a voice item under the character, or a sound file on the character itself.
	voice := map[string]int{}
	speakers := []string{}
	for _, d := range spec.Dialogue {
		if !slices.Contains(speakers, d.SpeakerItemID) {
			speakers = append(speakers, d.SpeakerItemID)
		}
	}
	manner := map[string]string{}
	for _, sp := range speakers {
		for _, r := range refs {
			own := r.Item.ID == sp
			child := r.Item.Kind == domain.KindVoice && r.Item.ParentID != nil && *r.Item.ParentID == sp
			if child {
				manner[sp] = noStop(r.Version.Description)
			}
			if !own && !child {
				continue
			}
			for _, f := range r.Version.Files {
				if f.Role == "audio" && voice[sp] == 0 && len(out.Voices) < maxVoices {
					out.Voices = append(out.Voices, f)
					voice[sp] = len(out.Voices)
				}
			}
		}
	}
	for i, sp := range speakers {
		if v := voice[sp]; v > 0 {
			keep = append(keep, fmt.Sprintf("<Audio %d> (audio): reference — vocal timbre and accent of <Subject %d>; the spoken words are newly given below.", v, subject[sp]))
		} else {
			out.Warnings = append(out.Warnings, domain.Finding{Code: "P-VOICE", Severity: domain.SeverityWarn, Source: "prompt", Detail: fmt.Sprintf("Speaker %d has no voice sample, so the voice can change between shots.", i+1)})
		}
	}

	var d strings.Builder
	say := func(n int) {
		l := spec.Dialogue[n]
		who := fmt.Sprintf("<Subject %d>", subject[l.SpeakerItemID])
		if m := manner[l.SpeakerItemID]; m != "" {
			who += " with " + m
		}
		how := noStop(l.Manner)
		if how == "" {
			how = "says"
		}
		i := slices.Index(speakers, l.SpeakerItemID) + 1
		if away[n] {
			fmt.Fprintf(&d, " The voice of %s, who is outside the picture, (S%d) %s: <d>[%s] %s</d> Whoever is in the picture listens with closed lips.", who, i, how, p.Language, strings.TrimSpace(l.Line))
			return
		}
		fmt.Fprintf(&d, " %s (S%d) %s: <d>[%s] %s</d>", who, i, how, p.Language, strings.TrimSpace(l.Line))
	}
	first := spec
	if len(spec.Cuts) > 0 {
		c := spec.Cuts[0]
		first.Framing, first.Action, first.Camera = c.Framing, c.Action, c.Camera
	}
	real := realistic.MatchString(style)
	if real {
		style = "Live-action, cinematic. " + style // the first words decide what kind of picture it becomes
		if slices.ContainsFunc(visual, func(r RefItem) bool { return r.Item.Kind == domain.KindCharacter }) {
			style += ". " + realPeople // not part of the style itself, which also goes into pictures of empty places
		}
	}
	if style != "" {
		d.WriteString(sentence(style) + " ")
	}
	d.WriteString("[Shot 1]" + where(0) + " " + sentence(first.Framing) + " " + sentence(first.Action))
	if first.Camera != "" {
		d.WriteString(" " + sentence(first.Camera))
	}
	if layout != "" {
		d.WriteString(" " + layout)
	}
	for n, l := range spec.Dialogue {
		if l.Cut <= 1 {
			say(n)
		}
	}
	at := 0.0
	for i := 1; i < len(spec.Cuts); i++ {
		c := spec.Cuts[i]
		at += spec.Cuts[i-1].Seconds
		fmt.Fprintf(&d, " %s%s %s %s", cutMark(i+1, at), where(i), sentence(c.Framing), sentence(c.Action))
		if c.Camera != "" {
			d.WriteString(" " + sentence(c.Camera))
		}
		for n, l := range spec.Dialogue {
			if l.Cut == i+1 {
				say(n)
			}
		}
	}
	if len(spec.Dialogue) > 0 {
		d.WriteString(" Then the lips close and all movement holds still for one second.")
	}
	if len(spec.Cuts) == 0 {
		d.WriteString(" One continuous shot with no cuts.")
	}
	d.WriteString(" No subtitles, on-screen text or watermarks.")
	if real {
		d.WriteString(" No over-smoothed skin.")
	}
	kind := "text generation"
	if len(out.Pictures) > 0 || out.Layout == "clip" {
		kind = "reference generation"
	}
	if out.Layout == "clip" {
		kind += " + video reference"
	}
	if len(out.Voices) > 0 {
		kind += " + audio reference"
	}
	if len(keep) == 0 {
		keep = []string{"N/A"}
	}
	if len(defs) == 0 {
		defs = []string{"N/A"}
	}
	sound := sentence(spec.Sound)
	if sound == "" {
		sound = "Quiet natural room tone."
	}
	out.Text = "subject_definitions:\n" + strings.Join(defs, "\n") +
		"\n\nsummary:\n" + kind + " — " + sentence(spec.Action) +
		"\n\nretention_analysis:\n" + strings.Join(keep, "\n") +
		"\n\ndetailed_description:\n" + strings.Join(strings.Fields(d.String()), " ") +
		"\n\noverall_soundscape:\n" + sound +
		"\n\nnon_diegetic_music:\nN/A"

	if strings.TrimSpace(spec.Action) == "" {
		return out, domain.Bad("Describe the action of this shot before you run it.")
	}
	check := func(where, s string) {
		if m := negation.FindString(s); m != "" {
			out.Warnings = append(out.Warnings, domain.Finding{Code: "P-NEGATION", Severity: domain.SeverityWarn, Source: "prompt", Detail: fmt.Sprintf("%s says %q. The model tends to draw what it reads, so describe what should be visible.", where, strings.TrimSpace(m))})
		}
	}
	check("The action", spec.Action)
	check("The framing", spec.Framing)
	check("The camera", spec.Camera)
	for i, c := range spec.Cuts {
		check(fmt.Sprintf("Cut %d", i+1), c.Framing+". "+c.Action+". "+c.Camera)
	}
	check("The sound", spec.Sound)
	for _, r := range visual {
		check(r.Item.Name, r.Version.Description)
	}
	if len(out.LeftOut) > 0 {
		out.Warnings = append(out.Warnings, domain.Finding{Code: "P-REFS", Severity: domain.SeverityWarn, Source: "prompt", Detail: fmt.Sprintf("The model takes %d pictures, so these were left out: %s.", slots, strings.Join(out.LeftOut, "; "))})
	}
	return out, nil
}

// stillPrompt asks for one picture of the shot: who is there, where, and what happens.
func stillPrompt(l loaded) (string, error) {
	spec := l.take.Spec
	spec.Dialogue = nil // the words would be painted into the picture
	pr, err := BuildPrompt(l.project, spec, l.refs)
	if err != nil {
		return "", err
	}
	part := func(name string) string {
		_, s, _ := strings.Cut(pr.Text, name+":\n")
		s, _, _ = strings.Cut(s, "\n\n")
		return s
	}
	out := "One still frame from a film. " + part("detailed_description") + "\n" + part("subject_definitions")
	if pr.Layout != "" { // says that the plain set picture is only a layout
		out += "\n" + part("retention_analysis")
	}
	return out, nil
}
