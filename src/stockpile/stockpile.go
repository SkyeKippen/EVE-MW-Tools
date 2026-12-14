// Package stockpile describes stockpiles: named groups of items, and
// blueprint runs, a user wants at one station or structure, or anywhere in
// one solar system. Each user has their own; db saves them.
package stockpile

import (
	"MeadowWorksTools/src/places"
	"errors"
	"slices"
	"strings"
	"unicode"
)

// Item kinds, stored in stockpile_items.kind.
const (
	KindItem          = "item"           // Quantity is how many of the item
	KindBlueprintRuns = "blueprint_runs" // Quantity is runs of the blueprint
)

// ErrNotFound means the stockpile or place doesn't exist, or isn't the
// user's.
var ErrNotFound = errors.New("stockpile: not found")

// Stockpile belongs to one user. It's at one place, or system-wide, when it
// counts every station and structure in System. One at a place can be
// narrowed to a single Container there.
type Stockpile struct {
	StockpileId   int64
	Name          string
	Place         places.Place  // zero for a system-wide stockpile
	System        places.System // the place's system, or the whole system
	SystemWide    bool
	Container     *Container // nil to count the whole place
	CreatedByName string
	Items         []Item      // sorted by name
	Generation    *Generation // nil unless its items are generated from another stockpile
}

// Where names the stockpile's place, or its system when it's system-wide.
func (s Stockpile) Where() string {
	if s.SystemWide {
		return s.System.Name
	}
	return s.Place.DisplayName()
}

// ContainerIDs lists the places of the stockpiles narrowed to a container,
// and those containers' owners, whose assets InContainer needs.
func ContainerIDs(list []Stockpile) (placeIDs, ownerIDs []int64) {
	for _, s := range list {
		if s.Container != nil {
			placeIDs = append(placeIDs, s.Place.LocationID)
			ownerIDs = append(ownerIDs, s.Container.OwnerID)
		}
	}
	slices.Sort(placeIDs)
	slices.Sort(ownerIDs)
	return slices.Compact(placeIDs), slices.Compact(ownerIDs)
}

type Item struct {
	StockpileItemId int64
	TypeId          int64
	Name            string
	Kind            string // KindItem or KindBlueprintRuns
	Quantity        int64
	// Generated items of a generated stockpile come from its source.
	// AutoQuantity is the generated amount; Quantity differs when a saved
	// item (StockpileItemId not 0) overrides it.
	Generated    bool
	AutoQuantity int64
}

// Overridden reports whether a generated item's amount was set by hand.
func (i Item) Overridden() bool {
	return i.Generated && i.StockpileItemId != 0
}

// MergeTargets lists, for each stockpile, the user's other stockpiles in the
// same solar system, which it could be merged into: system-wide ones first,
// then by name. Stockpiles whose system isn't known yet have none.
func MergeTargets(list []Stockpile) map[int64][]Stockpile {
	targets := map[int64][]Stockpile{}
	for _, s := range list {
		if s.System.ID == 0 {
			continue
		}
		for _, other := range list {
			if other.StockpileId != s.StockpileId && other.System.ID == s.System.ID {
				targets[s.StockpileId] = append(targets[s.StockpileId], other)
			}
		}
		slices.SortStableFunc(targets[s.StockpileId], func(a, b Stockpile) int {
			if a.SystemWide != b.SystemWide {
				if a.SystemWide {
					return -1
				}
				return 1
			}
			return Compare(a.Name, b.Name)
		})
	}
	return targets
}

// Less orders names alphanumerically, ignoring case and comparing runs of
// digits by value, so "Stockpile 2" comes before "Stockpile 10".
func Less(a, b string) bool {
	ar, br := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		if unicode.IsDigit(ar[i]) && unicode.IsDigit(br[j]) {
			si, sj := i, j
			for i < len(ar) && unicode.IsDigit(ar[i]) {
				i++
			}
			for j < len(br) && unicode.IsDigit(br[j]) {
				j++
			}
			na := strings.TrimLeft(string(ar[si:i]), "0")
			nb := strings.TrimLeft(string(br[sj:j]), "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if ar[i] != br[j] {
			return ar[i] < br[j]
		}
		i++
		j++
	}
	if len(ar)-i != len(br)-j {
		return len(ar)-i < len(br)-j
	}
	return a < b
}

// Compare is Less as a comparison, for slices.SortFunc.
func Compare(a, b string) int {
	switch {
	case Less(a, b):
		return -1
	case Less(b, a):
		return 1
	}
	return 0
}
