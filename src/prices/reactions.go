package prices

import (
	"cmp"
	"math"
	"slices"
)

const (
	// reactionFeeMarkup is added to an intermediate reaction's input cost to
	// cover the job's fees.
	reactionFeeMarkup = 1.05
	// UnrefinedYield is what share of its materials an unrefined reaction
	// product reprocesses into, fixed by the game whatever the skills.
	UnrefinedYield = 0.5
)

// Reaction is one run of a reaction formula: how many units it makes and
// what it takes, type ID to quantity.
type Reaction struct {
	Quantity int64
	Inputs   map[int64]int64
}

// ValueReactions adjusts the prices of reaction products, after the market
// prices are worked out:
//
//   - An intermediate reaction's product is worth at least what its inputs
//     cost plus reactionFeeMarkup, so when that's above its market price it
//     takes that instead, and a product with no sell orders gets it too.
//   - An unrefined reaction's product is worth what it reprocesses into at
//     UnrefinedYield, whatever it sells for. It's worked out after the
//     intermediates, since some of what it reprocesses into are
//     intermediates.
//
// intermediates is keyed by product type ID; unrefined maps each unrefined
// product to what one unit reprocesses into before the yield. A product
// with an input or material that has no price keeps its market price.
func ValueReactions(list []Price, intermediates map[int64]Reaction, unrefined map[int64]map[int64]int64) []Price {
	index := make(map[int64]int, len(list))
	for i, p := range list {
		index[p.TypeId] = i
	}
	price := func(typeId int64) (float64, bool) {
		i, ok := index[typeId]
		if !ok || list[i].SellPrice <= 0 {
			return 0, false
		}
		return list[i].SellPrice, true
	}
	worth := func(quantities map[int64]int64, scale float64) (float64, bool) {
		var total float64
		for typeId, quantity := range quantities {
			p, ok := price(typeId)
			if !ok {
				return 0, false
			}
			total += float64(quantity) * p
		}
		return total * scale, len(quantities) > 0
	}
	set := func(typeId int64, value float64, floor bool) {
		value = math.Round(value*100) / 100
		if i, ok := index[typeId]; ok {
			if !floor || value > list[i].SellPrice {
				list[i].SellPrice = value
			}
			return
		}
		index[typeId] = len(list)
		list = append(list, Price{TypeId: typeId, SellPrice: value})
	}

	// Inputs are read before any product is changed, so the order the
	// formulas are gone through doesn't matter.
	costs := map[int64]float64{}
	for product, reaction := range intermediates {
		if reaction.Quantity <= 0 {
			continue
		}
		if cost, ok := worth(reaction.Inputs, reactionFeeMarkup/float64(reaction.Quantity)); ok {
			costs[product] = cost
		}
	}
	for product, cost := range costs {
		set(product, cost, true)
	}

	values := map[int64]float64{}
	for product, materials := range unrefined {
		if value, ok := worth(materials, UnrefinedYield); ok {
			values[product] = value
		}
	}
	for product, value := range values {
		set(product, value, false)
	}

	slices.SortFunc(list, func(a, b Price) int { return cmp.Compare(a.TypeId, b.TypeId) })
	return list
}

// ReactionChanges works out, for one day's saved prices, which reaction
// products ValueReactions would price differently: their new prices, and
// new entries for products that had no price. saved isn't changed.
func ReactionChanges(saved []Price, intermediates map[int64]Reaction, unrefined map[int64]map[int64]int64) []Price {
	before := make(map[int64]float64, len(saved))
	for _, p := range saved {
		before[p.TypeId] = p.SellPrice
	}
	var changes []Price
	for _, p := range ValueReactions(slices.Clone(saved), intermediates, unrefined) {
		if old, ok := before[p.TypeId]; !ok || old != p.SellPrice {
			changes = append(changes, p)
		}
	}
	return changes
}
