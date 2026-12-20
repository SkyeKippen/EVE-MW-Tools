package industry

import (
	"math"
	"testing"
)

type fakeCatalog struct {
	blueprints map[int64]Recipe
	invented   map[int64][]InventionSource
	decryptors map[int64]Decryptor
	volumes    map[int64]float64
	groups     map[int64]int64
}

func (c fakeCatalog) Blueprint(id int64) (Recipe, bool) { r, ok := c.blueprints[id]; return r, ok }
func (c fakeCatalog) Maker(product int64) (Recipe, bool) {
	for _, r := range c.blueprints {
		if r.Product == product {
			return r, true
		}
	}
	return Recipe{}, false
}
func (c fakeCatalog) InventedFrom(id int64) []InventionSource { return c.invented[id] }
func (c fakeCatalog) Decryptor(id int64) (Decryptor, bool)    { d, ok := c.decryptors[id]; return d, ok }
func (c fakeCatalog) Name(id int64) string                    { return string(rune('A' + id%26)) }
func (c fakeCatalog) Volume(id int64) float64                 { return c.volumes[id] }
func (c fakeCatalog) Group(id int64) (int64, int64)           { return c.groups[id], 0 }
func (c fakeCatalog) GroupName(id int64) string               { return "group" }

// Items: 1 the ship (bp 101), 2 a component (bp 102, 5 per run), 3 a
// reaction product (formula 103, 200 per run), 10-12 raw materials.
func chain() fakeCatalog {
	return fakeCatalog{
		blueprints: map[int64]Recipe{
			101: {BlueprintID: 101, Product: 1, Units: 1, Materials: map[int64]int64{2: 12, 10: 1000}},
			102: {BlueprintID: 102, Product: 2, Units: 5, Materials: map[int64]int64{3: 30, 11: 7}},
			103: {BlueprintID: 103, Product: 3, Units: 200, Reaction: true, Materials: map[int64]int64{12: 100}},
		},
		volumes: map[int64]float64{1: 2500, 10: 0.01, 11: 1, 12: 0.05},
		groups:  map[int64]int64{1: 26, 2: 334, 3: 428},
	}
}

func prices() Prices {
	return Prices{
		Sell:     map[int64]float64{1: 50_000_000, 2: 300_000, 3: 1000, 10: 6, 11: 900, 12: 50},
		Buy:      map[int64]float64{10: 5, 11: 800, 12: 40},
		Adjusted: map[int64]float64{2: 250_000, 3: 900, 10: 5, 11: 850, 12: 45},
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6*max(1, math.Abs(b)) }

func TestJobMaterials(t *testing.T) {
	cases := []struct {
		base, runs, me int64
		mult           float64
		want           int64
	}{
		{100, 10, 10, 1, 900},
		{100, 10, 10, 0.99 * 0.958, 854},  // 853.578 -> 854
		{1, 10, 10, 1, 10},                // never less than one a run
		{3, 1, 10, 1, 3},                  // 2.7 -> 3
		{100, 1, 0, 0.97 * 0.958, 93},     // 92.926 -> 93
		{1000, 3, 2, 0.99 * 0.9496, 2764}, // 2763.9 -> 2764
	}
	for _, c := range cases {
		if got := JobMaterials(c.base, c.runs, c.me, c.mult); got != c.want {
			t.Errorf("JobMaterials(%d, %d, %d, %v) = %d, want %d", c.base, c.runs, c.me, c.mult, got, c.want)
		}
	}
}

func TestCalculateChain(t *testing.T) {
	sotiyo := &Facility{LocationID: 1, Name: "Sotiyo", TaxPercent: 1,
		CostIndex: map[string]float64{Manufacturing: 0.05, Reaction: 0.02},
		Bonuses: []Bonus{
			{Activity: Manufacturing, Kind: "material", Multiplier: 0.99},
			{Activity: Manufacturing, Kind: "cost", Multiplier: 0.95},
			{Activity: Manufacturing, Kind: "material", Multiplier: 0.958,
				Applies: func(g, c int64) bool { return g == 334 }},
		}}
	athanor := &Facility{LocationID: 2, Name: "Athanor", TaxPercent: 1,
		CostIndex: map[string]float64{Reaction: 0.02},
		Bonuses:   []Bonus{{Activity: Reaction, Kind: "material", Multiplier: 0.976}}}
	facilities := func(key string) *Facility {
		if key == "reaction:428" {
			return athanor
		}
		return sotiyo
	}
	plan := Plan{BlueprintID: 101, Runs: 3, BuildLevels: -1, AtSell: map[int64]bool{11: true}}
	settings := Settings{HaulingRate: 700, ExportRate: 1000, SalesTax: 3.6, BrokerFee: 1.5}
	res, err := Calculate(plan, settings, chain(), facilities, prices())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Steps) != 3 || res.Steps[0].TypeID != 1 || res.Steps[1].TypeID != 2 || res.Steps[2].TypeID != 3 {
		t.Fatalf("steps = %+v", res.Steps)
	}
	ship, comp, react := res.Steps[0], res.Steps[1], res.Steps[2]
	// ship: ME 10, 0.99 only (the rig is for components): 12*3*0.9*0.99 = 32.076 -> 33
	for _, in := range ship.Inputs {
		if in.TypeID == 2 && (in.Quantity != 33 || !in.Built) || in.TypeID == 10 && in.Quantity != 2673 {
			t.Errorf("ship input = %+v", in) // 1000*3*0.9*0.99 = 2673
		}
	}
	if ship.ME != 10 {
		t.Errorf("ship ME = %d", ship.ME)
	}
	if comp.Needed != 33 || comp.Runs != 7 || comp.Leftover != 2 {
		t.Errorf("component step = %+v", comp)
	}
	// component: 30*7*0.9*0.99*0.958 = 179.25 -> 180 of the reaction product
	var reactionNeed int64
	for _, in := range comp.Inputs {
		if in.TypeID == 3 {
			reactionNeed = in.Quantity
			if !in.Built {
				t.Error("reaction product should be built")
			}
		}
	}
	if reactionNeed != 180 || react.Needed != 180 || react.Runs != 1 || react.Leftover != 20 || react.ME != 0 {
		t.Errorf("reaction need %d, step %+v", reactionNeed, react)
	}
	// reaction: 100*1*0.976 = 97.6 -> 98 of item 12
	bought := map[int64]Bought{}
	for _, b := range res.Bought {
		bought[b.TypeID] = b
	}
	if len(bought) != 3 || bought[12].Quantity != 98 || bought[12].Side != "buy" || bought[12].UnitPrice != 40 {
		t.Errorf("bought = %+v", res.Bought)
	}
	if bought[11].Side != "sell" || bought[11].UnitPrice != 900 || !near(bought[11].Hauling, bought[11].Quantity*700) {
		t.Errorf("item 11 = %+v", bought[11])
	}
	// ship job: EIV = (12*250000 + 1000*5) * 3 = 9,015,000;
	// cost = EIV*0.05*0.95 + EIV*1% + EIV*4%
	e := 9_015_000.0
	if !near(ship.Job.EIV, e) || !near(ship.Job.Total, e*0.05*0.95+e*0.01+e*0.04) {
		t.Errorf("ship job = %+v", ship.Job)
	}
	// leftovers: 2 components at 300k, 20 reaction product at 1000
	if !near(res.Totals.Leftovers, 2*300_000+20*1000) {
		t.Errorf("leftovers = %+v", res.Leftovers)
	}
	tot := res.Totals
	if tot.OutputUnits != 3 || !near(tot.Revenue, 150_000_000) || !near(tot.SalesTax, 5_400_000) ||
		!near(tot.BrokerFee, 2_250_000) || tot.ExportHauling != 0 {
		t.Errorf("totals = %+v", tot)
	}
	wantProfit := tot.Revenue - tot.SalesTax - tot.BrokerFee - tot.Materials - tot.Hauling - tot.JobCosts
	if !near(tot.Profit, wantProfit) || !near(tot.ProfitWithLeftovers, wantProfit+tot.Leftovers) {
		t.Errorf("profit = %v, want %v", tot.Profit, wantProfit)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestBuildChoices(t *testing.T) {
	none := func(string) *Facility { return nil }
	// buy every input
	res, _ := Calculate(Plan{BlueprintID: 101, Runs: 1, BuildLevels: 0}, DefaultSettings(), chain(), none, prices())
	if len(res.Steps) != 1 || len(res.Bought) != 2 || !res.Bought[0].Buildable {
		t.Errorf("buy all: steps %d, bought %+v", len(res.Steps), res.Bought)
	}
	// one level, then buy the reaction product; overridden price
	res, _ = Calculate(Plan{BlueprintID: 101, Runs: 1, BuildLevels: 1, Price: map[int64]float64{3: 2000}},
		DefaultSettings(), chain(), none, prices())
	if len(res.Steps) != 2 {
		t.Fatalf("one level: %d steps", len(res.Steps))
	}
	for _, b := range res.Bought {
		if b.TypeID == 3 && (!b.Overridden || b.UnitPrice != 2000) {
			t.Errorf("reaction product = %+v", b)
		}
	}
	// an explicit Build choice wins over the levels
	res, _ = Calculate(Plan{BlueprintID: 101, Runs: 1, BuildLevels: -1, Build: map[int64]bool{2: false}},
		DefaultSettings(), chain(), none, prices())
	if len(res.Steps) != 1 {
		t.Errorf("buying the component: %d steps", len(res.Steps))
	}
	// no structure chosen: warned, no index or tax, SCC still charged
	if len(res.Warnings) != 1 || res.Steps[0].Job.Total != res.Steps[0].Job.SCC {
		t.Errorf("warnings %v, job %+v", res.Warnings, res.Steps[0].Job)
	}
}

func TestInvention(t *testing.T) {
	c := chain()
	// T2 ship 201 invented from the ship blueprint 101
	c.blueprints[201] = Recipe{BlueprintID: 201, Product: 20, Units: 1, MetaGroupID: 2,
		Materials: map[int64]int64{1: 1, 11: 100}}
	c.invented = map[int64][]InventionSource{201: {{BlueprintID: 101, Probability: 0.3, Runs: 1,
		Materials: map[int64]int64{30: 8, 31: 8}}}}
	c.decryptors = map[int64]Decryptor{40: {ID: 40, Name: "Attainment", Probability: 1.8, ME: -1, Runs: 4}}
	p := prices()
	p.Sell[20], p.Sell[30], p.Sell[31], p.Sell[40] = 200_000_000, 100_000, 50_000, 1_000_000
	p.Adjusted[1] = 40_000_000
	lab := &Facility{LocationID: 3, Name: "Lab", TaxPercent: 1,
		CostIndex: map[string]float64{Invention: 0.04, Copying: 0.03, Manufacturing: 0.05}}
	plan := Plan{BlueprintID: 201, Runs: 10, BuildLevels: 0, Decryptor: map[int64]int64{201: 40},
		Skills: map[int64]Skills{201: {Encryption: 4, Science1: 5, Science2: 5}}}
	res, err := Calculate(plan, DefaultSettings(), c, func(string) *Facility { return lab }, p)
	if err != nil {
		t.Fatal(err)
	}
	inv := res.Steps[0].Invention
	if inv == nil {
		t.Fatal("no invention")
	}
	chance := 0.3 * (1 + 10.0/30 + 4.0/40) * 1.8 // 0.774
	attempts := 10.0 / 5 / chance
	if !near(inv.Chance, chance) || inv.RunsPerCopy != 5 || !near(inv.Attempts, attempts) {
		t.Errorf("invention = %+v", inv)
	}
	if res.Steps[0].ME != 1 || res.Steps[0].MEEditable {
		t.Errorf("invented ME = %d", res.Steps[0].ME)
	}
	bought := map[int64]Bought{}
	for _, b := range res.Bought {
		bought[b.TypeID] = b
	}
	if !near(bought[30].Quantity, 8*attempts) || !near(bought[40].Quantity, attempts) {
		t.Errorf("invention materials = %+v", res.Bought)
	}
	// invention job: 2% of the T2 product's EIV per run, per attempt
	base := 0.02 * (1*40_000_000 + 100*850.0)
	if !near(inv.Job.Total, base*(0.04+0.01+0.04)*attempts) {
		t.Errorf("invention job = %+v", inv.Job)
	}
	copyBase := 0.02 * (12*250_000 + 1000*5.0)
	if !near(inv.Copy.Total, copyBase*(0.03+0.01+0.04)*attempts) {
		t.Errorf("copy job = %+v", inv.Copy)
	}
	if !near(res.Totals.Invention, inv.Job.Total+inv.Copy.Total) {
		t.Errorf("invention total = %v", res.Totals.Invention)
	}
}
