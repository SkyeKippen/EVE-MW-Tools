package stockpile

import (
	"reflect"
	"testing"
)

const (
	testPlace = 60003760
	skye      = 7
	corp      = 98000001
	canType   = 17366 // Station Container
	shipType  = 587   // Rifter
)

func isCan(typeID int64) bool { return typeID == canType }

var testNames = Names{
	Owners: map[int64]Owner{
		skye: {ID: skye, Name: "Skye"},
		corp: {ID: corp, Name: "Meadow Works", Corporation: true, Divisions: []string{"", "", "Fuel", "", "", "", ""}},
	},
	Assets:   map[int64]string{100: "Fuel Can", 200: "Ammo"},
	TypeName: func(int64) string { return "Station Container" },
}

// Skye's hangar has a named can with fuel and a nested unnamed can with
// more fuel, a ship with fuel in its cargo, and fuel lying loose. The
// corporation's office has a can in division 3 and fuel loose in division 2.
var testAssets = []Asset{
	{OwnerID: skye, ItemID: 100, TypeID: canType, Quantity: 1, LocationID: testPlace, Flag: "Hangar", Singleton: true},
	{OwnerID: skye, ItemID: 101, TypeID: 4051, Quantity: 500, LocationID: 100, Flag: "Unlocked"},
	{OwnerID: skye, ItemID: 102, TypeID: canType, Quantity: 1, LocationID: 100, Flag: "Unlocked", Singleton: true},
	{OwnerID: skye, ItemID: 103, TypeID: 4051, Quantity: 20, LocationID: 102, Flag: "Unlocked"},
	{OwnerID: skye, ItemID: 104, TypeID: 690, Quantity: 1, LocationID: 102, Flag: "Unlocked", Singleton: true},
	{OwnerID: skye, ItemID: 110, TypeID: shipType, Quantity: 1, LocationID: testPlace, Flag: "Hangar", Singleton: true},
	{OwnerID: skye, ItemID: 111, TypeID: 4051, Quantity: 7, LocationID: 110, Flag: "Cargo"},
	{OwnerID: skye, ItemID: 112, TypeID: canType, Quantity: 1, LocationID: 110, Flag: "Cargo", Singleton: true},
	{OwnerID: skye, ItemID: 113, TypeID: 4051, Quantity: 3, LocationID: testPlace, Flag: "Hangar"},
	{OwnerID: corp, ItemID: 300, TypeID: 27, Quantity: 1, LocationID: testPlace, Flag: "OfficeFolder", Singleton: true},
	{OwnerID: corp, ItemID: 200, TypeID: canType, Quantity: 1, LocationID: 300, Flag: "CorpSAG3", Singleton: true},
	{OwnerID: corp, ItemID: 201, TypeID: 4051, Quantity: 9000, LocationID: 200, Flag: "Unlocked"},
	{OwnerID: corp, ItemID: 202, TypeID: 4051, Quantity: 40, LocationID: 300, Flag: "CorpSAG2"},
}

func TestContainerValue(t *testing.T) {
	for _, c := range []Container{
		{Kind: ContainerCan, OwnerID: skye, ItemID: 100},
		{Kind: ContainerDivision, OwnerID: corp, Division: 3},
		{Kind: ContainerHangar, OwnerID: skye},
	} {
		if got, ok := ParseContainer(c.Value()); !ok || got != c {
			t.Errorf("ParseContainer(%q) = %v, %v", c.Value(), got, ok)
		}
	}
	for _, bad := range []string{"", "can:7", "division:1:8", "hangar:x", "box:1", "hangar:-1"} {
		if _, ok := ParseContainer(bad); ok {
			t.Errorf("ParseContainer(%q) accepted", bad)
		}
	}
}

func TestChoices(t *testing.T) {
	owners := map[int64]Owner{skye: testNames.Owners[skye], corp: testNames.Owners[corp]}
	got := Choices(testPlace, owners, testAssets, testNames, isCan)
	var labels []string
	for _, c := range got {
		labels = append(labels, c.Group+": "+c.Label)
	}
	want := []string{
		"Personal Hangars: Skye's hangar",
		"Corporation Divisions: Meadow Works: Division 1",
		"Corporation Divisions: Meadow Works: Division 2",
		"Corporation Divisions: Meadow Works: Fuel (Division 3)",
		"Corporation Divisions: Meadow Works: Division 4",
		"Corporation Divisions: Meadow Works: Division 5",
		"Corporation Divisions: Meadow Works: Division 6",
		"Corporation Divisions: Meadow Works: Division 7",
		"Containers: Ammo in Meadow Works: Fuel (Division 3)",
		"Containers: Fuel Can in Skye's hangar",
		"Containers: Station Container in Fuel Can in Skye's hangar",
	}
	if !reflect.DeepEqual(labels, want) {
		t.Errorf("choices\n got %q\nwant %q", labels, want)
	}
	// the can in the ship's cargo isn't offered
	for _, c := range got {
		if c.Value == "can:7:112" {
			t.Errorf("offered a can in a ship")
		}
	}
	if got := Choices(testPlace, map[int64]Owner{}, testAssets, testNames, isCan); len(got) != 0 {
		t.Errorf("offered other people's containers: %v", got)
	}
}

func TestInContainer(t *testing.T) {
	blueprints := []Blueprint{
		{OwnerID: skye, ItemID: 104, TypeID: 690, LocationID: 102, Quantity: -2, Runs: 10},
		// not among the assets, as when the two were saved at different times
		{OwnerID: skye, ItemID: 105, TypeID: 690, LocationID: 100, Quantity: -1, Runs: -1},
	}
	tests := []struct {
		c     Container
		fuel  int64
		runs  int64
		found bool
		label string
	}{
		{Container{Kind: ContainerCan, OwnerID: skye, ItemID: 100}, 520, 10, true, "Fuel Can in Skye's hangar"},
		{Container{Kind: ContainerCan, OwnerID: skye, ItemID: 102}, 20, 10, true, "Station Container in Fuel Can in Skye's hangar"},
		// loose, plus the cans in it; not the ship's cargo
		{Container{Kind: ContainerHangar, OwnerID: skye}, 523, 10, true, "Skye's hangar"},
		{Container{Kind: ContainerDivision, OwnerID: corp, Division: 3}, 9000, 0, true, "Meadow Works: Fuel (Division 3)"},
		{Container{Kind: ContainerDivision, OwnerID: corp, Division: 2}, 40, 0, true, "Meadow Works: Division 2"},
		// gone, in a ship, or someone else's
		{Container{Kind: ContainerCan, OwnerID: skye, ItemID: 999}, 0, 0, false, ""},
		{Container{Kind: ContainerCan, OwnerID: skye, ItemID: 112}, 0, 0, false, ""},
		{Container{Kind: ContainerCan, OwnerID: corp, ItemID: 100}, 0, 0, false, ""},
		{Container{Kind: ContainerDivision, OwnerID: skye, Division: 1}, 0, 0, false, ""},
	}
	for _, tt := range tests {
		got := InContainer(tt.c, testPlace, testAssets, blueprints, testNames, isCan)
		wantBPO := tt.c.Value() == "can:7:100" || tt.c.Value() == "hangar:7"
		if got.Runs[690].BPO != wantBPO {
			t.Errorf("%s: BPO %v", tt.c.Value(), got.Runs[690].BPO)
		}
		if got.Found != tt.found || got.Units[4051] != tt.fuel || got.Runs[690].Runs != tt.runs || got.Label != tt.label {
			t.Errorf("%s: found %v, label %q, fuel %d, runs %d", tt.c.Value(), got.Found, got.Label, got.Units[4051], got.Runs[690].Runs)
		}
	}
}

func TestCountContainers(t *testing.T) {
	list := []Stockpile{
		{StockpileId: 1, Container: &Container{Kind: ContainerHangar, OwnerID: skye},
			Items: []Item{{TypeId: 4051, Kind: KindItem}, {TypeId: 690, Kind: KindBlueprintRuns}}},
		{StockpileId: 2, Container: &Container{Kind: ContainerCan, OwnerID: skye, ItemID: 999},
			Items: []Item{{TypeId: 4051, Kind: KindItem}}},
	}
	in := map[int64]ContainerStock{
		1: {Found: true, Units: map[int64]int64{4051: 523}, Runs: map[int64]BlueprintRuns{690: {Runs: 10}}},
		2: {},
	}
	c := Count(list, nil, nil, nil, in)
	if c.Units["1-4051"] != 523 || c.Runs["1-690"].Runs != 10 || c.Units["2-4051"] != 0 ||
		!reflect.DeepEqual(c.MissingContainers, []int64{2}) {
		t.Errorf("counts %v %v missing %v", c.Units, c.Runs, c.MissingContainers)
	}
	if ids := PlaceIDs(list, nil); len(ids) != 0 {
		t.Errorf("container stockpiles counted at their place too: %v", ids)
	}
}

func TestWhereLabel(t *testing.T) {
	w := NewWhere(testPlace, testAssets, testNames, isCan)
	for _, tc := range []struct {
		item Asset
		want string
	}{
		{Asset{OwnerID: skye, ItemID: 900, LocationID: testPlace, Flag: "Hangar"}, "Skye's hangar"},
		{Asset{OwnerID: skye, ItemID: 901, LocationID: 102, Flag: "Unlocked"}, "Station Container in Fuel Can in Skye's hangar"},
		{Asset{OwnerID: corp, ItemID: 902, LocationID: 300, Flag: "CorpSAG3"}, "Meadow Works: Fuel (Division 3)"},
		{Asset{OwnerID: corp, ItemID: 903, LocationID: 200, Flag: "Unlocked"}, "Ammo in Meadow Works: Fuel (Division 3)"},
		{Asset{OwnerID: skye, ItemID: 904, LocationID: 110, Flag: "Cargo"}, ""},
		{Asset{OwnerID: skye, ItemID: 905, LocationID: testPlace, Flag: "Deliveries"}, ""},
	} {
		if got := w.Label(tc.item); got != tc.want {
			t.Errorf("Label(item %d) = %q, want %q", tc.item.ItemID, got, tc.want)
		}
	}
}
