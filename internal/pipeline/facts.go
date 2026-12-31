package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/piwi3910/video-framework/internal/adapter"
)

type factList struct {
	Facts []struct {
		Fact    string `json:"fact"`
		Script  string `json:"script"`
		Verdict string `json:"verdict"`
	} `json:"facts"`
}

// lostFacts compares a script with its brief. The writer once kept one line of four, and made "his mother's book" into
// "your grandmother's book". Everything after that was made well, for the wrong story.
func (p *Pipeline) lostFacts(ctx context.Context, l loaded, brief string, w written) (out []string, err error) {
	if len(strings.Fields(brief)) < 6 {
		return nil, nil // there is nothing to lose
	}
	script, err := json.Marshal(w)
	if err != nil {
		return nil, err
	}
	s := typ("string")
	schema := inOrder{{"facts", arr(inOrder{{"fact", s}, {"script", s}, {"verdict", enum("kept", "changed", "missing")}})}}
	a, err := chat[factList](ctx, l, adapter.ChatRequest{User: fmt.Sprintf(`Compare a script with its brief.
%s

The script:
%s

List everything that the brief says somebody does, says or finds out, one fact at a time, at most 12. Leave out moods, looks and advice about how to film.
- fact: the fact, with who did it and whose thing or relative it is.
- script: the words of the script that show it or say it, or "nothing".
- verdict: "kept" when a viewer learns it from what is seen or said, in any words. "changed" when the script says something else, such as another owner, relative or person. "missing" when a viewer never learns it.`, brief, script), Schema: schema, MaxTokens: 3000})
	if err != nil {
		return nil, err
	}
	for _, f := range a.Facts {
		switch f.Verdict {
		case "missing":
			out = append(out, "The brief says this, and nobody sees or hears it: "+sentence(f.Fact))
		case "changed":
			out = append(out, fmt.Sprintf("The brief says: %s The script has it differently: %s", sentence(f.Fact), sentence(f.Script)))
		}
	}
	return
}
