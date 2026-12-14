package sde

import (
	"strings"
	"testing"
)

func TestParseTypeMaterials(t *testing.T) {
	got, err := ParseTypeMaterials(strings.NewReader(
		`{"_key":1230,"materials":[{"materialTypeID":34,"quantity":400}]}` + "\n" +
			`{"_key":18,"materials":[{"materialTypeID":34,"quantity":175},{"materialTypeID":35,"quantity":70}]}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1230][0] != (Material{34, 400}) || got[18][1] != (Material{35, 70}) {
		t.Errorf("got %v", got)
	}
}

func TestParseTypes(t *testing.T) {
	got, err := ParseTypes(strings.NewReader(
		`{"_key":1230,"groupID":462,"marketGroupID":518,"name":{"en":"Veldspar"},"volume":0.1,"portionSize":100}` + "\n" +
			`{"_key":28432,"groupID":1,"volume":0.001}` + "\n" + `{"_key":5,"groupID":2}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || *got[1230].Volume != 0.1 || got[1230].GroupID != 462 || got[5].Volume != nil ||
		got[1230].Name != "Veldspar" || got[1230].PortionSize != 100 || got[1230].MarketGroupID != 518 ||
		got[5].MarketGroupID != 0 {
		t.Errorf("got %v", got)
	}
}

func TestParseGroupsAndCategories(t *testing.T) {
	groups, err := ParseGroups(strings.NewReader(`{"_key":1136,"categoryID":4,"name":{"de":"Treibstoffblock","en":"Fuel Block"},"published":true}` + "\n"))
	if err != nil || groups[1136] != (Group{Name: "Fuel Block", CategoryID: 4}) {
		t.Errorf("groups = %v, %v", groups, err)
	}
	categories, err := ParseCategories(strings.NewReader(`{"_key":4,"name":{"en":"Material"}}` + "\n"))
	if err != nil || categories[4] != "Material" {
		t.Errorf("categories = %v, %v", categories, err)
	}
}

func TestParseBlueprints(t *testing.T) {
	got, err := ParseBlueprints(strings.NewReader(
		`{"_key":1201,"activities":{"copying":{"time":480},"manufacturing":{"materials":[{"quantity":10,"typeID":34}],"products":[{"quantity":1,"typeID":1200}],"time":600}}}` + "\n" +
			`{"_key":11284,"activities":{"manufacturing":{"products":[{"quantity":100,"typeID":2629}]}}}` + "\n" +
			`{"_key":46166,"activities":{"reaction":{"materials":[{"quantity":5,"typeID":4312},{"quantity":100,"typeID":16643}],"products":[{"quantity":200,"typeID":16670}]}}}` + "\n" +
			`{"_key":99,"activities":{"research_time":{"time":5}}}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1201].Manufacturing[1200] != 1 || got[11284].Manufacturing[2629] != 100 ||
		got[46166].Reaction[16670] != 200 || got[46166].Manufacturing != nil ||
		got[46166].ReactionInputs[4312] != 5 || got[46166].ReactionInputs[16643] != 100 || got[1201].ReactionInputs != nil {
		t.Errorf("got %v", got)
	}
}

func TestParseBlueprintsManufacturingInputs(t *testing.T) {
	got, err := ParseBlueprints(strings.NewReader(
		`{"_key":1201,"activities":{"manufacturing":{"materials":[{"quantity":10,"typeID":34},{"quantity":3,"typeID":35}],"products":[{"quantity":1,"typeID":1200}]}}}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got[1201].ManufacturingInputs[34] != 10 || got[1201].ManufacturingInputs[35] != 3 {
		t.Errorf("got %v", got)
	}
}

func TestParseTypesMetaGroup(t *testing.T) {
	got, err := ParseTypes(strings.NewReader(`{"_key":12034,"groupID":25,"metaGroupID":2,"name":{"en":"Hound"}}` + "\n"))
	if err != nil || got[12034].MetaGroupID != 2 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestMakersAndRecipes(t *testing.T) {
	blueprints := map[int64]Blueprint{
		10: {Manufacturing: map[int64]int64{1: 1}, ManufacturingInputs: map[int64]int64{34: 100}},
		5:  {Manufacturing: map[int64]int64{1: 1}, ManufacturingInputs: map[int64]int64{34: 999}}, // unpublished
		20: {Reaction: map[int64]int64{2: 200}, ReactionInputs: map[int64]int64{3: 100, 4: 5}},
		21: {Reaction: map[int64]int64{1: 1}, ReactionInputs: map[int64]int64{3: 1}}, // reaction loses to manufacturing
	}
	makers := Makers(blueprints, func(id int64) bool { return id != 5 })
	if makers[1] != 10 || makers[2] != 20 {
		t.Fatalf("makers = %v", makers)
	}
	data := sdeData{blueprints: blueprints, makers: makers, metaGroups: map[int64]int64{1: 2}}
	r, ok := data.recipeOf(makers[1])
	if !ok || r.Reaction || r.Units != 1 || r.Materials[34] != 100 || r.MetaGroupID != 2 || r.Product != 1 {
		t.Errorf("recipe 1 = %+v", r)
	}
	r, ok = data.recipeOf(makers[2])
	if !ok || !r.Reaction || r.Units != 200 || r.Materials[4] != 5 {
		t.Errorf("recipe 2 = %+v", r)
	}
	if _, ok := data.recipeOf(99); ok {
		t.Error("recipe of unknown blueprint")
	}
}
