package pipeline

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/piwi3910/video-framework/internal/adapter"
)

func TestMoveToTheLips(t *testing.T) {
	ps := []adapter.Phrase{{Start: 0.85, End: 1.5, To: 0.85}, {Start: 2.11, End: 2.65, To: 3.165}}
	cs := moveCaptions([]phrase{{"It found me.", 0.8, 1.97, 0}, {"Light it.", 1.97, 2.73, 0}}, ps)
	if cs[0] != (phrase{"It found me.", 0.8, 1.97, 0}) || math.Abs(cs[1].start-3.025) > 1e-6 {
		t.Errorf("%+v", cs)
	}
	if !moved(ps) || moved(ps[:1]) {
		t.Error("moved")
	}

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "in.wav")
	if err := run(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=f=300:d=4:r=48000", "-af", "volume='between(t,0.85,1.5)+between(t,2.11,2.65)':eval=frame", "-ac", "2", in); err != nil {
		t.Fatal(err)
	}
	out, err := moveVoice(t.Context(), dir, in, ps, 96)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	b = b[len(b)-4*4*voiceRate:]
	loud := func(at float64) bool { // in the 50 ms from here
		most := 0
		for i := int(at * voiceRate); i < int((at+0.05)*voiceRate); i++ {
			most = max(most, int(int16(uint16(b[4*i])|uint16(b[4*i+1])<<8)))
		}
		return most > 500
	}
	for at, want := range map[float64]bool{1.1: true, 2.3: false, 3.0: false, 3.3: true, 3.6: true, 3.85: false} {
		if loud(at) != want {
			t.Errorf("at %g s: loud is %v", at, !want)
		}
	}
}
