package pipeline

import (
	"strings"
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestOddOnes(t *testing.T) {
	vs := []view{}
	for _, id := range []string{"a", "b", "c", "d"} {
		vs = append(vs, view{still: still{shot: domain.Shot{ID: id, Spec: domain.ShotSpec{Cuts: []domain.Cut{{}, {}}}}, cut: 2}})
	}
	pot := oddThing{Thing: "flowerpot", Look: "red clay", Surface: "table"}
	if got := oddOnes(vs, pot, []int{3}, []int{0, 1}); len(got) != 1 || got[0].Shot != "d" || !strings.HasPrefix(got[0].Problem, "Cut 2: A flowerpot stands") || !got[0].Sure {
		t.Errorf("one view has it: %+v", got)
	}
	if got := oddOnes(vs, pot, []int{0, 1, 2}, []int{3}); len(got) != 1 || got[0].Shot != "d" || !strings.Contains(got[0].Problem, "missing") {
		t.Errorf("one view lacks it: %+v", got)
	}
	if got := oddOnes(vs, pot, []int{0}, []int{1}); got != nil {
		t.Errorf("two views prove nothing: %+v", got)
	}
}

func TestCandidates(t *testing.T) {
	type thing = struct {
		Thing string `json:"thing"`
		On    string `json:"on"`
		Look  string `json:"look"`
	}
	c, pot := thing{"candle", "table", "tall"}, thing{"Pot", "the table", "clay"}
	vs := []view{{Tops: []string{"table"}, Things: []thing{c}}, {Tops: []string{"floor"}}, {Tops: []string{"the table"}, Things: []thing{c}}, {Tops: []string{"table"}, Things: []thing{c, pot, c}}}
	got := candidates(vs)
	if len(got) != 2 || got[0].Thing != "pot" || len(got[0].Views) != 3 || got[1].Thing != "second candle" {
		t.Errorf("%+v", got)
	}
}
