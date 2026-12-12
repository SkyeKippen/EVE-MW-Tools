// Package fixedprices applies the prices set on the Admin page over the
// daily Jita sell prices, for items such as Titans that rarely have a Jita
// price worth using.
//
// Each time a fixed price is set or removed, a Change is saved dated the day
// it was made. A fixed price wins over Jita from its day on, and a change
// never rewrites the past: a day before it keeps the Jita price it had, or,
// when the item had no Jita price then, takes the first fixed price, so
// something built before a price was set still gets a value.
package fixedprices

import (
	"MeadowWorksTools/src/mining"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Change is a fixed price set, or removed, from a day on.
type Change struct {
	TypeID int64
	From   time.Time // the UTC day it applies from
	Price  *float64  // nil when the fixed price was removed, back to Jita
	Note   string
	SetAt  time.Time
	SetBy  string // the character who set it
}

// ByType groups changes by item, oldest first.
func ByType(changes []Change) map[int64][]Change {
	grouped := map[int64][]Change{}
	for _, change := range changes {
		grouped[change.TypeID] = append(grouped[change.TypeID], change)
	}
	for _, list := range grouped {
		sort.SliceStable(list, func(i, j int) bool { return list[i].From.Before(list[j].From) })
	}
	return grouped
}

// Current returns each item's fixed price in force now, leaving out items
// whose fixed price was removed.
func Current(changes []Change) []Change {
	var current []Change
	for _, list := range ByType(changes) {
		if last := list[len(list)-1]; last.Price != nil {
			current = append(current, last)
		}
	}
	sort.Slice(current, func(i, j int) bool { return current[i].TypeID < current[j].TypeID })
	return current
}

// Latest puts the fixed prices in force now over the latest Jita prices.
// jita is changed and returned.
func Latest(jita map[int64]float64, changes []Change) map[int64]float64 {
	if jita == nil {
		jita = map[int64]float64{}
	}
	for _, current := range Current(changes) {
		jita[current.TypeID] = *current.Price
	}
	return jita
}

// Book is a mining.PriceBook of daily Jita prices with fixed prices applied.
type Book struct {
	jita    mining.PriceBook
	changes map[int64][]Change
}

// NewBook applies the changes over the daily Jita prices. Jita prices saved
// on days a fixed price was in force are ignored.
func NewBook(jita mining.PriceBook, changes []Change) Book {
	book := Book{jita: mining.PriceBook{}, changes: ByType(changes)}
	for typeID, prices := range jita {
		list := book.changes[typeID]
		if len(list) == 0 {
			book.jita[typeID] = prices
			continue
		}
		var kept []mining.DatedPrice
		for _, price := range prices {
			if active := activeAt(list, price.Date); active == nil || active.Price == nil {
				kept = append(kept, price)
			}
		}
		if len(kept) > 0 {
			book.jita[typeID] = kept
		}
	}
	return book
}

// activeAt is the last change on or before date, or nil.
func activeAt(list []Change, date time.Time) *Change {
	var active *Change
	for i := range list {
		if list[i].From.After(date) {
			break
		}
		active = &list[i]
	}
	return active
}

// Closest returns the item's price on date: its fixed price when one was in
// force that day, else its Jita price on the closest day, else, for a day
// before any fixed price, its first fixed price. False when it has none.
func (book Book) Closest(typeID int64, date time.Time) (float64, bool) {
	list := book.changes[typeID]
	active := activeAt(list, date)
	if active != nil && active.Price != nil {
		return *active.Price, true
	}
	if price, ok := book.jita.Closest(typeID, date); ok {
		return price, true
	}
	if active == nil {
		for _, change := range list {
			if change.Price != nil {
				return *change.Price, true
			}
		}
	}
	return 0, false
}

// ParsePrice reads a price typed on the Admin page: a plain number, with or
// without commas or spaces, optionally ending in k, m, b or t (thousand,
// million, billion, trillion), e.g. "75b", "1.5 b" or "75,000,000,000".
func ParsePrice(text string) (float64, error) {
	s := strings.ToLower(strings.TrimSpace(text))
	s = strings.NewReplacer(",", "", " ", "", "_", "", "isk", "").Replace(s)
	multiplier := 1.0
	if n := len(s); n > 0 {
		switch s[n-1] {
		case 'k':
			multiplier = 1e3
		case 'm':
			multiplier = 1e6
		case 'b':
			multiplier = 1e9
		case 't':
			multiplier = 1e12
		}
		if multiplier != 1 {
			s = s[:n-1]
		}
	}
	value, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, errors.New("enter a price such as 75b, 750m or 75,000,000,000")
	}
	value *= multiplier
	if value <= 0 {
		return 0, errors.New("the price must be more than 0")
	}
	if value >= 1e18 {
		return 0, errors.New("that price is too big to save")
	}
	return math.Round(value*100) / 100, nil
}
