package blueprints

import (
	"reflect"
	"testing"
)

func TestSavedCount(t *testing.T) {
	for _, tc := range []struct {
		quantity, want int64
		copy           bool
	}{{-1, 1, false}, {-2, 1, true}, {5, 5, false}} {
		s := Saved{Quantity: tc.quantity}
		if s.Count() != tc.want || s.IsCopy() != tc.copy {
			t.Errorf("Saved{Quantity: %d}: Count %d IsCopy %v", tc.quantity, s.Count(), s.IsCopy())
		}
	}
}

func TestGroup(t *testing.T) {
	bpc := Row{TypeID: 1, TypeName: "Rifter Blueprint", IsCopy: true, Runs: 10, MaterialEfficiency: 10, TimeEfficiency: 20,
		OwnerName: "Skye", Location: "Jita", Container: "Skye's hangar", Quantity: 1}
	bpo := Row{TypeID: 1, TypeName: "Rifter Blueprint", IsOriginal: true, Runs: -1, MaterialEfficiency: 10, TimeEfficiency: 20,
		OwnerName: "Skye", Location: "Jita", Container: "Skye's hangar", Quantity: 1}
	elsewhere := bpc
	elsewhere.Container = "BPCs in Skye's hangar"
	formula := Row{TypeID: 2, TypeName: "Caesarium Cadmide Reaction Formula", IsCopy: true, IsOriginal: true, Runs: 1,
		OwnerName: "Skye", Location: "Jita", Container: "Skye's hangar", Quantity: 1}
	stack := bpo
	stack.Quantity = 3

	got := Group([]Row{bpc, formula, bpo, bpc, elsewhere, stack, bpc})

	wantBPO := bpo
	wantBPO.Quantity = 4
	wantBPC := bpc
	wantBPC.Quantity, wantBPC.TotalRuns = 3, 30
	wantElsewhere := elsewhere
	wantElsewhere.TotalRuns = 10
	want := []Row{formula, wantElsewhere, wantBPO, wantBPC}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Group:\n got %+v\nwant %+v", got, want)
	}
}
