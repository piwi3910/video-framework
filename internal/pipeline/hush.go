package pipeline

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"

	"github.com/piwi3910/video-framework/internal/store"
)

const (
	hushRamp    = 0.06 // seconds
	bedLength   = 1.2  // seconds of quiet sound that fill the hushed places
	bedShortest = 0.3
	murmurPad   = 0.15 // seconds around a word that the sound model made up
)

// span is a stretch of time in seconds.
type span struct{ from, to float64 }

// murmurs lists where the check heard words outside the lines. The sound model speaks along when lips move.
func (p *Pipeline) murmurs(ctx context.Context, takeID string, lines []span) (out []span, err error) {
	var b []byte
	if err = p.S.Do(ctx, func(t *store.T) (err error) { b, err = t.StepOutput(takeID, "check"); return }); err != nil {
		return
	}
	var m struct {
		Measured struct {
			Words []struct {
				Start float64 `json:"start"`
				End   float64 `json:"end"`
			} `json:"words"`
		} `json:"measured"`
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return
	}
next:
	for _, w := range m.Measured.Words {
		mid := (w.Start + w.End) / 2
		for _, l := range lines {
			if mid >= l.from && mid <= l.to {
				continue next
			}
		}
		out = append(out, span{w.Start - murmurPad, w.End + murmurPad})
	}
	return
}

// hushFile takes the sound out of these places of a raw stereo file and lets its own quiet room go on there.
func hushFile(path string, spans []span) error {
	if len(spans) == 0 {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	a := make([]float32, len(b)/4)
	for i := range a {
		a[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	hush(a, spans)
	for i, x := range a {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return os.WriteFile(path, b, 0o644)
}

// hush works on stereo samples. Silence instead of the room made every line sit in a hole, which sounds hollow.
func hush(a []float32, spans []span) {
	n := len(a) / 2
	keep := make([]float32, n) // 1 where the sound stays, 0 where it goes
	for i := range keep {
		t, k := float64(i)/voiceRate, 1.0
		for _, s := range spans {
			// 1 outside the span, 0 inside it.
			k = min(k, 1-min(max((t-s.from+hushRamp)/hushRamp, 0), 1)*min(max((s.to+hushRamp-t)/hushRamp, 0), 1))
		}
		keep[i] = float32(k)
	}
	bed := quietest(a, keep)
	for i, k := range keep {
		if k == 1 {
			continue
		}
		var l, r float32
		if m := len(bed) / 2; m > 1 { // forward and back again, so that there is no seam
			j := i % (2*m - 2)
			if j >= m {
				j = 2*m - 2 - j
			}
			l, r = bed[2*j], bed[2*j+1]
		}
		a[2*i], a[2*i+1] = a[2*i]*k+l*(1-k), a[2*i+1]*k+r*(1-k)
	}
}

// quietest copies the quietest stretch that nothing was taken out of. Without one of a useful length it is empty.
func quietest(a, keep []float32) []float32 {
	n := len(keep)
	for size := int(bedLength * voiceRate); size >= int(bedShortest*voiceRate); size /= 2 {
		step, at, least := voiceRate/20, -1, math.Inf(1)
		for i := 0; i+size <= n; i += step {
			sum, ok := 0.0, true
			for j := i; j < i+size; j++ {
				if keep[j] < 1 {
					ok = false
					break
				}
				sum += float64(a[2*j])*float64(a[2*j]) + float64(a[2*j+1])*float64(a[2*j+1])
			}
			if ok && sum < least {
				at, least = i, sum
			}
		}
		if at >= 0 {
			return append([]float32(nil), a[2*at:2*(at+size)]...)
		}
	}
	return nil
}
