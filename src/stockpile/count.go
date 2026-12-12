package stockpile

import (
	"MeadowWorksTools/src/places"
	"fmt"
	"slices"
)

// PlaceType is one item type at one station or structure.
type PlaceType struct {
	PlaceID int64
	TypeID  int64
}

// BlueprintRuns is what's at a place of one blueprint: the runs left on its
// copies, and whether there's an original.
type BlueprintRuns struct {
	Runs int64 `json:"runs"`
	BPO  bool  `json:"bpo"`
}

// PlaceCount is how much of one stockpile item is at one place in a
// system-wide stockpile's system.
type PlaceCount struct {
	PlaceID int64         `json:"id"`
	Name    string        `json:"name"`
	Units   int64         `json:"units"` // items
	Runs    BlueprintRuns `json:"runs"`  // blueprint runs
}

// Counts is what's on hand of each stockpile item, keyed by Key.
type Counts struct {
	Units map[string]int64         // items
	Runs  map[string]BlueprintRuns // blueprint runs
	// Places breaks a system-wide stockpile's items down by station and
	// structure, leaving out places with none, most first.
	Places map[string][]PlaceCount
	// MissingContainers lists the stockpiles whose container isn't at their
	// place any more; their items count none.
	MissingContainers []int64
}

// Key identifies one item of one stockpile in Counts.
func Key(stockpileID, typeID int64) string {
	return fmt.Sprintf("%d-%d", stockpileID, typeID)
}

// PlaceIDs lists the places whose stock the stockpiles count: each one's
// place, or every place in its system, from inSystem (places by system ID).
func PlaceIDs(list []Stockpile, inSystem map[int64][]places.Place) []int64 {
	var ids []int64
	for _, s := range list {
		if s.Container != nil {
			continue // counted by InContainer
		}
		if !s.SystemWide {
			ids = append(ids, s.Place.LocationID)
			continue
		}
		for _, p := range inSystem[s.System.ID] {
			ids = append(ids, p.LocationID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Count picks out, for each item a stockpile wants, what's at its place, in
// its container, or added up over every place in its system for a
// system-wide one. stock and runs are what's at each place; inSystem is the
// places in each system; inContainer is what's in each container
// stockpile's container, by stockpile ID.
func Count(list []Stockpile, inSystem map[int64][]places.Place, stock map[PlaceType]int64, runs map[PlaceType]BlueprintRuns, inContainer map[int64]ContainerStock) Counts {
	c := Counts{Units: map[string]int64{}, Runs: map[string]BlueprintRuns{}, Places: map[string][]PlaceCount{}, MissingContainers: []int64{}}
	for _, s := range list {
		if s.Container != nil {
			found := inContainer[s.StockpileId]
			if !found.Found {
				c.MissingContainers = append(c.MissingContainers, s.StockpileId)
			}
			for _, item := range s.Items {
				key := Key(s.StockpileId, item.TypeId)
				if item.Kind == KindBlueprintRuns {
					c.Runs[key] = found.Runs[item.TypeId]
				} else {
					c.Units[key] = found.Units[item.TypeId]
				}
			}
			continue
		}
		for _, item := range s.Items {
			key := Key(s.StockpileId, item.TypeId)
			if !s.SystemWide {
				at := PlaceType{PlaceID: s.Place.LocationID, TypeID: item.TypeId}
				if item.Kind == KindBlueprintRuns {
					c.Runs[key] = runs[at]
				} else {
					c.Units[key] = stock[at]
				}
				continue
			}

			var total BlueprintRuns
			var units int64
			breakdown := []PlaceCount{}
			for _, p := range inSystem[s.System.ID] {
				at := PlaceType{PlaceID: p.LocationID, TypeID: item.TypeId}
				here := PlaceCount{PlaceID: p.LocationID, Name: p.DisplayName()}
				if item.Kind == KindBlueprintRuns {
					here.Runs = runs[at]
					if here.Runs.Runs == 0 && !here.Runs.BPO {
						continue
					}
					total.Runs += here.Runs.Runs
					total.BPO = total.BPO || here.Runs.BPO
				} else {
					here.Units = stock[at]
					if here.Units == 0 {
						continue
					}
					units += here.Units
				}
				breakdown = append(breakdown, here)
			}
			slices.SortFunc(breakdown, func(a, b PlaceCount) int {
				if a.Runs.BPO != b.Runs.BPO {
					if a.Runs.BPO {
						return -1
					}
					return 1
				}
				if d := (b.Units + b.Runs.Runs) - (a.Units + a.Runs.Runs); d != 0 {
					if d > 0 {
						return 1
					}
					return -1
				}
				return Compare(a.Name, b.Name)
			})
			if item.Kind == KindBlueprintRuns {
				c.Runs[key] = total
			} else {
				c.Units[key] = units
			}
			c.Places[key] = breakdown
		}
	}
	return c
}
