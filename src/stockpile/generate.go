package stockpile

import (
	"math"
	"slices"
)

// A generated stockpile wants what it takes to build another stockpile's
// items, its source, at a percent of the source's Wanted amounts. Its items
// aren't saved: they're worked out from the source's items and EVE's
// blueprints each time the stockpiles are loaded, so they follow any change
// to the source. Saved items of its own override a generated amount for the
// same type, or add an extra item.

// Generation is how a generated stockpile works out its items.
type Generation struct {
	SourceID   int64
	SourceName string // filled in by Generate
	Percent    int64  // of the source's Wanted amounts, e.g. 100
	METech1    int64  // material efficiency assumed for Tech I (and other) blueprints, 0-10
	METech2    int64  // for Tech II and Tech III blueprints, 0-10
	MEFaction  int64  // for faction, storyline and other copy-only blueprints, 0-10
	Rig        string // a Rig's Key
	// Unavailable means EVE's static data isn't loaded yet, so nothing
	// could be generated.
	Unavailable bool
}

// Default settings for a new generated stockpile.
const (
	DefaultPercent   = 100
	DefaultMETech1   = 10
	DefaultMETech2   = 2
	DefaultMEFaction = 0
	MaxPercent       = 1000
	MaxME            = 10
	// MaxCascade is the most stockpiles Cascade Stockpile Needs makes.
	MaxCascade = 10
)

// DefaultGeneration is the settings a new generated stockpile starts with.
func DefaultGeneration() Generation {
	return Generation{Percent: DefaultPercent, METech1: DefaultMETech1, METech2: DefaultMETech2,
		MEFaction: DefaultMEFaction, Rig: RigNone}
}

// Rig is a choice of structure rigs and where the structure is, which sets
// how much less material jobs there take.
type Rig struct {
	Key           string
	Label         string
	Manufacturing float64 // percent less material for manufacturing
	Reaction      float64 // percent less material for reactions; 0 where reactions can't be run
}

const RigNone = "none"

// Rig bonuses: a T1 rig takes 2.0% off, a T2 rig 2.4%, times the security
// multiplier of where the structure is. Manufacturing multipliers are 1.0
// high-sec, 1.9 low-sec and 2.1 null-sec or J-space; reaction multipliers
// are 1.0 low-sec and 1.1 null-sec or J-space, and reactions can't be run
// in high-sec.
var Rigs = []Rig{
	{RigNone, "No rigs", 0, 0},
	{"t1_hs", "T1 rigs, high-sec", 2.0, 0},
	{"t2_hs", "T2 rigs, high-sec", 2.4, 0},
	{"t1_ls", "T1 rigs, low-sec", 3.8, 2.0},
	{"t2_ls", "T2 rigs, low-sec", 4.56, 2.4},
	{"t1_ns", "T1 rigs, null-sec", 4.2, 2.2},
	{"t2_ns", "T2 rigs, null-sec", 5.04, 2.64},
	{"t1_wh", "T1 rigs, J-space", 4.2, 2.2},
	{"t2_wh", "T2 rigs, J-space", 5.04, 2.64},
}

// FindRig returns the rig choice with that key, and false when there's none.
func FindRig(key string) (Rig, bool) {
	for _, r := range Rigs {
		if r.Key == key {
			return r, true
		}
	}
	return Rig{}, false
}

// Recipe is what one run of a blueprint or reaction formula makes and
// takes, before material efficiency and rigs.
type Recipe struct {
	Reaction    bool
	Units       int64           // made per run
	Materials   map[int64]int64 // taken per run
	MetaGroupID int64           // the product's, e.g. 2 for Tech II
}

// Recipes looks up how things are made, from EVE's static data.
type Recipes interface {
	// ForProduct is how the type is made, false when nothing makes it.
	ForProduct(typeID int64) (Recipe, bool)
	// ForBlueprint is what a blueprint or reaction formula makes and takes.
	ForBlueprint(blueprintID int64) (Recipe, bool)
	// Name is the type's name.
	Name(typeID int64) string
}

// ME is the material efficiency the settings assume for a blueprint making
// something of that meta group. Reactions have none.
func (g Generation) ME(r Recipe) int64 {
	if r.Reaction {
		return 0
	}
	switch r.MetaGroupID {
	case 2, 14, 53: // Tech II, Tech III, Structure Tech II
		return g.METech2
	case 3, 4, 5, 6, 52: // Storyline, Faction, Officer, Deadspace, Structure Faction
		return g.MEFaction
	}
	return g.METech1
}

// EngineeringComplexBonus is the percent less material every engineering
// complex (Raitaru, Azbel, Sotiyo) takes for manufacturing, its role bonus.
// Refineries have no such bonus for reactions.
const EngineeringComplexBonus = 1.0

// JobMaterials is what one job of runs takes of a material needing base
// units per run, as EVE works it out: base x runs, less ME percent, the
// structure's role bonus percent and the rig percent, each applied in turn,
// rounded to 2 places then up, and never less than one per run.
func JobMaterials(base, runs, me int64, structure, rig float64) int64 {
	exact := float64(base) * float64(runs) * (1 - float64(me)/100) * (1 - structure/100) * (1 - rig/100)
	need := int64(math.Ceil(math.Round(exact*100) / 100))
	return max(need, runs)
}

// percentOf is quantity x percent / 100, rounded up.
func percentOf(quantity, percent int64) int64 {
	return (quantity*percent + 99) / 100
}

// Needs adds up what it takes to build items, each at percent of its
// Quantity, assuming one job per item, manufactured in an engineering
// complex. Items are made by whatever makes
// them; blueprint runs take that many runs of the blueprint. Items nothing
// makes are left out.
func Needs(items []Item, g Generation, recipes Recipes) map[int64]int64 {
	rig, _ := FindRig(g.Rig)
	needs := map[int64]int64{}
	for _, item := range items {
		var recipe Recipe
		var ok bool
		var runs int64
		wanted := percentOf(item.Quantity, g.Percent)
		if wanted <= 0 {
			continue
		}
		if item.Kind == KindBlueprintRuns {
			recipe, ok = recipes.ForBlueprint(item.TypeId)
			runs = wanted
		} else {
			recipe, ok = recipes.ForProduct(item.TypeId)
			if ok {
				runs = (wanted + recipe.Units - 1) / recipe.Units
			}
		}
		if !ok || runs <= 0 {
			continue
		}
		structure, bonus := EngineeringComplexBonus, rig.Manufacturing
		if recipe.Reaction {
			structure, bonus = 0, rig.Reaction
		}
		me := g.ME(recipe)
		for material, base := range recipe.Materials {
			needs[material] = min(needs[material]+JobMaterials(base, runs, me, structure, bonus), MaxQuantity)
		}
	}
	return needs
}

// Buildable reports whether anything in needs can itself be built.
func Buildable(needs map[int64]int64, recipes Recipes) bool {
	for typeID := range needs {
		if _, ok := recipes.ForProduct(typeID); ok {
			return true
		}
	}
	return false
}

// generatedItems turns needs into a stockpile's items, applying its own
// saved items: one for the same type overrides the generated amount, any
// other is an extra.
func generatedItems(needs map[int64]int64, saved []Item, recipes Recipes) []Item {
	own := map[int64]Item{}
	var items []Item
	for _, item := range saved {
		if item.Kind == KindItem {
			if _, generated := needs[item.TypeId]; generated {
				own[item.TypeId] = item
				continue
			}
		}
		items = append(items, item) // an extra
	}
	for typeID, quantity := range needs {
		item, overridden := own[typeID]
		if !overridden {
			item = Item{TypeId: typeID, Name: recipes.Name(typeID), Kind: KindItem, Quantity: quantity}
		}
		item.Generated = true
		item.AutoQuantity = quantity
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b Item) int { return Compare(a.Name, b.Name) })
	return items
}

// Generate fills in the items of the generated stockpiles in list, from
// their sources' items, in place. A source that's itself generated is
// worked out first. A stockpile whose source is gone, or that is its own
// source through others, keeps only its saved items. With recipes nil (the
// static data isn't loaded) generated stockpiles keep only their saved
// items and are marked Unavailable.
func Generate(list []Stockpile, recipes Recipes) {
	byID := map[int64]*Stockpile{}
	for i := range list {
		byID[list[i].StockpileId] = &list[i]
	}
	const (
		visiting = 1
		done     = 2
	)
	state := map[int64]int{}
	var resolve func(s *Stockpile)
	resolve = func(s *Stockpile) {
		if state[s.StockpileId] != 0 {
			return // done, or a loop back to a stockpile still being worked out
		}
		state[s.StockpileId] = visiting
		defer func() { state[s.StockpileId] = done }()
		g := s.Generation
		if g == nil {
			return
		}
		source, ok := byID[g.SourceID]
		if !ok {
			return
		}
		g.SourceName = source.Name
		if recipes == nil {
			g.Unavailable = true
			return
		}
		if state[source.StockpileId] == visiting {
			return // a loop
		}
		resolve(source)
		s.Items = generatedItems(Needs(source.Items, *g, recipes), s.Items, recipes)
	}
	for i := range list {
		resolve(&list[i])
	}
}

// Generators lists, for each stockpile, the stockpiles generated from it.
func Generators(list []Stockpile) map[int64][]Stockpile {
	out := map[int64][]Stockpile{}
	for _, s := range list {
		if s.Generation != nil {
			out[s.Generation.SourceID] = append(out[s.Generation.SourceID], s)
		}
	}
	return out
}

// LoopsBack reports whether making sourceID the source of stockpileID
// would make a stockpile its own source, directly or through others.
func LoopsBack(list []Stockpile, stockpileID, sourceID int64) bool {
	sources := map[int64]int64{}
	for _, s := range list {
		if s.Generation != nil {
			sources[s.StockpileId] = s.Generation.SourceID
		}
	}
	seen := map[int64]bool{}
	for id := sourceID; id != 0 && !seen[id]; id = sources[id] {
		if id == stockpileID {
			return true
		}
		seen[id] = true
	}
	return false
}

// CascadeTiers works out how many generated stockpiles Cascade Stockpile
// Needs makes from items: one, then one more for as long as the last one
// has something that can itself be built, up to MaxCascade.
func CascadeTiers(items []Item, g Generation, recipes Recipes) int {
	tiers := 1
	needs := Needs(items, g, recipes)
	for tiers < MaxCascade && Buildable(needs, recipes) {
		next := make([]Item, 0, len(needs))
		for typeID, quantity := range needs {
			next = append(next, Item{TypeId: typeID, Kind: KindItem, Quantity: quantity})
		}
		// each later stockpile is wanted at 100% of the one before
		needs = Needs(next, Generation{Percent: 100, METech1: g.METech1, METech2: g.METech2,
			MEFaction: g.MEFaction, Rig: g.Rig}, recipes)
		tiers++
	}
	return tiers
}
