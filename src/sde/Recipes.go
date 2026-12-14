package sde

import "sort"

// Recipe is what one run of a blueprint or reaction formula makes and
// takes, before any material efficiency or structure bonus.
type Recipe struct {
	BlueprintID int64
	Reaction    bool            // a reaction formula, which has no material efficiency
	Product     int64           // the type it makes
	Units       int64           // how many one run makes
	Materials   map[int64]int64 // what one run takes, type ID to quantity
	MetaGroupID int64           // the product's meta group, e.g. 2 for Tech II; 0 for none
}

// Makers picks, for each product, the blueprint or reaction formula that
// makes it. When several do, a published one wins, then manufacturing over
// reactions, then the lowest type ID, so the choice is always the same.
func Makers(blueprints map[int64]Blueprint, published func(blueprintID int64) bool) map[int64]int64 {
	ids := make([]int64, 0, len(blueprints))
	for id := range blueprints {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	better := func(candidate, current int64) bool {
		if published(candidate) != published(current) {
			return published(candidate)
		}
		cm, rm := blueprints[candidate].Manufacturing != nil, blueprints[current].Manufacturing != nil
		if cm != rm {
			return cm
		}
		return false // ids are visited in order, so the current one is lower
	}
	makers := map[int64]int64{}
	for _, id := range ids {
		b := blueprints[id]
		for _, products := range []map[int64]int64{b.Manufacturing, b.Reaction} {
			for product := range products {
				if current, ok := makers[product]; !ok || better(id, current) {
					makers[product] = id
				}
			}
		}
	}
	return makers
}

// recipeOf builds the recipe of a blueprint, preferring manufacturing.
func (data *sdeData) recipeOf(blueprintID int64) (Recipe, bool) {
	b, ok := data.blueprints[blueprintID]
	if !ok {
		return Recipe{}, false
	}
	r := Recipe{BlueprintID: blueprintID}
	products, materials := b.Manufacturing, b.ManufacturingInputs
	if products == nil {
		r.Reaction = true
		products, materials = b.Reaction, b.ReactionInputs
	}
	if len(products) == 0 || len(materials) == 0 {
		return Recipe{}, false
	}
	for product, units := range products {
		if r.Product == 0 || product < r.Product {
			r.Product, r.Units = product, units
		}
	}
	r.Materials = materials
	r.MetaGroupID = data.metaGroups[r.Product]
	return r, r.Units > 0
}

// RecipeFor returns how the type is made, and false when nothing makes it
// (e.g. minerals, moon materials, planetary materials) or the SDE isn't
// loaded.
func RecipeFor(productID int64) (Recipe, bool) {
	mu.Lock()
	defer mu.Unlock()
	blueprintID, ok := loaded.makers[productID]
	if !ok {
		return Recipe{}, false
	}
	return loaded.recipeOf(blueprintID)
}

// BlueprintRecipe returns what one run of a blueprint or reaction formula
// makes and takes, and false when it's not one or the SDE isn't loaded.
func BlueprintRecipe(blueprintID int64) (Recipe, bool) {
	mu.Lock()
	defer mu.Unlock()
	return loaded.recipeOf(blueprintID)
}

// Loaded reports whether the SDE has been read.
func Loaded() bool {
	mu.Lock()
	defer mu.Unlock()
	return loadErr == nil
}
