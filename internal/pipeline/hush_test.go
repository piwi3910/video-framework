package pipeline

import (
	"math"
	"testing"
)

func TestHush(t *testing.T) {
	level := func(a []float32, from, to float64) float64 {
		s, n := 0.0, 0
		for i := int(from * voiceRate); i < int(to*voiceRate); i++ {
			s += float64(a[2*i]) * float64(a[2*i])
			n++
		}
		return math.Sqrt(s / float64(n))
	}
	a := make([]float32, 2*5*voiceRate) // a quiet room with a loud murmur from 2 to 3 s
	for i := range len(a) / 2 {
		v := 0.01 * math.Sin(float64(i)*0.05)
		if i > 2*voiceRate && i < 3*voiceRate {
			v = 0.5 * math.Sin(float64(i)*0.03)
		}
		a[2*i], a[2*i+1] = float32(v), float32(v)
	}
	hush(a, []span{{1.9, 3.1}})
	room, was := level(a, 0.2, 1.5), level(a, 2.1, 2.9)
	if was > room*1.3 || was < room*0.7 {
		t.Errorf("the room is at %f and the hushed place at %f", room, was)
	}
	// Nothing quiet to take: the place falls silent.
	b := []float32{1, 1, 1, 1}
	hush(b, []span{{-1, 1}})
	if b[0] != 0 || b[3] != 0 {
		t.Errorf("%v", b)
	}
}
