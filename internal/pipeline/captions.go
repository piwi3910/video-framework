package pipeline

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/piwi3910/video-framework/fonts"
	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

// Captions show a few words at a time. People read them on a phone with the sound off.
const (
	phraseWords = 4
	phraseChars = 22
	phraseLeast = 0.35 // seconds
)

// phrase is what is on screen at one moment.
type phrase struct {
	text       string
	start, end float64
	bottom     int // the distance from the bottom, or 0 for the usual one
}

// spokenLine is one line of a take, with its time in the take.
type spokenLine struct {
	Text  string  `json:"line"`
	Start float64 `json:"start_s"`
	End   float64 `json:"end_s"`
}

type heardWord struct {
	Word  string  `json:"word"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// phrasesOf finds out when a take's lines are said. The recorded voice knows best, then the words that the
// checker heard. missing says why a take with lines gets no captions.
func phrasesOf(t *store.T, k domain.Take) (out []phrase, missing string, err error) {
	said := []string{}
	for _, d := range k.Spec.Dialogue {
		if s := clean(d.Line); s != "" {
			said = append(said, s)
		}
	}
	if len(said) == 0 {
		return
	}
	if !canShow(strings.Join(said, " ")) {
		return nil, "the caption font doesn't have this script", nil
	}
	var voice struct {
		Lines []spokenLine `json:"lines"`
	}
	b, err := t.StepOutput(k.ID, "voice")
	if err != nil {
		return
	}
	if k.Voice != nil && json.Unmarshal(b, &voice) == nil && len(voice.Lines) > 0 {
		for _, l := range voice.Lines {
			out = append(out, l.phrases()...)
		}
		ps, err := placed(t, k.ID)
		return moveCaptions(out, ps), "", err
	}
	var check struct {
		Measured struct {
			Words []heardWord `json:"words"`
		} `json:"measured"`
	}
	if b, err = t.StepOutput(k.ID, "check"); err != nil {
		return
	}
	if json.Unmarshal(b, &check) == nil && len(check.Measured.Words) > 0 {
		return fromWords(said, check.Measured.Words), "", nil
	}
	return nil, "nothing says when the lines are spoken", nil
}

// clean puts a line on one row, without characters that can't be seen.
func clean(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
}

// canShow tells whether the font has the letters of a text. A missing one would show as an empty box.
func canShow(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) && !unicode.In(r, unicode.Latin, unicode.Greek, unicode.Cyrillic, unicode.Common) {
			return false
		}
	}
	return true
}

// split breaks a line into phrases, at the end of a sentence or after a comma where it can.
func split(line string) []string {
	out, cur := []string{}, []string{}
	flush := func() {
		if len(cur) > 0 {
			out, cur = append(out, strings.Join(cur, " ")), nil
		}
	}
	for _, w := range strings.Fields(line) {
		if len(cur) == phraseWords || utf8.RuneCountInString(strings.Join(append(cur[:len(cur):len(cur)], w), " ")) > phraseChars {
			flush()
		}
		cur = append(cur, w)
		end, _ := utf8.DecodeLastRuneInString(strings.TrimRight(w, `"'”’)`))
		if strings.ContainsRune(".!?…", end) || len(cur) > 1 && strings.ContainsRune(",;:", end) {
			flush()
		}
	}
	flush()
	return out
}

// phrases spreads a line over its time by the number of characters.
func (l spokenLine) phrases() []phrase {
	parts := split(clean(l.Text))
	total := 0
	for _, s := range parts {
		total += utf8.RuneCountInString(s)
	}
	out, n := []phrase{}, 0
	at := func() float64 { return l.Start + (l.End-l.Start)*float64(n)/float64(total) }
	for _, s := range parts {
		p := phrase{text: s, start: at()}
		n += utf8.RuneCountInString(s)
		p.end = at()
		out = append(out, p)
	}
	return joinShort(out)
}

// fromWords shows the script at the times of the words that were heard. The two may differ a little, so a place
// in the script is looked up by how far along it is, counted in characters.
func fromWords(lines []string, heard []heardWord) []phrase {
	total, all := 0, 0
	for _, w := range heard {
		all += len(letters(w.Word))
	}
	for _, l := range lines {
		total += len(letters(l))
	}
	if total == 0 || all == 0 {
		return nil
	}
	// when gives the time at a character of the script. At the edge of two words, a start belongs to the later one.
	when := func(n int, start bool) float64 {
		x, sum := float64(n)*float64(all)/float64(total), 0.0
		for i, w := range heard {
			c := float64(len(letters(w.Word)))
			last := i == len(heard)-1
			if x < sum+c-1e-6 || last || !start && x <= sum+c+1e-6 {
				if c == 0 {
					return w.Start
				}
				return w.Start + (w.End-w.Start)*min(1, max(0, (x-sum)/c))
			}
			sum += c
		}
		return 0
	}
	out, n := []phrase{}, 0
	for _, l := range lines {
		ps := []phrase{}
		for _, s := range split(l) {
			p := phrase{text: s, start: when(n, true)}
			n += len(letters(s))
			p.end = when(n, false)
			ps = append(ps, p)
		}
		out = append(out, joinShort(ps)...)
	}
	return out
}

func letters(s string) []rune {
	out := []rune{}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			out = append(out, r)
		}
	}
	return out
}

// joinShort adds a phrase that would only flash to its shorter neighbour. All phrases are of one line.
func joinShort(ps []phrase) []phrase {
	for len(ps) > 1 {
		i := 0
		for k, p := range ps {
			if p.end-p.start < ps[i].end-ps[i].start {
				i = k
			}
		}
		if ps[i].end-ps[i].start >= phraseLeast {
			break
		}
		if i == len(ps)-1 || i > 0 && ps[i-1].end-ps[i-1].start < ps[i+1].end-ps[i+1].start {
			i--
		}
		ps[i] = phrase{text: ps[i].text + " " + ps[i+1].text, start: ps[i].start, end: ps[i+1].end}
		ps = append(ps[:i+1], ps[i+2:]...)
	}
	return ps
}

const phraseLinger = 0.5 // seconds that a phrase stays after its last word

// inClip keeps the phrases inside the clip, in order, and each on screen long enough.
func inClip(ps []phrase, seconds float64) []phrase {
	out := []phrase{}
	free := 0.0 // when the previous phrase is gone
	for _, p := range ps {
		if p.start >= seconds {
			break
		}
		p.start = max(p.start, free)
		p.end = min(max(p.end, p.start+phraseLeast), seconds)
		p.start = max(free, min(p.start, p.end-phraseLeast))
		if p.end-p.start < phraseLeast-1e-6 { // the clip ends here, so there is no room left
			if n := len(out); n > 0 {
				out[n-1].text, out[n-1].end = out[n-1].text+" "+p.text, seconds
				free = seconds
			}
			continue
		}
		out, free = append(out, p), p.end
	}
	for i := range out { // reading takes a moment longer than hearing
		next := seconds
		if i+1 < len(out) {
			next = out[i+1].start
		}
		out[i].end = max(out[i].end, min(out[i].end+phraseLinger, next))
	}
	return out
}

// look is where captions go. The apps cover the bottom fifth and the right edge of an upright video.
type look struct{ size, outline, left, right, bottom int }

func lookOf(w, h int) look {
	switch {
	case h > w:
		return look{92, 6, 90, 90, h * 520 / 1920}
	case w > h:
		return look{78, 5, w / 8, w / 8, h * 64 / 1080}
	}
	return look{76, 5, w / 12, w / 12, h * 90 / 1080}
}

// ass writes the subtitle file that ffmpeg burns in.
func ass(ps []phrase, w, h int) string {
	l := lookOf(w, h)
	var b strings.Builder
	fmt.Fprintf(&b, `[Script Info]
ScriptType: v4.00+
PlayResX: %d
PlayResY: %d
WrapStyle: 0
ScaledBorderAndShadow: yes
YCbCr Matrix: TV.709

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Line,%s,%d,&H00FFFFFF,&H00FFFFFF,&H00101010,&H80000000,-1,0,0,0,100,100,0,0,1,%d,2,2,%d,%d,%d,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
`, w, h, fonts.Name, l.size, l.outline, l.left, l.right, l.bottom)
	for _, p := range ps {
		longest := 0.0
		for _, s := range strings.Fields(p.text) {
			longest = max(longest, width(s))
		}
		small := ""
		if longest > phraseChars { // one word can't wrap, so it gets smaller
			small = fmt.Sprintf(`{\fs%d}`, int(float64(l.size)*phraseChars/longest))
		}
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Line,,0,0,%d,,%s%s\n", assTime(p.start), assTime(p.end), p.bottom, small, assText(p.text))
	}
	return b.String()
}

// width counts characters, with capitals half as wide again.
func width(s string) (n float64) {
	for _, r := range s {
		n++
		if unicode.IsUpper(r) {
			n += 0.5
		}
	}
	return
}

// assText keeps text from being read as formatting. ASS has no escape for a backslash, but an invisible
// character after it breaks up every command.
func assText(s string) string {
	return strings.NewReplacer(`\`, "\\\u2060", "{", `\{`, "}", `\}`).Replace(s)
}

func assTime(s float64) string {
	c := int(math.Round(s * 100))
	return fmt.Sprintf("%d:%02d:%02d.%02d", c/360000, c/6000%60, c/100%60, c%100)
}

func srt(ps []phrase) string {
	at := func(s float64) string {
		m := int(math.Round(s * 1000))
		return fmt.Sprintf("%02d:%02d:%02d,%03d", m/3600000, m/60000%60, m/1000%60, m%1000)
	}
	var b strings.Builder
	for i, p := range ps {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, at(p.start), at(p.end), p.text)
	}
	return b.String()
}

// burn writes a clip's captions and returns the filter that draws them.
func burn(dir, name string, ps []phrase, w, h int) (string, error) {
	fontDir := filepath.Join(dir, "fonts")
	if err := os.MkdirAll(fontDir, 0o755); err != nil {
		return "", err
	}
	font := filepath.Join(fontDir, "NotoSans-Bold.ttf")
	if _, err := os.Stat(font); err != nil {
		if err := os.WriteFile(font, fonts.NotoSansBold, 0o644); err != nil {
			return "", err
		}
	}
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte(ass(ps, w, h)), 0o644); err != nil {
		return "", err
	}
	return ",ass=filename=" + filterPath(file) + ":fontsdir=" + filterPath(fontDir), nil
}

// filterPath escapes a path twice: once as the value of an option, once for the filter graph.
func filterPath(p string) string {
	esc := func(s, chars string) string {
		var b strings.Builder
		for _, r := range s {
			if strings.ContainsRune(chars, r) {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		return b.String()
	}
	return esc(esc(p, `\':`), `\'[],;`)
}
