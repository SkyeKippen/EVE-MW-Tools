package worth

import (
	"testing"
	"time"
)

func TestSplit(t *testing.T) {
	s := Split{Liquid: 50, Assets: 30, Plex: 20}
	if s.Total() != 100 || s.Percent(s.Assets) != 30 {
		t.Errorf("total %v, assets %v%%", s.Total(), s.Percent(s.Assets))
	}
	if (Split{}).Percent(0) != 0 {
		t.Error("an empty split should be 0%")
	}
}

func TestValueHoldings(t *testing.T) {
	quantities := map[int64]int64{34: 1000, PlexTypeID: 10, 99: 5}
	prices := map[int64]float64{34: 4.5, PlexTypeID: 5_000_000}
	assets, plex, unpriced := ValueHoldings(quantities, prices)
	if assets != 4500 || plex != 50_000_000 || unpriced != 1 {
		t.Errorf("got assets %v, plex %v, unpriced %d", assets, plex, unpriced)
	}
}

func TestSeriesCarriesForwardMissingSnapshots(t *testing.T) {
	h0 := time.Date(2026, 10, 10, 8, 0, 0, 0, time.UTC)
	h1 := h0.Add(time.Hour)
	points := Series([]Snapshot{
		{OwnerID: 1, TakenAt: h0, Split: Split{Liquid: 10, Assets: 100}},
		{OwnerID: 2, TakenAt: h0, Split: Split{Liquid: 50, Assets: 1000, Plex: 5}},
		{OwnerID: 1, TakenAt: h1, Split: Split{Liquid: 20, Assets: 120}},
		// owner 2 couldn't be read at h1
	})
	want := []Point{
		{Time: h0, Liquid: 60, Assets: 1100, Plex: 5, NetWorth: 1165},
		{Time: h1, Liquid: 70, Assets: 1120, Plex: 5, NetWorth: 1195},
	}
	if len(points) != len(want) {
		t.Fatalf("got %d points, want %d", len(points), len(want))
	}
	for i := range want {
		if points[i] != want[i] {
			t.Errorf("point %d = %+v, want %+v", i, points[i], want[i])
		}
	}
}

func TestJobOutputs(t *testing.T) {
	jobs := []IndustryJob{
		{InstallerID: 1, BlueprintTypeID: 10, ProductTypeID: 100, Runs: 5},
		{InstallerID: 1, Reaction: true, BlueprintTypeID: 20, ProductTypeID: 200, Runs: 2},
		{InstallerID: 2, BlueprintTypeID: 10, ProductTypeID: 100, Runs: 1},
		{InstallerID: 2, BlueprintTypeID: 30, ProductTypeID: 300, Runs: 1},
	}
	units := func(job IndustryJob) (int64, bool) {
		switch {
		case job.BlueprintTypeID == 10 && !job.Reaction:
			return 10, true
		case job.BlueprintTypeID == 20 && job.Reaction:
			return 200, true
		}
		return 0, false
	}
	got, unknown := JobOutputs(jobs, units)
	if unknown != 1 || got[1][100] != 50 || got[1][200] != 400 || got[2][100] != 10 || len(got[2]) != 1 {
		t.Errorf("got %v, unknown %d", got, unknown)
	}
	value, unpriced := ValueOutputs(got[1], map[int64]float64{100: 2})
	if value != 100 || unpriced != 1 {
		t.Errorf("value %v, unpriced %d", value, unpriced)
	}
}

func TestSeriesCountsIndustry(t *testing.T) {
	h0 := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	points := Series([]Snapshot{{OwnerID: 1, TakenAt: h0, Split: Split{Liquid: 10, Industry: 5}}})
	if points[0].Industry != 5 || points[0].NetWorth != 15 {
		t.Errorf("got %+v", points[0])
	}
}

func TestAfter(t *testing.T) {
	at := func(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, time.UTC) }
	points := []Point{{Time: at(10, 0)}, {Time: at(18, 10)}, {Time: at(18, 11)}, {Time: at(18, 12)}, {Time: at(20, 0)}}
	if got := After(points, HistoryStart); len(got) != 2 || !got[0].Time.Equal(at(18, 12)) {
		t.Errorf("got %v", got)
	}
	if got := After(points, at(21, 0)); got == nil || len(got) != 0 {
		t.Errorf("all before start: got %#v", got)
	}
}
