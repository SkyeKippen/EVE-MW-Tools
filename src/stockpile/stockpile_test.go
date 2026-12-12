package stockpile

import (
	"MeadowWorksTools/src/places"
	"slices"
	"testing"
)

func TestLessSortsAlphanumerically(t *testing.T) {
	names := []string{"stockpile 10", "Fuel", "Stockpile 2", "ammo", "Stockpile 1"}
	slices.SortFunc(names, func(a, b string) int { return Compare(a, b) })
	want := []string{"ammo", "Fuel", "Stockpile 1", "Stockpile 2", "stockpile 10"}
	if !slices.Equal(names, want) {
		t.Fatalf("got %v, want %v", names, want)
	}
}

func TestParseQuantity(t *testing.T) {
	good := map[string]int64{"1200": 1200, "1,200": 1200, " 1.2k ": 1200, "3M": 3_000_000, "1b": 1_000_000_000}
	for in, want := range good {
		if got, ok := ParseQuantity(in); !ok || got != want {
			t.Errorf("ParseQuantity(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "0", "-5", "1.5", "abc", "2000b"} {
		if got, ok := ParseQuantity(in); ok {
			t.Errorf("ParseQuantity(%q) = %d, want rejected", in, got)
		}
	}
}

func TestMergeTargets(t *testing.T) {
	jita, amarr := places.System{ID: 30000142}, places.System{ID: 30002187}
	list := []Stockpile{
		{StockpileId: 1, Name: "Fuel", System: jita},
		{StockpileId: 2, Name: "Ammo", System: jita},
		{StockpileId: 3, Name: "Jita", System: jita, SystemWide: true},
		{StockpileId: 4, Name: "Amarr", System: amarr},
		{StockpileId: 5, Name: "Unknown"}, // system not looked up yet
	}
	ids := func(list []Stockpile) []int64 {
		var out []int64
		for _, s := range list {
			out = append(out, s.StockpileId)
		}
		return out
	}
	got := MergeTargets(list)
	if !slices.Equal(ids(got[1]), []int64{3, 2}) {
		t.Errorf("targets of 1 = %v, want [3 2]", ids(got[1]))
	}
	if !slices.Equal(ids(got[3]), []int64{2, 1}) {
		t.Errorf("targets of 3 = %v, want [2 1]", ids(got[3]))
	}
	if len(got[4]) != 0 || len(got[5]) != 0 {
		t.Errorf("lone stockpiles got targets: %v, %v", ids(got[4]), ids(got[5]))
	}
}
