package prices

import (
	"testing"
	"time"
)

func TestFillMissingDays(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	saved := map[time.Time]float64{day(5): 50, day(7): 70}
	got := FillMissingDays([]time.Time{day(1), day(2), day(5), day(6), day(7), day(9)}, saved)
	want := map[time.Time]float64{day(1): 50, day(2): 50, day(6): 50, day(9): 70}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for d, p := range want {
		if got[d] != p {
			t.Errorf("%s = %v, want %v", d.Format(time.DateOnly), got[d], p)
		}
	}
	if got := FillMissingDays([]time.Time{day(1)}, nil); len(got) != 0 {
		t.Errorf("nothing saved: got %v", got)
	}
}
