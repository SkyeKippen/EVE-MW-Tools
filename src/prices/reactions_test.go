package prices

import (
	"slices"
	"testing"
)

func TestValueReactions(t *testing.T) {
	const (
		fuel, cadmium, caesium, mercury, dysprosium, hafnium = 1, 2, 3, 4, 5, 6
		cadmide, dysporite, ferrofluid                       = 10, 11, 12
		unrefinedDysporite, unrefinedFerrofluid              = 20, 21
	)
	list := []Price{
		{TypeId: fuel, SellPrice: 20000},
		{TypeId: cadmium, SellPrice: 1000},
		{TypeId: caesium, SellPrice: 500},
		{TypeId: mercury, SellPrice: 300},
		{TypeId: dysprosium, SellPrice: 2000},
		// hafnium has no price
		{TypeId: cadmide, SellPrice: 900, Volume: 5},    // cost floor is higher
		{TypeId: dysporite, SellPrice: 5000, Volume: 7}, // market is higher
		{TypeId: ferrofluid, SellPrice: 4000},           // an input has no price
		{TypeId: unrefinedDysporite, SellPrice: 99999},
	}
	intermediates := map[int64]Reaction{
		cadmide:    {Quantity: 200, Inputs: map[int64]int64{fuel: 5, cadmium: 100, caesium: 100}},
		dysporite:  {Quantity: 200, Inputs: map[int64]int64{fuel: 5, mercury: 100, dysprosium: 100}},
		ferrofluid: {Quantity: 200, Inputs: map[int64]int64{fuel: 5, hafnium: 100, dysprosium: 100}},
		30:         {Quantity: 200, Inputs: map[int64]int64{fuel: 5, cadmium: 100}}, // not on the market
	}
	unrefined := map[int64]map[int64]int64{
		unrefinedDysporite:  {mercury: 173, dysporite: 73},
		unrefinedFerrofluid: {hafnium: 173, ferrofluid: 73},
	}
	got := map[int64]Price{}
	for _, p := range ValueReactions(list, intermediates, unrefined) {
		got[p.TypeId] = p
	}

	// (5*20000 + 100*1000 + 100*500) / 200 * 1.05
	if p := got[cadmide]; p.SellPrice != 1312.5 || p.Volume != 5 {
		t.Errorf("cadmide = %+v, want the input cost 1312.5", p)
	}
	if p := got[dysporite]; p.SellPrice != 5000 {
		t.Errorf("dysporite = %+v, want its market price", p)
	}
	if p := got[ferrofluid]; p.SellPrice != 4000 {
		t.Errorf("ferrofluid = %+v, want its market price", p)
	}
	if p, ok := got[30]; !ok || p.SellPrice != (5*20000+100*1000)/200.0*1.05 {
		t.Errorf("unlisted product = %+v, %v", p, ok)
	}
	// 0.5 * (173*300 + 73*5000), with dysporite's market price
	if p := got[unrefinedDysporite]; p.SellPrice != 0.5*(173*300+73*5000) {
		t.Errorf("unrefined dysporite = %+v", p)
	}
	if p, ok := got[unrefinedFerrofluid]; ok {
		t.Errorf("unrefined ferrofluid = %+v, want no price (hafnium has none)", p)
	}
}

func TestValueReactionsUsesFlooredIntermediates(t *testing.T) {
	list := []Price{{TypeId: 1, SellPrice: 100}, {TypeId: 2, SellPrice: 1}}
	got := ValueReactions(list,
		map[int64]Reaction{2: {Quantity: 1, Inputs: map[int64]int64{1: 1}}},
		map[int64]map[int64]int64{3: {2: 10}})
	// 2 is floored at 105, so 3 is 0.5 * 10 * 105
	if len(got) != 3 || got[1].SellPrice != 105 || got[2].TypeId != 3 || got[2].SellPrice != 525 {
		t.Errorf("got %+v", got)
	}
}

func TestReactionChanges(t *testing.T) {
	saved := []Price{{TypeId: 1, SellPrice: 100}, {TypeId: 2, SellPrice: 1}, {TypeId: 4, SellPrice: 500}}
	intermediates := map[int64]Reaction{
		2: {Quantity: 1, Inputs: map[int64]int64{1: 1}},
		4: {Quantity: 1, Inputs: map[int64]int64{1: 1}}, // market is higher: unchanged
	}
	got := ReactionChanges(saved, intermediates, map[int64]map[int64]int64{3: {2: 10}})
	if len(got) != 2 || got[0].TypeId != 2 || got[0].SellPrice != 105 || got[1].TypeId != 3 || got[1].SellPrice != 525 {
		t.Errorf("got %+v", got)
	}
	if saved[1].SellPrice != 1 {
		t.Errorf("saved changed: %+v", saved)
	}
	// running it again on the new prices changes nothing
	again := append(slices.Clone(saved), got[1])
	again[1] = got[0]
	if more := ReactionChanges(again, intermediates, map[int64]map[int64]int64{3: {2: 10}}); len(more) != 0 {
		t.Errorf("second run changed %+v", more)
	}
}
