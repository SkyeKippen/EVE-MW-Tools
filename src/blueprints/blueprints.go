// Package blueprints lists the blueprints the hourly refresh saved for the
// My Blueprints and Corporation Blueprints pages, with identical ones in the
// same container added together.
package blueprints

import "sort"

// Saved is one blueprint, or a stack of unused originals, as the refresh
// saved it.
type Saved struct {
	OwnerID            int64
	ItemID             int64
	TypeID             int64
	LocationID         int64
	Flag               string
	Quantity           int64 // -1 an original, -2 a copy, above 0 a stack of originals
	Runs               int64 // runs left on a copy; -1 for an original
	MaterialEfficiency int
	TimeEfficiency     int
	PlaceID            int64 // the station or structure it's in, 0 when unknown
}

// IsCopy is true for a blueprint copy.
func (s Saved) IsCopy() bool {
	return s.Quantity == -2
}

// Count is how many blueprints the entry stands for: a stack's size, else 1.
func (s Saved) Count() int64 {
	if s.Quantity > 0 {
		return s.Quantity
	}
	return 1
}

// Row is one line of a blueprints page: identical blueprints of one owner
// in the same container.
type Row struct {
	TypeID             int64
	TypeName           string
	IsCopy             bool
	IsOriginal         bool // an original, or a reaction formula, which never runs out
	Runs               int64
	MaterialEfficiency int
	TimeEfficiency     int
	OwnerName          string
	Location           string
	Container          string
	Quantity           int64
	TotalRuns          int64 // Runs times Quantity; 0 for originals
}

// Group adds up rows that differ only in Quantity, fills in TotalRuns and
// sorts them by item, owner, location and container, then originals
// first, the most researched, and the most runs.
func Group(rows []Row) []Row {
	type key struct {
		typeID          int64
		isCopy, isOrig  bool
		runs            int64
		me, te          int
		owner, location string
		container       string
	}
	index := map[key]int{}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		k := key{r.TypeID, r.IsCopy, r.IsOriginal, r.Runs, r.MaterialEfficiency, r.TimeEfficiency, r.OwnerName, r.Location, r.Container}
		if i, ok := index[k]; ok {
			out[i].Quantity += r.Quantity
			continue
		}
		index[k] = len(out)
		out = append(out, r)
	}
	for i := range out {
		out[i].TotalRuns = 0
		if !out[i].IsOriginal {
			out[i].TotalRuns = out[i].Runs * out[i].Quantity
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.TypeName != b.TypeName:
			return a.TypeName < b.TypeName
		case a.OwnerName != b.OwnerName:
			return a.OwnerName < b.OwnerName
		case a.Location != b.Location:
			return a.Location < b.Location
		case a.Container != b.Container:
			return a.Container < b.Container
		case a.IsOriginal != b.IsOriginal:
			return a.IsOriginal
		case a.MaterialEfficiency != b.MaterialEfficiency:
			return a.MaterialEfficiency > b.MaterialEfficiency
		case a.TimeEfficiency != b.TimeEfficiency:
			return a.TimeEfficiency > b.TimeEfficiency
		default:
			return a.Runs > b.Runs
		}
	})
	return out
}
