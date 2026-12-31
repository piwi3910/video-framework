package pipeline

import (
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestLinesThatAreJustTooLongAreSaidFaster(t *testing.T) {
	cuts := []domain.Cut{{Seconds: 3}, {Seconds: 4}, {Seconds: 4}}
	said := []spoken{{"a", "", 1, 2.2}, {"b", "", 2, 5.6}, {"c", "", 3, 4.9}}
	slow, fast := lay(said, cuts, 11, 1), lay(said, cuts, 11, 1.1)
	if slow.need <= 15 || fast.need >= slow.need || fast.frames > Frames(15) {
		t.Errorf("slow %.2f, fast %.2f", slow.need, fast.need)
	}
	if len(fast.starts) != 3 || len(fast.lines) != 3 || fast.at[1] < fast.starts[1] || fast.at[2] < fast.starts[2] {
		t.Errorf("%+v", fast)
	}
}
