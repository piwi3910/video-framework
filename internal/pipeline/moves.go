package pipeline

import (
	"fmt"
	"strings"
)

// Move is a camera move or an effect whose wording has been tried on H3. The words matter more than they seem to:
// most come from loopforge0/shotsmith, which rendered and watched each one.
type Move struct {
	Name    string  `json:"name"`
	Group   string  `json:"group"` // Quiet, Closer or wider, Around, Reveal, With a walk, Tension, Magic and effects
	Use     string  `json:"use"`   // when it helps the story
	Framing string  `json:"framing"`
	Camera  string  `json:"camera"`
	Action  string  `json:"action,omitempty"` // effects happen in the action, not in the camera
	Seconds float64 `json:"seconds"`          // it needs at least this long
}

var Moves = []Move{
	{"Static shot", "Quiet", "Dialogue and acting", "Medium shot at eye level", "The camera is a static shot, locked off on a tripod for the whole shot: it does not push, pan, tilt or shake, and the framing never changes", "", 2},
	{"Handheld", "Quiet", "Being in the room with somebody", "Medium shot at eye level", "The camera is handheld and shakes slightly, as if a person holds it and breathes", "", 2},
	{"Push in", "Closer or wider", "A thought lands, or a lie shows", "Medium shot at eye level", "The camera pushes in toward the person's face", "", 3},
	{"Pull out", "Closer or wider", "Somebody is left alone", "Close-up at eye level", "The camera pulls out from the person's face until the empty room around them shows", "", 3},
	{"Into the eye", "Closer or wider", "Going into a memory", "Close-up of the face", "The camera pushes in with large amplitude at slow speed toward the person's face and keeps going past it until one eye fills the entire frame edge to edge", "", 4},
	{"Crash zoom", "Closer or wider", "A shock", "A wide shot shows the person small and complete in the frame", "The camera is locked off on a tripod and holds the wide shot completely still for the first second only; only the zoom lens changes and the camera body never moves. Between one frame and the next the lens crash zooms in to a tight close-up of the person's face. After it lands, the close-up is locked and does not change", "", 4},
	{"Rack focus", "Closer or wider", "Somebody behind them matters", "The first person sits close to the camera in sharp focus, the second stands far behind, soft and unfocused", "The camera holds a static shot. The focus then racks from the near face to the far one; the near face falls into soft blur as the far one becomes sharp", "", 4},
	{"Arc to the side", "Around", "Seeing what a face hides", "Medium shot at eye level", "The camera performs an arc shot to the left at slow speed, travelling a quarter of a circle around the person from the front to the side while keeping them centred, so the background swings past behind them, and the shot ends on their profile", "", 5},
	{"Full circle", "Around", "The world turns around them", "Medium shot at eye level", "The camera performs an arc shot around the person with large amplitude at fast speed, sweeping a complete circle and returning to the front", "", 5},
	{"Rise above", "Around", "Somebody becomes small", "Medium shot at eye level", "The camera jibs up at slow speed in one sweeping arc, rising from chest height up and over the person while tilting down to keep them in frame, and ends in a high angle looking down on them with the place spread out around them", "", 5},
	{"Down from above", "Around", "Arriving at somebody", "A high wide shot from well above looks down on the person", "The camera cranes down at slow speed, pedestalling down and tilting up as it descends, and comes to rest at eye level in a medium close-up of the face", "", 5},
	{"Slow pan", "Reveal", "The place first, then the person", "A wide shot looks across the place, with no one in view", "The camera stays in one place and pans right at slow speed across the place, and comes to rest on the person standing at the right, framing them in a medium shot", "", 5},
	{"Tilt up", "Reveal", "Who is standing there", "A chest-height camera angled down frames only the person's feet and lower legs, the face out of frame", "The camera stays in one place and tilts up at slow speed, travelling up the legs, body and shoulders, and comes to rest on the face in a medium close-up, so the person is only revealed at the end", "", 5},
	{"Tilt down", "Reveal", "From the ceiling or the sky to a person", "The camera, angled steeply up, frames what is high above, with no one in view", "The camera stays in one place and tilts down at slow speed, travelling down from high above to the person below, and comes to rest on them in a medium shot", "", 5},
	{"Whip pan", "Reveal", "From one person to another in a fright", "Medium shot of the first person", "The camera starts framed on the first person, then whip pans right away from them and lands on the second person, everything between them smearing into streaked horizontal motion blur, the frame settling and resolving sharply on the second person", "", 4},
	{"Lead the walk", "With a walk", "Two things to say on the way", "Medium shot at eye level", "The camera performs a tracking shot backward ahead of the person at the same walking pace, leading them and holding the same steady medium shot the whole way while the setting moves past behind them", "", 4},
	{"Beside the walk", "With a walk", "Somebody on the way to something", "A level medium shot side-on to the person", "The camera trucks right at the same pace, gliding sideways in a perfectly straight line and keeping the person in profile at the centre of the frame, while the setting slides past from right to left", "", 4},
	{"Walks past us", "With a walk", "Leaving", "A wide shot shows the person full length", "The person walks straight toward the lens, growing from a full figure to a close-up, and passes right beside the camera; the camera pans right at fast speed as they go by, and follows them from behind as they walk on", "", 5},
	{"Low and strong", "Tension", "Power changes hands", "A low-angle medium shot, the lens just above the ground and tilted up", "The camera stays low near the ground and tilted up at the person the whole time, and pushes in at slow speed until they tower over the frame", "", 4},
	{"Tilted horizon", "Tension", "Something is wrong", "Medium close-up", "The camera rolls clockwise into a canted dutch angle and holds there, the horizon tilted, the person off-axis", "", 3},
	{"Jaws effect", "Tension", "The moment of understanding", "A head-and-shoulders close-up", "The camera performs a reverse Hitchcock dolly zoom: it pulls out while simultaneously zooming in, the zoom exactly cancelling the pull, so that the person's size and position in frame stay exactly constant. Only the background changes: it grows, flattens and crowds in close behind them", "", 5},
	{"Floating", "Magic and effects", "Magic lifts a person", "A medium shot from the head to the knees", "The camera pulls out slowly to a full-length shot that shows the ground beneath the feet", "The heels lift, then the toes leave the ground and the person rises smoothly upward until they float well above it, toes pointed down, a clear gap of empty air beneath the feet. Hair and clothes lift and drift as if underwater", 5},
	{"Turning to dust", "Magic and effects", "Somebody is lost", "A static medium close-up from the chest up", "The camera is a static shot, locked off on a tripod", "The person starts to dissolve into dust, beginning at the very top of the head and moving steadily downward in one continuous sweep. Exactly at the moving edge they turn into a dense spray of loose grains, like dry sand blown off the top of a dune, carried off to the left on a steady wind. Below the edge they stay completely solid and unchanged", 5},
	{"Gone in an instant", "Magic and effects", "Somebody vanishes", "A wide static shot shows the person full length", "The camera is a static shot, locked off on a tripod", "Suddenly the body disappears in an instant: for a split second the clothes keep their shape, standing upright and empty, then they crumple and drop straight down in a small soft heap. Nothing else moves", 5},
	{"Time races by", "Magic and effects", "Hours or years pass", "A static medium-wide shot of the person standing still", "The camera is a static shot, locked off on a tripod", "The person stands still while everything around them plays as a fast time-lapse: light and shadows sweep across the room and candles burn down in seconds", 5},
}

// moveList is what the writer sees. It may adapt who and what, but the way the camera is described works as it is.
func moveList() string {
	var b strings.Builder
	b.WriteString("Camera moves that work on this video model. Use one only where it says something, at most one in three cuts, and keep its wording; put the right person or thing in it:\n")
	for _, m := range Moves {
		if m.Group == "Quiet" {
			continue // the normal case, and its wording is for a whole shot
		}
		fmt.Fprintf(&b, "- %s (%s; at least %g s): %s.", m.Name, strings.ToLower(m.Use), m.Seconds, m.Camera)
		if m.Action != "" {
			fmt.Fprintf(&b, " Action: %s.", m.Action)
		}
		b.WriteString("\n")
	}
	return b.String()
}
