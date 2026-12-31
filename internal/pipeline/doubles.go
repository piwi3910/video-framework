package pipeline

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
)

// many finds props that may be there more than once.
var many = regexp.MustCompile(`(?i)\b(two|three|four|five|pair|pairs|several|many|set of|bunch|stack|pile|some|loose|pieces|sheets|pages|coins|keys|cards)\b`)

// single lists the props of which there is one in the whole story.
func single(ps []prop, text string) (out []prop) {
	for _, x := range ps {
		n := strings.ToLower(strings.TrimSpace(x.name))
		if n == "" || many.MatchString(n+" "+x.look) || strings.HasSuffix(n, "s") && !strings.HasSuffix(n, "ss") {
			continue
		}
		words := strings.Fields(n)
		if regexp.MustCompile(`(?i)\b(second|another|two|both|other) (\w+ )?` + regexp.QuoteMeta(words[len(words)-1])).MatchString(text) {
			continue
		}
		out = append(out, x)
	}
	return
}

// doubles looks for a second one of a prop. A man once put one letter on a bench and then another one on top of it.
// Whoever described the film without the plan said so, and still the take passed. Asked to count, with the word that
// the story has one, the model counts one. So the description is the witness, and a neutral second look confirms it.
func (p *Pipeline) doubles(ctx context.Context, l loaded, fr []adapter.Blob, seen string, ps []prop) (out []Miss, noted []string, err error) {
	s := typ("string")
	for _, x := range ps {
		a, err := chat[struct {
			Quote string `json:"quote"`
			More  string `json:"more"`
		}](ctx, l, adapter.ChatRequest{User: fmt.Sprintf("Somebody describes a piece of film:\n%s\n\nIt is about this thing: %s, %s. It may have another name in the description.\nquote: the words that say that there is a second, another or one more of it, or that it is laid on, beside or under one like it, or \"none\". more: \"yes\" when the description speaks of more than one, \"no\" otherwise. The same one seen again, opened, turned, or the parts and folds of one are not more than one.", seen, x.name, x.look),
			Schema: inOrder{{"quote", s}, {"more", enum("yes", "no")}}})
		if err != nil {
			return nil, nil, err
		}
		noted = append(noted, fmt.Sprintf("%s: more than one: %s. %s", x.name, a.More, a.Quote))
		if a.More != "yes" {
			continue
		}
		b, err := chat[struct {
			Pictures []string `json:"pictures"`
			Second   string   `json:"second"`
		}](ctx, l, adapter.ChatRequest{Images: fr, User: fmt.Sprintf("Frames of one piece of film, in order. Somebody noted about them: %q\npictures: for each frame, where %s lies or who holds it, and whether another one like it is in the same frame, in a hand, on top of it or under it. second: \"yes\" when two of them can be seen in the same frame, \"no\" when it is always the same one that is moved, opened or folded, \"unclear\" otherwise.", a.Quote, article(x.name)),
			Schema: inOrder{{"pictures", arr(s)}, {"second", enum("yes", "no", "unclear")}}})
		if err != nil {
			return nil, nil, err
		}
		noted = append(noted, fmt.Sprintf("%s: looked again: %s. %s", x.name, b.Second, strings.Join(b.Pictures, " / ")))
		if b.Second == "yes" {
			out = append(out, Miss{Planned: fmt.Sprintf("There is only one %s.", x.name), Seen: "There is a second one: " + a.Quote, Kind: "double", Weight: "story", Repeated: true})
		}
	}
	return
}
