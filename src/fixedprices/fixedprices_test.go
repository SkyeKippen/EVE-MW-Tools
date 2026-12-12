package fixedprices

import (
	"MeadowWorksTools/src/mining"
	"testing"
	"time"
)

func day(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func p(v float64) *float64 { return &v }

const titan = 671

func TestBookClosest(t *testing.T) {
	jita := mining.PriceBook{
		titan: {{Date: day(1), Price: 10}, {Date: day(12), Price: 999}, {Date: day(25), Price: 30}},
		34:    {{Date: day(1), Price: 5}},
	}
	changes := []Change{
		{TypeID: titan, From: day(20), Price: nil},    // removed on the 20th
		{TypeID: titan, From: day(10), Price: p(100)}, // set on the 10th
		{TypeID: titan, From: day(15), Price: p(150)}, // changed on the 15th
	}
	book := NewBook(jita, changes)
	for d, want := range map[int]float64{
		1:  10, // before any fixed price: Jita
		5:  10,
		10: 100, // fixed price wins over Jita
		12: 100, // the Jita price of the 12th is ignored
		16: 150,
		19: 150,
		20: 30, // removed: back to Jita, the closest day outside the fixed days
		24: 30,
		28: 30,
	} {
		if got, ok := book.Closest(titan, day(d)); !ok || got != want {
			t.Errorf("day %d: got %v %v, want %v", d, got, ok, want)
		}
	}
	if got, _ := book.Closest(34, day(9)); got != 5 {
		t.Errorf("unfixed item: got %v, want 5", got)
	}
	if _, ok := book.Closest(35, day(9)); ok {
		t.Error("an item with no prices should have none")
	}
}

func TestBookFillsDaysBeforeWithNoJitaPrice(t *testing.T) {
	book := NewBook(mining.PriceBook{}, []Change{{TypeID: titan, From: day(10), Price: p(100)}})
	if got, ok := book.Closest(titan, day(3)); !ok || got != 100 {
		t.Errorf("got %v %v, want 100 for a titan built before its price was set", got, ok)
	}
	removed := NewBook(mining.PriceBook{}, []Change{
		{TypeID: titan, From: day(10), Price: p(100)}, {TypeID: titan, From: day(12), Price: nil}})
	if _, ok := removed.Closest(titan, day(14)); ok {
		t.Error("after removal with no Jita price it should have none")
	}
}

func TestLatest(t *testing.T) {
	jita := map[int64]float64{titan: 999, 34: 5, 3764: 7}
	got := Latest(jita, []Change{
		{TypeID: titan, From: day(10), Price: p(100)},
		{TypeID: 3764, From: day(10), Price: p(50)},
		{TypeID: 3764, From: day(11), Price: nil},
		{TypeID: 23919, From: day(10), Price: p(60)},
	})
	want := map[int64]float64{titan: 100, 34: 5, 3764: 7, 23919: 60}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("type %d: got %v, want %v", id, got[id], w)
		}
	}
}

func TestParsePrice(t *testing.T) {
	for text, want := range map[string]float64{
		"75b": 75e9, "1.5 B": 1.5e9, "750m": 750e6, "75,000,000,000": 75e9,
		"12k": 12000, "2t": 2e12, "1234.567": 1234.57, " 90 000 000 ISK ": 90e6,
	} {
		if got, err := ParsePrice(text); err != nil || got != want {
			t.Errorf("%q: got %v %v, want %v", text, got, err, want)
		}
	}
	for _, text := range []string{"", "b", "abc", "-5b", "0", "1e30", "NaN"} {
		if _, err := ParsePrice(text); err == nil {
			t.Errorf("%q: want an error", text)
		}
	}
}
