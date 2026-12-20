package sde

import (
	"math"
	"strings"
	"testing"
)

func TestParseBlueprintsInvention(t *testing.T) {
	got, err := ParseBlueprints(strings.NewReader(
		`{"_key": 683, "activities": {"invention": {"materials": [{"quantity": 2, "typeID": 20416}], "products": [{"probability": 0.3, "quantity": 1, "typeID": 39581}], "skills": [{"level": 1, "typeID": 11442}]}, "manufacturing": {"materials": [{"quantity": 24000, "typeID": 34}], "products": [{"quantity": 1, "typeID": 582}]}}}` + "\n" +
			`{"_key": 30752, "activities": {"invention": {"materials": [{"quantity": 3, "typeID": 20172}], "products": [{"probability": 0.26, "quantity": 20, "typeID": 29989}]}}}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	inv := got[683].Invention
	if inv == nil || inv.Materials[20416] != 2 || len(inv.Skills) != 1 ||
		inv.Products[0] != (InventionProduct{BlueprintID: 39581, Runs: 1, Probability: 0.3}) {
		t.Errorf("683 = %+v", got[683])
	}
	if relic, ok := got[30752]; !ok || relic.Invention == nil || relic.Manufacturing != nil {
		t.Errorf("a relic, with only invention, should be kept: %+v", relic)
	}
	sources := inventionSources(got, func(int64) bool { return true })
	if s := sources[29989]; len(s) != 1 || !s[0].Relic || s[0].Runs != 20 {
		t.Errorf("sources of 29989 = %+v", s)
	}
	if s := sources[39581]; len(s) != 1 || s[0].Relic || s[0].BlueprintID != 683 {
		t.Errorf("sources of 39581 = %+v", s)
	}
}

func TestParseIndustryModifiersAndFilters(t *testing.T) {
	mods, err := ParseIndustryModifiers(strings.NewReader(
		`{"_key": 43867, "manufacturing": {"material": [{"dogmaAttributeID": 2557, "filterID": 14}]}}` + "\n"))
	if err != nil || len(mods[43867]) != 1 ||
		mods[43867][0] != (IndustryModifier{Activity: "manufacturing", Kind: "material", AttributeID: 2557, FilterID: 14}) {
		t.Errorf("mods = %+v, %v", mods, err)
	}
	filters, err := ParseTargetFilters(strings.NewReader(
		`{"_key": 2, "categoryIDs": [7], "groupIDs": [12], "name": "Equipment"}` + "\n"))
	if err != nil || !filters[2].Categories[7] || !filters[2].Groups[12] || filters[2].Name != "Equipment" {
		t.Errorf("filters = %+v, %v", filters, err)
	}
}

func TestBonuses(t *testing.T) {
	ind := industryData{
		dogma: map[int64]map[int64]float64{
			35827: {attrStructureMaterial: 0.99, attrStructureCost: 0.95},
			43867: {attrRigMaterial: -2.0, attrHighSec: 1, attrLowSec: 1.9, attrNullSec: 2.1},
			45640: {attrRigMaterial: -2.0, attrThukkerMaterial: -3.7, attrHighSec: 0.1, attrLowSec: 1.9, attrNullSec: 0.1},
			46486: {attrReactorMaterial: -2.0, attrNoHighSec: 1, attrLowSec: 1, attrNullSec: 1.1},
		},
		modifiers: map[int64][]IndustryModifier{
			35827: {{"manufacturing", "material", attrStructureMaterial, 0}, {"invention", "cost", attrStructureCost, 0}},
			43867: {{"manufacturing", "material", 2557, 14}},
			45640: {{"manufacturing", "material", 2557, 14}, {"manufacturing", "material", 2658, 15}},
			46486: {{"reaction", "material", 2718, 18}},
		},
		filters: map[int64]TargetFilter{14: {Name: "Components"}, 15: {Name: "Advanced Capital Components"},
			18: {Name: "Composite Reactions"}},
	}
	got := map[string]float64{}
	for _, b := range ind.bonuses(nil, nil, 35827, []int64{43867, 45640, 46486}, LowSec) {
		key := b.Activity + "/" + b.Kind
		if b.Filter != nil {
			key += "/" + b.Filter.Name
		}
		got[key+"/"+string(rune('0'+b.SourceID%10))] = b.Multiplier
	}
	want := map[string]float64{
		"manufacturing/material/7":                             0.99,
		"invention/cost/7":                                     0.95,
		"manufacturing/material/Components/7":                  1 - 0.02*1.9,  // 43867
		"manufacturing/material/Components/0":                  1 - 0.02*1.9,  // 45640
		"manufacturing/material/Advanced Capital Components/0": 1 - 0.037*1.9, // Thukker
		"reaction/material/Composite Reactions/6":              0.98,
	}
	for k, v := range want {
		if math.Abs(got[k]-v) > 1e-9 {
			t.Errorf("%s = %v, want %v (all: %v)", k, got[k], v, got)
		}
	}
	// reactor rigs do nothing in high-sec
	for _, b := range ind.bonuses(nil, nil, 0, []int64{46486}, HighSec) {
		t.Errorf("high-sec reactor bonus %+v", b)
	}
}

func TestSecurityBand(t *testing.T) {
	cases := []struct {
		sec    float64
		region int64
		want   string
	}{
		{0.946, 10000002, HighSec}, {0.45, 1, HighSec}, {0.449, 1, LowSec}, {0.01, 1, LowSec},
		{0, 1, NullSec}, {-0.4, 1, NullSec}, {-0.99, 11000001, NullSec},
	}
	for _, c := range cases {
		if got := SecurityBand(c.sec, c.region); got != c.want {
			t.Errorf("SecurityBand(%v, %d) = %s, want %s", c.sec, c.region, got, c.want)
		}
	}
}
