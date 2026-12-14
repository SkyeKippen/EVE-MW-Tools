package stockpile

import "testing"

// fakeRecipes: 100 (Tech I component, 1 per run) takes 34 x 100 and 200 x 3;
// 200 (reaction, 200 per run) takes 300 x 100; 400 (Tech II) takes 34 x 10;
// 500 (faction) takes 34 x 10; blueprint 101 makes 100.
type fakeRecipes struct{}

var fakeByProduct = map[int64]Recipe{
	100: {Units: 1, Materials: map[int64]int64{34: 100, 200: 3}, MetaGroupID: 1},
	200: {Reaction: true, Units: 200, Materials: map[int64]int64{300: 100}},
	400: {Units: 1, Materials: map[int64]int64{34: 10}, MetaGroupID: 2},
	500: {Units: 1, Materials: map[int64]int64{34: 10}, MetaGroupID: 4},
}

func (fakeRecipes) ForProduct(id int64) (Recipe, bool) { r, ok := fakeByProduct[id]; return r, ok }
func (fakeRecipes) ForBlueprint(id int64) (Recipe, bool) {
	if id == 101 {
		return fakeByProduct[100], true
	}
	return Recipe{}, false
}
func (fakeRecipes) Name(id int64) string {
	return map[int64]string{34: "Tritanium", 200: "Carbide", 300: "Goo"}[id]
}

func TestJobMaterials(t *testing.T) {
	cases := []struct {
		base, runs, me int64
		structure, rig float64
		want           int64
	}{
		{100, 10, 10, 0, 0, 900},
		{100, 10, 0, 0, 0, 1000},
		{1, 10, 10, 1, 0, 10},             // never less than one per run
		{3, 1, 10, 0, 0, 3},               // 2.7 rounds up
		{100, 10, 10, 0, 5.04, 855},       // 854.64 up
		{100, 10, 10, 1, 5.04, 847},       // 846.09 up
		{1600000, 1, 10, 1, 4.2, 1365725}, // 1365724.8 up
	}
	for _, c := range cases {
		if got := JobMaterials(c.base, c.runs, c.me, c.structure, c.rig); got != c.want {
			t.Errorf("JobMaterials(%d, %d, %d, %v, %v) = %d, want %d", c.base, c.runs, c.me, c.structure, c.rig, got, c.want)
		}
	}
}

func TestNeeds(t *testing.T) {
	g := DefaultGeneration()
	items := []Item{
		{TypeId: 100, Kind: KindItem, Quantity: 10},
		{TypeId: 400, Kind: KindItem, Quantity: 10},
		{TypeId: 500, Kind: KindItem, Quantity: 10},
		{TypeId: 34, Kind: KindItem, Quantity: 5000}, // nothing makes it
		{TypeId: 101, Kind: KindBlueprintRuns, Quantity: 2},
	}
	got := Needs(items, g, fakeRecipes{})
	// with the 1% engineering complex bonus: 100: 10 runs at ME 10 -> 891 Tritanium, 27 Carbide
	// 400: ME 2 -> 98; 500: ME 0 -> 99; blueprint runs: 2 runs -> 179 and 6
	if got[34] != 891+98+99+179 || got[200] != 27+6 || len(got) != 2 {
		t.Errorf("Needs = %v", got)
	}

	g.Percent = 50
	got = Needs([]Item{{TypeId: 200, Kind: KindItem, Quantity: 1000}}, g, fakeRecipes{})
	// 500 wanted -> 3 runs of 200, reaction so no ME -> 300 runs x 100
	if got[300] != 300 {
		t.Errorf("Needs at 50%% = %v", got)
	}

	g = DefaultGeneration()
	g.Rig = "t2_ns"
	got = Needs([]Item{{TypeId: 200, Kind: KindItem, Quantity: 200}}, g, fakeRecipes{})
	if got[300] != 98 { // 100 less 2.64% = 97.36 -> 98
		t.Errorf("Needs with reaction rig = %v", got)
	}
}

func TestGenerate(t *testing.T) {
	g := DefaultGeneration()
	g.SourceID = 1
	g2 := DefaultGeneration()
	g2.SourceID = 2
	loop := DefaultGeneration()
	loop.SourceID = 4
	list := []Stockpile{
		{StockpileId: 3, Name: "Tier 2", Generation: &g2},
		{StockpileId: 1, Name: "Components", Items: []Item{{TypeId: 100, Kind: KindItem, Quantity: 10}}},
		{StockpileId: 2, Name: "Tier 1", Generation: &g, Items: []Item{
			{StockpileItemId: 7, TypeId: 34, Name: "Tritanium", Kind: KindItem, Quantity: 1000}, // override
			{StockpileItemId: 8, TypeId: 999, Name: "Extra", Kind: KindItem, Quantity: 5},
		}},
		{StockpileId: 4, Name: "Loop", Generation: &loop},
	}
	Generate(list, fakeRecipes{})
	tier1 := list[2]
	if tier1.Generation.SourceName != "Components" || len(tier1.Items) != 3 {
		t.Fatalf("tier 1 = %+v", tier1)
	}
	carbide, extra, trit := tier1.Items[0], tier1.Items[1], tier1.Items[2]
	if carbide.Name != "Carbide" || carbide.Quantity != 27 || !carbide.Generated || carbide.Overridden() {
		t.Errorf("carbide = %+v", carbide)
	}
	if extra.Generated || extra.Quantity != 5 {
		t.Errorf("extra = %+v", extra)
	}
	if trit.Quantity != 1000 || trit.AutoQuantity != 891 || !trit.Overridden() {
		t.Errorf("tritanium = %+v", trit)
	}
	// tier 2 builds tier 1's items as they are, overrides included: 27
	// Carbide -> 1 run of the reaction -> 100 Goo
	tier2 := list[0]
	if len(tier2.Items) != 1 || tier2.Items[0].TypeId != 300 || tier2.Items[0].Quantity != 100 {
		t.Errorf("tier 2 = %+v", tier2.Items)
	}
	if len(list[3].Items) != 0 {
		t.Errorf("loop = %+v", list[3].Items)
	}

	unloaded := []Stockpile{{StockpileId: 1, Name: "A"}, {StockpileId: 2, Generation: &Generation{SourceID: 1}}}
	Generate(unloaded, nil)
	if !unloaded[1].Generation.Unavailable {
		t.Error("not marked unavailable")
	}
}

func TestLoopsBackAndCascade(t *testing.T) {
	list := []Stockpile{
		{StockpileId: 1},
		{StockpileId: 2, Generation: &Generation{SourceID: 1}},
		{StockpileId: 3, Generation: &Generation{SourceID: 2}},
	}
	if !LoopsBack(list, 1, 3) || !LoopsBack(list, 2, 2) || LoopsBack(list, 3, 1) {
		t.Error("LoopsBack wrong")
	}
	tiers := CascadeTiers([]Item{{TypeId: 100, Kind: KindItem, Quantity: 10}}, DefaultGeneration(), fakeRecipes{})
	if tiers != 2 { // Tritanium + Carbide, then Goo
		t.Errorf("tiers = %d", tiers)
	}
}
