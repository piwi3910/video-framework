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

// doubles counts the props. A man once put one letter on a bench and then a second one on top of it. The description
// said so, and still the take passed: asked whether the letter lies on the bench, the answer is yes.
func (p *Pipeline) doubles(ctx context.Context, l loaded, fr []adapter.Blob, ps []prop) (out []Miss, noted []string, err error) {
	s := typ("string")
	for _, x := range ps {
		where, twice := "", 0
		for look := range 2 {
			images := fr[len(fr)-1:]
			if look == 1 {
				images = fr
			}
			a, err := chat[struct {
				Each  []string `json:"each"`
				Count int      `json:"count"`
			}](ctx, l, adapter.ChatRequest{Images: images, User: fmt.Sprintf("Pictures from the end of one piece of film. In the story there is exactly one %s: %s. Look at the last picture. each: every separate %s that can be seen in it, one by one, with its place, shape and which edges and corners belong to it. One thing that is folded, bent, open, cut off by the frame or mirrored in a shiny surface is still one. Two that lie on top of each other, with corners or edges that can't belong to the same one, are two. count: how many there are, 0 when none can be seen.", x.name, x.look, x.name),
				Schema: inOrder{{"each", arr(s)}, {"count", typ("integer")}}})
			if err != nil {
				return nil, nil, err
			}
			noted = append(noted, fmt.Sprintf("%s: %d: %s", x.name, a.Count, strings.Join(a.Each, "; ")))
			if a.Count < 2 {
				break
			}
			twice++
			where = strings.Join(a.Each, "; ")
		}
		if twice == 2 {
			out = append(out, Miss{Planned: fmt.Sprintf("There is only one %s.", x.name), Seen: "More than one: " + where, Kind: "double", Weight: "story", Repeated: true})
		}
	}
	return
}
