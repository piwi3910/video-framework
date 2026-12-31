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
	Things []struct {
		Thing  string `json:"thing"`
		Places []struct {
			Cut   string `json:"cut"`
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"places"`
		Jump string `json:"jump"`
	} `json:"things"`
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
	schema := inOrder{{"facts", arr(inOrder{{"fact", s}, {"script", s}, {"verdict", enum("kept", "changed", "missing")}})},
		{"things", arr(inOrder{{"thing", s}, {"places", arr(inOrder{{"cut", s}, {"start", s}, {"end", s}})}, {"jump", s}})}}
	a, err := chat[factList](ctx, l, adapter.ChatRequest{User: fmt.Sprintf(`Compare a script with its brief.
%s

The script:
%s

List everything that the brief says somebody does, says or finds out, one fact at a time, at most 12. Leave out moods, looks and advice about how to film.
- fact: the fact, with who did it and whose thing or relative it is.
- script: the words of the script that show it or say it, or "nothing".
- verdict: "kept" when a viewer learns it from what is seen or said, in any words. "changed" when the script says something else, such as another owner, relative or person. "missing" when a viewer never learns it.

Then follow every thing that somebody holds, moves, opens or gives away, at most 4.
- places: for every cut that says where the thing is, such as "shot 1, cut 2": in whose hand or on what it is at the start and at the end.
- jump: "none", or the one place where it is somewhere else at the start of a cut than at the end of the cut before, and nobody was seen moving it, such as "Shot 1 ends with the letter in Anna's hand, and shot 2 begins with it on the table".`, brief, script), Schema: schema, MaxTokens: 5000})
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
	return append(out, a.jumps()...), nil
}

func (a factList) jumps() (out []string) {
	for _, x := range a.Things {
		if j := strings.TrimSpace(x.Jump); j != "" && !strings.HasPrefix(strings.ToLower(j), "none") {
			out = append(out, fmt.Sprintf("The %s jumps: %s", strings.ToLower(strings.TrimPrefix(x.Thing, "The ")), sentence(j)))
		}
	}
	return
}
