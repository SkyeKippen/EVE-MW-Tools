package stockpile

import (
	"MeadowWorksTools/src/places"
	"slices"
	"testing"
)

func TestCount(t *testing.T) {
	const tritanium, bp = 34, 1000
	const station, athanor, raitaru, elsewhere = 60003760, 1_035_000_000_001, 1_035_000_000_002, 60008494
	const system = 30000142
	inSystem := map[int64][]places.Place{system: {
		{LocationID: station, Name: "Jita IV - Moon 4", SystemID: system},
		{LocationID: athanor, Name: "Athanor", SystemID: system},
		{LocationID: raitaru, SystemID: system}, // unreadable, no name
	}}
	list := []Stockpile{
		{StockpileId: 1, Place: places.Place{LocationID: athanor}, Items: []Item{
			{TypeId: tritanium, Kind: KindItem}, {TypeId: bp, Kind: KindBlueprintRuns}}},
		{StockpileId: 2, SystemWide: true, System: places.System{ID: system}, Items: []Item{
			{TypeId: tritanium, Kind: KindItem}, {TypeId: bp, Kind: KindBlueprintRuns}}},
	}
	stock := map[PlaceType]int64{
		{athanor, tritanium}: 100, {station, tritanium}: 500, {raitaru, tritanium}: 100, {elsewhere, tritanium}: 9999,
	}
	runs := map[PlaceType]BlueprintRuns{
		{athanor, bp}: {Runs: 10}, {raitaru, bp}: {Runs: 5, BPO: true},
	}

	if got := PlaceIDs(list, inSystem); !slices.Equal(got, []int64{station, athanor, raitaru}) {
		t.Errorf("PlaceIDs = %v", got)
	}

	c := Count(list, inSystem, stock, runs, nil)
	if c.Units["1-34"] != 100 || c.Runs["1-1000"] != (BlueprintRuns{Runs: 10}) {
		t.Errorf("structure stockpile: units %d, runs %+v", c.Units["1-34"], c.Runs["1-1000"])
	}
	if _, ok := c.Places["1-34"]; ok {
		t.Error("a structure stockpile shouldn't have a breakdown")
	}
	if c.Units["2-34"] != 700 {
		t.Errorf("system units = %d, want 700", c.Units["2-34"])
	}
	if c.Runs["2-1000"] != (BlueprintRuns{Runs: 15, BPO: true}) {
		t.Errorf("system runs = %+v", c.Runs["2-1000"])
	}
	want := []PlaceCount{
		{PlaceID: station, Name: "Jita IV - Moon 4", Units: 500},
		{PlaceID: athanor, Name: "Athanor", Units: 100},
		{PlaceID: raitaru, Name: "Unknown structure", Units: 100},
	}
	if got := c.Places["2-34"]; !slices.Equal(got, want) {
		t.Errorf("units breakdown = %+v,\n want %+v", got, want)
	}
	wantRuns := []PlaceCount{
		{PlaceID: raitaru, Name: "Unknown structure", Runs: BlueprintRuns{Runs: 5, BPO: true}},
		{PlaceID: athanor, Name: "Athanor", Runs: BlueprintRuns{Runs: 10}},
	}
	if got := c.Places["2-1000"]; !slices.Equal(got, wantRuns) {
		t.Errorf("runs breakdown = %+v,\n want %+v", got, wantRuns)
	}
}

func TestCountEmptySystem(t *testing.T) {
	list := []Stockpile{{StockpileId: 3, SystemWide: true, System: places.System{ID: 30000001},
		Items: []Item{{TypeId: 34, Kind: KindItem}}}}
	c := Count(list, nil, nil, nil, nil)
	if c.Units["3-34"] != 0 || c.Places["3-34"] == nil || len(c.Places["3-34"]) != 0 {
		t.Errorf("got units %d, places %#v", c.Units["3-34"], c.Places["3-34"])
	}
}
