// Package industry works out what it costs to build something in EVE: the
// materials of every step of its build chain, invention, job costs,
// hauling and the taxes on selling it. It reads nothing itself: blueprints
// come from a Catalog, structures from Facilities and prices from Prices,
// so it can be tested without the SDE or the database.
package industry

import (
	"fmt"
	"math"
	"sort"
)

// Activities, as ESI names them in cost indices.
const (
	Manufacturing = "manufacturing"
	Reaction      = "reaction"
	Invention     = "invention"
	Copying       = "copying"
)

// Fixed costs and defaults.
const (
	SCCPercent         = 4.0  // the SCC surcharge, percent of the estimated item value
	ResearchBaseShare  = 0.02 // copying and invention are charged on 2% of the product's estimated value
	DefaultHaulingRate = 700  // ISK per m3
	DefaultSkillLevel  = 5
	inventedBaseME     = 2
	MaxRuns            = 1_000_000
)

// Recipe is what one run of a blueprint or reaction formula makes and
// takes, before material efficiency and structure bonuses.
type Recipe struct {
	BlueprintID int64
	Product     int64
	Units       int64 // made per run
	Reaction    bool
	Materials   map[int64]int64
	MetaGroupID int64 // the product's, e.g. 2 for Tech II
}

// InventionSource is a blueprint that invents into another, or an ancient
// relic that reverse engineers into one.
type InventionSource struct {
	BlueprintID int64   `json:"id"`
	Name        string  `json:"name"`
	Relic       bool    `json:"relic"`
	Probability float64 `json:"probability"`
	Runs        int64   `json:"runs"`
	Materials   map[int64]int64
	// Skills: the encryption skill counts for a quarter less than the two
	// science skills.
	EncryptionSkill int64
	ScienceSkills   []int64
}

// Decryptor changes an invention's chance and the copy it makes.
type Decryptor struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Probability float64 `json:"probability"`
	ME          int64   `json:"me"`
	TE          int64   `json:"te"`
	Runs        int64   `json:"runs"`
}

// Catalog looks up blueprints and items.
type Catalog interface {
	// Blueprint is what a blueprint or formula makes and takes.
	Blueprint(blueprintID int64) (Recipe, bool)
	// Maker is how a type is made, false when nothing makes it.
	Maker(productID int64) (Recipe, bool)
	// InventedFrom lists what invents into a blueprint.
	InventedFrom(blueprintID int64) []InventionSource
	Decryptor(typeID int64) (Decryptor, bool)
	Name(typeID int64) string
	// Volume is the m3 one unit takes when hauled.
	Volume(typeID int64) float64
	Group(typeID int64) (groupID, categoryID int64)
	GroupName(groupID int64) string
}

// Bonus is a structure's or rig's change to an activity's materials or
// cost, for the items Applies accepts.
type Bonus struct {
	Activity   string
	Kind       string // material or cost
	Multiplier float64
	Applies    func(groupID, categoryID int64) bool
}

// Facility is a station or structure jobs are done in.
type Facility struct {
	LocationID int64              `json:"id"`
	Name       string             `json:"name"`
	TaxPercent float64            `json:"tax"`
	CostIndex  map[string]float64 `json:"costIndex"` // the system's, by activity
	Bonuses    []Bonus            `json:"-"`
}

// multiplier is the product of the facility's bonuses of that kind for an
// activity on an item.
func (f *Facility) multiplier(activity, kind string, groupID, categoryID int64) float64 {
	m := 1.0
	if f == nil {
		return m
	}
	for _, b := range f.Bonuses {
		if b.Activity == activity && b.Kind == kind && (b.Applies == nil || b.Applies(groupID, categoryID)) {
			m *= b.Multiplier
		}
	}
	return m
}

// Facilities picks the facility for a kind of job, by CategoryKey; nil
// when none is chosen.
type Facilities func(key string) *Facility

// CategoryKey names the kind of job a facility is chosen for: all
// invention (and copying for it) together, otherwise manufacturing or
// reactions of one item group, e.g. "manufacturing:334".
func CategoryKey(activity string, groupID int64) string {
	if activity == Invention || activity == Copying {
		return Invention
	}
	return fmt.Sprintf("%s:%d", activity, groupID)
}

// Prices are the latest prices: Jita sell and buy, and CCP's adjusted
// price for job costs.
type Prices struct {
	Sell, Buy, Adjusted map[int64]float64
}

// Skills are the invention skill levels, 0-5.
type Skills struct {
	Encryption int `json:"encryption"`
	Science1   int `json:"science1"`
	Science2   int `json:"science2"`
}

// DefaultSkills is all three skills at 5, until character skills are read.
func DefaultSkills() Skills {
	return Skills{DefaultSkillLevel, DefaultSkillLevel, DefaultSkillLevel}
}

// Plan is what the user chose, as saved with a calculation. Maps keyed by
// type are keyed by the item for Build, AtSell, NoImport and Price, and by
// the blueprint for ME, Decryptor, Source and Skills.
type Plan struct {
	BlueprintID int64 `json:"blueprintId"`
	Runs        int64 `json:"runs"`
	// BuildLevels is how many levels below the top step are built when an
	// item has no Build choice: -1 for all of them, 0 to buy every input.
	BuildLevels int               `json:"buildLevels"`
	Build       map[int64]bool    `json:"build,omitempty"`
	ME          map[int64]int64   `json:"me,omitempty"`
	Decryptor   map[int64]int64   `json:"decryptor,omitempty"`
	Source      map[int64]int64   `json:"source,omitempty"`
	Skills      map[int64]Skills  `json:"skills,omitempty"`
	AtSell      map[int64]bool    `json:"atSell,omitempty"`   // bought at Jita sell, not buy
	NoImport    map[int64]bool    `json:"noImport,omitempty"` // bought where built, no hauling
	Price       map[int64]float64 `json:"price,omitempty"`    // price overrides, inputs and the product
	Export      bool              `json:"export"`             // haul the product out to sell
	Facilities  map[string]int64  `json:"facilities,omitempty"`
}

// Settings are the user's: rates and taxes in percent and ISK per m3.
type Settings struct {
	HaulingRate float64          `json:"haulingRate"`
	ExportRate  float64          `json:"exportRate"`
	SalesTax    float64          `json:"salesTax"`
	BrokerFee   float64          `json:"brokerFee"`
	Facilities  map[string]int64 `json:"facilities,omitempty"` // by CategoryKey, or an activity for its default
}

// DefaultSettings is what a user starts with.
func DefaultSettings() Settings {
	return Settings{HaulingRate: DefaultHaulingRate, ExportRate: DefaultHaulingRate}
}

// Input is one material of a step.
type Input struct {
	TypeID    int64   `json:"typeId"`
	Name      string  `json:"name"`
	Quantity  int64   `json:"quantity"`
	Built     bool    `json:"built"`
	Buildable bool    `json:"buildable"`
	UnitPrice float64 `json:"unitPrice"` // bought inputs only
	Cost      float64 `json:"cost"`      // bought inputs only, before hauling
}

// JobCost is how a job's install cost adds up.
type JobCost struct {
	EIV        float64 `json:"eiv"`        // the estimated item value it's charged on
	Index      float64 `json:"index"`      // the system cost index
	Multiplier float64 `json:"multiplier"` // structure and rig cost bonuses
	IndexCost  float64 `json:"indexCost"`
	Tax        float64 `json:"tax"`
	SCC        float64 `json:"scc"`
	Total      float64 `json:"total"`
}

func jobCost(eiv float64, f *Facility, activity string, costMultiplier float64) JobCost {
	j := JobCost{EIV: eiv, Multiplier: costMultiplier}
	if f != nil {
		j.Index = f.CostIndex[activity]
		j.Tax = eiv * f.TaxPercent / 100
	}
	j.IndexCost = eiv * j.Index * costMultiplier
	j.SCC = eiv * SCCPercent / 100
	j.Total = j.IndexCost + j.Tax + j.SCC
	return j
}

func (j JobCost) times(n float64) JobCost {
	return JobCost{EIV: j.EIV * n, Index: j.Index, Multiplier: j.Multiplier, IndexCost: j.IndexCost * n,
		Tax: j.Tax * n, SCC: j.SCC * n, Total: j.Total * n}
}

// Step is one item built: the top product or an intermediate.
type Step struct {
	TypeID      int64     `json:"typeId"`
	Name        string    `json:"name"`
	BlueprintID int64     `json:"blueprintId"`
	Activity    string    `json:"activity"`
	Level       int       `json:"level"` // 0 for the top step
	Category    string    `json:"category"`
	Facility    string    `json:"facility"`
	Runs        int64     `json:"runs"`
	UnitsPerRun int64     `json:"unitsPerRun"`
	Needed      int64     `json:"needed"`
	Made        int64     `json:"made"`
	Leftover    int64     `json:"leftover"`
	ME          int64     `json:"me"`
	MEEditable  bool      `json:"meEditable"`
	Material    float64   `json:"materialMultiplier"` // structure and rigs, e.g. 0.9496
	Inputs      []Input   `json:"inputs"`
	Job         JobCost   `json:"job"`
	Invention   *Invented `json:"invention,omitempty"`
}

// Invented is how an invented step's blueprint copies are made.
type Invented struct {
	Sources     []InventionSource `json:"sources"`
	SourceID    int64             `json:"sourceId"`
	Relic       bool              `json:"relic"`
	DecryptorID int64             `json:"decryptorId"`
	Skills      Skills            `json:"skills"`
	Chance      float64           `json:"chance"`
	RunsPerCopy int64             `json:"runsPerCopy"`
	Attempts    float64           `json:"attempts"`
	Materials   []Bought          `json:"materials"` // per the whole step, part of the bought list
	Copy        JobCost           `json:"copy"`      // all attempts
	Job         JobCost           `json:"job"`       // all attempts
	Total       float64           `json:"total"`     // materials, copying and invention jobs
	Facility    string            `json:"facility"`
}

// Bought is an input that's bought, added up over every step: the master
// input list.
type Bought struct {
	TypeID     int64   `json:"typeId"`
	Name       string  `json:"name"`
	Quantity   float64 `json:"quantity"` // invention materials can be fractional
	Buildable  bool    `json:"buildable"`
	Side       string  `json:"side"` // buy or sell
	UnitPrice  float64 `json:"unitPrice"`
	Overridden bool    `json:"overridden"`
	NoPrice    bool    `json:"noPrice"`
	Cost       float64 `json:"cost"`
	Volume     float64 `json:"volume"` // m3, all of it
	Import     bool    `json:"import"`
	Hauling    float64 `json:"hauling"`
}

// Leftover is what a step makes beyond what's needed.
type Leftover struct {
	TypeID   int64   `json:"typeId"`
	Name     string  `json:"name"`
	Quantity int64   `json:"quantity"`
	Price    float64 `json:"price"`
	Value    float64 `json:"value"`
}

// CategoryUse is a kind of job the calculation uses, and the facility
// chosen for it.
type CategoryUse struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	FacilityID int64  `json:"facilityId"`
}

// Totals add the calculation up.
type Totals struct {
	Materials           float64 `json:"materials"`
	Hauling             float64 `json:"hauling"`
	JobCosts            float64 `json:"jobCosts"`
	Invention           float64 `json:"invention"` // copying and invention job costs
	TotalCost           float64 `json:"totalCost"`
	OutputUnits         int64   `json:"outputUnits"`
	OutputPrice         float64 `json:"outputPrice"`
	OutputOverridden    bool    `json:"outputOverridden"`
	Revenue             float64 `json:"revenue"`
	SalesTax            float64 `json:"salesTax"`
	BrokerFee           float64 `json:"brokerFee"`
	ExportVolume        float64 `json:"exportVolume"`
	ExportHauling       float64 `json:"exportHauling"`
	Profit              float64 `json:"profit"`
	Margin              float64 `json:"margin"` // of revenue
	CostPerUnit         float64 `json:"costPerUnit"`
	Leftovers           float64 `json:"leftovers"`
	ProfitWithLeftovers float64 `json:"profitWithLeftovers"`
}

// Result is a worked-out calculation.
type Result struct {
	ProductID  int64         `json:"productId"`
	Product    string        `json:"product"`
	Blueprint  string        `json:"blueprint"`
	Steps      []Step        `json:"steps"`
	Bought     []Bought      `json:"bought"`
	Leftovers  []Leftover    `json:"leftovers"`
	Categories []CategoryUse `json:"categories"`
	Totals     Totals        `json:"totals"`
	Warnings   []string      `json:"warnings"`
}

// DefaultME is the material efficiency assumed for a blueprint making
// something of that meta group, as generated stockpiles assume it.
func DefaultME(r Recipe) int64 {
	if r.Reaction {
		return 0
	}
	switch r.MetaGroupID {
	case 2, 14, 53: // Tech II, Tech III, Structure Tech II
		return 2
	case 3, 4, 5, 6, 52: // Storyline, Faction, Officer, Deadspace, Structure Faction
		return 0
	}
	return 10
}

// JobMaterials is what one job of runs takes of a material needing base
// units per run: base x runs, less ME percent, times the structure and
// rig multiplier, rounded to 2 places then up, and never less than one per
// run.
func JobMaterials(base, runs, me int64, multiplier float64) int64 {
	exact := float64(base) * float64(runs) * (1 - float64(me)/100) * multiplier
	return max(int64(math.Ceil(math.Round(exact*100)/100)), runs)
}

// InventionChance is an attempt's chance of success, 0-1.
func InventionChance(base float64, s Skills, decryptor float64) float64 {
	if decryptor == 0 {
		decryptor = 1
	}
	chance := base * (1 + float64(s.Science1+s.Science2)/30 + float64(s.Encryption)/40) * decryptor
	return min(chance, 1)
}

// isInvented reports whether a blueprint's copies come only from invention
// or reverse engineering: Tech II and Tech III ones.
func isInvented(r Recipe, cat Catalog) bool {
	return (r.MetaGroupID == 2 || r.MetaGroupID == 14) && len(cat.InventedFrom(r.BlueprintID)) > 0
}

func eiv(materials map[int64]int64, runs float64, adjusted map[int64]float64) float64 {
	var total float64
	for typeID, quantity := range materials {
		total += float64(quantity) * runs * adjusted[typeID]
	}
	return total
}

type node struct {
	recipe Recipe
	level  int
}

// Calculate works the plan out.
func Calculate(plan Plan, settings Settings, cat Catalog, facilities Facilities, prices Prices) (Result, error) {
	top, ok := cat.Blueprint(plan.BlueprintID)
	if !ok {
		return Result{}, fmt.Errorf("blueprint %d can't be built", plan.BlueprintID)
	}
	runs := min(max(plan.Runs, 1), MaxRuns)
	res := Result{ProductID: top.Product, Product: cat.Name(top.Product), Blueprint: cat.Name(plan.BlueprintID),
		Steps: []Step{}, Bought: []Bought{},
		Leftovers: []Leftover{}, Warnings: []string{}}

	// which items are built, by the least level they're needed at
	built := map[int64]*node{top.Product: {recipe: top}}
	queue := []int64{top.Product}
	for len(queue) > 0 {
		typeID := queue[0]
		queue = queue[1:]
		n := built[typeID]
		for material := range n.recipe.Materials {
			if _, seen := built[material]; seen {
				continue
			}
			recipe, buildable := cat.Maker(material)
			if !buildable || !plan.builds(material, n.level+1) {
				continue
			}
			built[material] = &node{recipe: recipe, level: n.level + 1}
			queue = append(queue, material)
		}
	}

	order := buildOrder(top.Product, built)
	if len(order) < len(built) {
		res.Warnings = append(res.Warnings, "Some items need each other to be built, so they're left out.")
	}

	needed := map[int64]int64{top.Product: runs * top.Units}
	bought := map[int64]float64{}
	categories := map[string]CategoryUse{}
	useCategory := func(key, label string, f *Facility) {
		if _, ok := categories[key]; ok {
			return
		}
		c := CategoryUse{Key: key, Label: label}
		if f != nil {
			c.FacilityID = f.LocationID
		}
		categories[key] = c
	}

	for _, typeID := range order {
		n := built[typeID]
		r := n.recipe
		need := needed[typeID]
		stepRuns := (need + r.Units - 1) / r.Units
		if typeID == top.Product {
			stepRuns = runs
		}
		activity := Manufacturing
		if r.Reaction {
			activity = Reaction
		}
		groupID, categoryID := cat.Group(typeID)
		key := CategoryKey(activity, groupID)
		f := facilities(key)
		label := cat.GroupName(groupID)
		if r.Reaction {
			label += " (reactions)"
		}
		useCategory(key, label, f)

		step := Step{TypeID: typeID, Name: cat.Name(typeID), BlueprintID: r.BlueprintID, Activity: activity,
			Level: n.level, Category: label, Runs: stepRuns, UnitsPerRun: r.Units, Needed: need,
			Made: stepRuns * r.Units, Inputs: []Input{}}
		step.Leftover = step.Made - need
		if f != nil {
			step.Facility = f.Name
		}

		switch {
		case r.Reaction:
			step.ME = 0
		case isInvented(r, cat):
			inv := invent(plan, r, stepRuns, cat, facilities, prices, bought)
			step.Invention = &inv
			step.ME = inventedBaseME
			if d, ok := cat.Decryptor(inv.DecryptorID); ok {
				step.ME += d.ME
			}
			step.ME = min(max(step.ME, 0), 10)
			useCategory(Invention, "Invention and copying", facilities(Invention))
		default:
			step.ME = DefaultME(r)
			if me, ok := plan.ME[r.BlueprintID]; ok {
				step.ME = min(max(me, 0), 10)
			}
			step.MEEditable = true
		}

		step.Material = f.multiplier(activity, "material", groupID, categoryID)
		for material, base := range r.Materials {
			quantity := JobMaterials(base, stepRuns, step.ME, step.Material)
			in := Input{TypeID: material, Name: cat.Name(material), Quantity: quantity}
			_, in.Buildable = cat.Maker(material)
			if _, ok := built[material]; ok && material != top.Product {
				in.Built = true
				needed[material] += quantity
			} else {
				bought[material] += float64(quantity)
			}
			step.Inputs = append(step.Inputs, in)
		}
		sort.Slice(step.Inputs, func(i, j int) bool { return step.Inputs[i].Name < step.Inputs[j].Name })
		step.Job = jobCost(eiv(r.Materials, float64(stepRuns), prices.Adjusted), f, activity,
			f.multiplier(activity, "cost", groupID, categoryID))
		res.Steps = append(res.Steps, step)
	}

	// the master input list, priced
	for typeID, quantity := range bought {
		b := Bought{TypeID: typeID, Name: cat.Name(typeID), Quantity: quantity, Side: "buy",
			Import: !plan.NoImport[typeID]}
		_, b.Buildable = cat.Maker(typeID)
		switch price, overridden := plan.Price[typeID]; {
		case overridden:
			b.UnitPrice, b.Overridden = price, true
		case plan.AtSell[typeID]:
			b.Side = "sell"
			b.UnitPrice, b.NoPrice = priceOf(prices.Sell, typeID)
		default:
			var ok bool
			if b.UnitPrice, ok = prices.Buy[typeID]; !ok || b.UnitPrice <= 0 {
				// nobody's buying it in Jita, so it's bought off sell orders
				b.Side = "sell"
				b.UnitPrice, b.NoPrice = priceOf(prices.Sell, typeID)
			}
		}
		b.Cost = b.UnitPrice * quantity
		b.Volume = cat.Volume(typeID) * quantity
		if b.Import {
			b.Hauling = b.Volume * settings.HaulingRate
		}
		if b.NoPrice {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s has no Jita price; enter one.", b.Name))
		}
		res.Bought = append(res.Bought, b)
	}
	sort.Slice(res.Bought, func(i, j int) bool { return res.Bought[i].Name < res.Bought[j].Name })
	priceByType := map[int64]Bought{}
	for _, b := range res.Bought {
		priceByType[b.TypeID] = b
	}
	for i := range res.Steps {
		for j := range res.Steps[i].Inputs {
			in := &res.Steps[i].Inputs[j]
			if !in.Built {
				in.UnitPrice = priceByType[in.TypeID].UnitPrice
				in.Cost = in.UnitPrice * float64(in.Quantity)
			}
		}
		if inv := res.Steps[i].Invention; inv != nil {
			for j := range inv.Materials {
				m := &inv.Materials[j]
				b := priceByType[m.TypeID]
				m.UnitPrice, m.Side, m.Overridden = b.UnitPrice, b.Side, b.Overridden
				m.Cost = m.UnitPrice * m.Quantity
				inv.Total += m.Cost
			}
		}
	}

	// leftovers
	for _, s := range res.Steps {
		if s.Leftover <= 0 || s.Level == 0 {
			continue
		}
		l := Leftover{TypeID: s.TypeID, Name: s.Name, Quantity: s.Leftover}
		if p, ok := plan.Price[s.TypeID]; ok {
			l.Price = p
		} else {
			l.Price, _ = priceOf(prices.Sell, s.TypeID)
		}
		l.Value = l.Price * float64(l.Quantity)
		res.Leftovers = append(res.Leftovers, l)
		res.Totals.Leftovers += l.Value
	}

	// totals
	t := &res.Totals
	for _, b := range res.Bought {
		t.Materials += b.Cost
		t.Hauling += b.Hauling
	}
	for _, s := range res.Steps {
		t.JobCosts += s.Job.Total
		if s.Invention != nil {
			t.Invention += s.Invention.Copy.Total + s.Invention.Job.Total
		}
	}
	t.TotalCost = t.Materials + t.Hauling + t.JobCosts + t.Invention
	t.OutputUnits = runs * top.Units
	if p, ok := plan.Price[top.Product]; ok {
		t.OutputPrice, t.OutputOverridden = p, true
	} else {
		var missing bool
		if t.OutputPrice, missing = priceOf(prices.Sell, top.Product); missing {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s has no Jita sell price; enter one.", res.Product))
		}
	}
	t.Revenue = t.OutputPrice * float64(t.OutputUnits)
	t.SalesTax = t.Revenue * settings.SalesTax / 100
	t.BrokerFee = t.Revenue * settings.BrokerFee / 100
	if plan.Export {
		t.ExportVolume = cat.Volume(top.Product) * float64(t.OutputUnits)
		t.ExportHauling = t.ExportVolume * settings.ExportRate
	}
	t.Profit = t.Revenue - t.SalesTax - t.BrokerFee - t.ExportHauling - t.TotalCost
	if t.Revenue > 0 {
		t.Margin = t.Profit / t.Revenue
	}
	t.CostPerUnit = t.TotalCost / float64(t.OutputUnits)
	t.ProfitWithLeftovers = t.Profit + t.Leftovers

	for _, c := range categories {
		res.Categories = append(res.Categories, c)
	}
	sort.Slice(res.Categories, func(i, j int) bool { return res.Categories[i].Label < res.Categories[j].Label })
	for _, c := range res.Categories {
		if c.FacilityID == 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf(
				"No structure is chosen for %s, so its jobs have no system cost index, tax or bonuses.", c.Label))
		}
	}
	return res, nil
}

// builds reports whether an item needed at a level is built.
func (p Plan) builds(typeID int64, level int) bool {
	if b, ok := p.Build[typeID]; ok {
		return b
	}
	return p.BuildLevels < 0 || level <= p.BuildLevels
}

func priceOf(m map[int64]float64, typeID int64) (price float64, missing bool) {
	price, ok := m[typeID]
	return price, !ok || price <= 0
}

// buildOrder orders the built items so each comes after everything that
// uses it, so all of what's needed of it is known when it's worked out.
// Items in a loop are left out.
func buildOrder(top int64, built map[int64]*node) []int64 {
	users := map[int64]int{}
	for typeID, n := range built {
		for material := range n.recipe.Materials {
			if _, ok := built[material]; ok && material != top && material != typeID {
				users[material]++
			}
		}
	}
	var order []int64
	ready := []int64{top}
	for len(ready) > 0 {
		sort.Slice(ready, func(i, j int) bool {
			return built[ready[i]].level < built[ready[j]].level ||
				built[ready[i]].level == built[ready[j]].level && ready[i] < ready[j]
		})
		typeID := ready[0]
		ready = ready[1:]
		order = append(order, typeID)
		for material := range built[typeID].recipe.Materials {
			if _, ok := built[material]; !ok || material == top || material == typeID {
				continue
			}
			users[material]--
			if users[material] == 0 {
				ready = append(ready, material)
			}
		}
	}
	return order
}

// invent works out the invention for an invented step of runs, adding its
// materials to bought. Materials are priced later, with the rest.
func invent(plan Plan, r Recipe, runs int64, cat Catalog, facilities Facilities, prices Prices,
	bought map[int64]float64) Invented {
	sources := cat.InventedFrom(r.BlueprintID)
	inv := Invented{Sources: sources, Skills: DefaultSkills(), Materials: []Bought{}}
	source := sources[0]
	for _, s := range sources[1:] {
		if s.Probability > source.Probability {
			source = s
		}
	}
	if chosen, ok := plan.Source[r.BlueprintID]; ok {
		for _, s := range sources {
			if s.BlueprintID == chosen {
				source = s
			}
		}
	}
	inv.SourceID, inv.Relic = source.BlueprintID, source.Relic
	if s, ok := plan.Skills[r.BlueprintID]; ok {
		clamp := func(level int) int { return min(max(level, 0), 5) }
		inv.Skills = Skills{clamp(s.Encryption), clamp(s.Science1), clamp(s.Science2)}
	}
	decryptor, hasDecryptor := cat.Decryptor(plan.Decryptor[r.BlueprintID])
	if hasDecryptor {
		inv.DecryptorID = decryptor.ID
	}
	inv.Chance = InventionChance(source.Probability, inv.Skills, decryptor.Probability)
	inv.RunsPerCopy = max(source.Runs+decryptor.Runs, 1)
	if inv.Chance > 0 {
		inv.Attempts = float64(runs) / float64(inv.RunsPerCopy) / inv.Chance
	}

	add := func(typeID int64, perAttempt float64) {
		quantity := perAttempt * inv.Attempts
		bought[typeID] += quantity
		inv.Materials = append(inv.Materials, Bought{TypeID: typeID, Name: cat.Name(typeID), Quantity: quantity})
	}
	for material, quantity := range source.Materials {
		add(material, float64(quantity))
	}
	if hasDecryptor {
		add(decryptor.ID, 1)
	}
	if source.Relic {
		add(source.BlueprintID, 1)
	}
	sort.Slice(inv.Materials, func(i, j int) bool { return inv.Materials[i].Name < inv.Materials[j].Name })

	f := facilities(Invention)
	if f != nil {
		inv.Facility = f.Name
	}
	groupID, categoryID := cat.Group(r.Product)
	base := ResearchBaseShare * eiv(r.Materials, 1, prices.Adjusted)
	inv.Job = jobCost(base, f, Invention, f.multiplier(Invention, "cost", groupID, categoryID)).times(inv.Attempts)
	if !source.Relic {
		if original, ok := cat.Blueprint(source.BlueprintID); ok {
			og, oc := cat.Group(original.Product)
			copyBase := ResearchBaseShare * eiv(original.Materials, 1, prices.Adjusted)
			inv.Copy = jobCost(copyBase, f, Copying, f.multiplier(Copying, "cost", og, oc)).times(inv.Attempts)
		}
	}
	inv.Total = inv.Job.Total + inv.Copy.Total // materials are added once priced
	return inv
}

// TypesInvolved lists every item the plan could need a price for: the
// product, everything in its build chain all the way down whether it's
// built or bought, invention materials, relics and decryptors.
func TypesInvolved(plan Plan, cat Catalog, decryptors []Decryptor) []int64 {
	seen := map[int64]bool{}
	var walk func(r Recipe)
	walk = func(r Recipe) {
		if seen[r.Product] {
			return
		}
		seen[r.Product] = true
		for _, s := range cat.InventedFrom(r.BlueprintID) {
			seen[s.BlueprintID] = true
			for m := range s.Materials {
				seen[m] = true
			}
			if original, ok := cat.Blueprint(s.BlueprintID); ok {
				for m := range original.Materials {
					seen[m] = true
				}
			}
		}
		for material := range r.Materials {
			if next, ok := cat.Maker(material); ok {
				walk(next)
			}
			seen[material] = true
		}
	}
	if top, ok := cat.Blueprint(plan.BlueprintID); ok {
		walk(top)
	}
	for _, d := range decryptors {
		seen[d.ID] = true
	}
	out := make([]int64, 0, len(seen))
	for typeID := range seen {
		out = append(out, typeID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
