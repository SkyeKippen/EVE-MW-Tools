package stockpile

import (
	"reflect"
	"testing"
)

func TestInProduction(t *testing.T) {
	const (
		dysporite          = 16659
		unrefinedDysporite = 57452
		cadmium            = 16643
		fuelBlock          = 4247
	)
	reprocess := map[int64]map[int64]int64{
		unrefinedDysporite: {dysporite: 1, cadmium: 3},
	}
	jobs := []JobOutput{
		{ProductTypeID: unrefinedDysporite, Units: 5},
		{ProductTypeID: unrefinedDysporite, Units: 2},
		{ProductTypeID: dysporite, Units: 200},
		{ProductTypeID: fuelBlock, Units: 40},
		{ProductTypeID: fuelBlock, Units: 0}, // nothing known, left out
	}
	got := InProduction(jobs, reprocess, 0.5)

	// 7 units pooled: 3.5 -> 3 dysporite, 10.5 -> 10 cadmium; the unrefined
	// product itself isn't counted.
	wantUnits := map[int64]int64{dysporite: 203, cadmium: 10, fuelBlock: 40}
	if !reflect.DeepEqual(got.Units, wantUnits) {
		t.Errorf("units = %v, want %v", got.Units, wantUnits)
	}
	wantSources := map[int64][]ProductionSource{
		dysporite: {
			{ProductTypeID: unrefinedDysporite, Jobs: 2, Units: 3},
			{ProductTypeID: dysporite, Jobs: 1, Units: 200},
		},
		cadmium:   {{ProductTypeID: unrefinedDysporite, Jobs: 2, Units: 10}},
		fuelBlock: {{ProductTypeID: fuelBlock, Jobs: 1, Units: 40}},
	}
	if !reflect.DeepEqual(got.Sources, wantSources) {
		t.Errorf("sources = %v, want %v", got.Sources, wantSources)
	}
}

func TestInProductionTiesByUnits(t *testing.T) {
	reprocess := map[int64]map[int64]int64{10: {1: 2}}
	got := InProduction([]JobOutput{{ProductTypeID: 10, Units: 1}, {ProductTypeID: 1, Units: 50}}, reprocess, 0.5)
	want := []ProductionSource{{ProductTypeID: 1, Jobs: 1, Units: 50}, {ProductTypeID: 10, Jobs: 1, Units: 1}}
	if !reflect.DeepEqual(got.Sources[1], want) {
		t.Errorf("sources = %v, want %v", got.Sources[1], want)
	}
}
