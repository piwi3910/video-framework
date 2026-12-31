package pipeline

import (
	"regexp"
	"slices"

	"github.com/piwi3910/video-framework/internal/domain"
)

// offScreen tells whether a line is said by somebody who isn't in the picture: the camera is on the one who listens.
// The video model has to be told, and nobody's lips have to move then.
func offScreen(spec domain.ShotSpec, d domain.DialogueLine, refs []RefItem) bool {
	if d.Cut < 1 || d.Cut > len(spec.Cuts) {
		return false
	}
	c := spec.Cuts[d.Cut-1]
	if len(c.Seen) > 0 {
		return !slices.Contains(c.Seen, d.SpeakerItemID)
	}
	speaker, other := false, false // shots from before the writer said who is in the picture
	for _, r := range refs {
		if r.Item.Kind == domain.KindCharacter && named(c.Framing, r.Item.Name) {
			if r.Item.ID == d.SpeakerItemID {
				speaker = true
			} else {
				other = true
			}
		}
	}
	return other && !speaker
}

func named(text, name string) bool {
	return regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(name) + `($|[^\pL\pN])`).MatchString(text)
}
