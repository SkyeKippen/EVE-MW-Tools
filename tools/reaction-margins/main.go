// Command reaction-margins reports how much value one run of each moon
// reaction adds: its product's worth minus what its inputs cost, and the
// average for intermediate reactions (moon materials into e.g. Dysporite)
// and for complex reactions (intermediates into composites, e.g. Ferrogel).
//
// Everything is valued the way the app values it: the latest saved Jita
// sell price, which already has the reaction pricing rules applied
// (prices.ValueReactions) and fixed prices from the Admin page on top. So
// an intermediate's product is worth at least its inputs plus 5%, and that
// floor is what a complex reaction's intermediate inputs cost too. The raw
// Jita 4-4 market price is shown beside it, without those rules.
//
// Run it from the repository root, like the app, so it finds config/.env
// and data/sde:
//
//	go run ./tools/reaction-margins
//
// With -live it fetches today's Jita order book from ESI and prices it the
// same way the daily refresh does, for when the database isn't reachable;
// fixed prices aren't applied then.
//
// It only reads.
package main

import (
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/esi"
	"MeadowWorksTools/src/prices"
	"MeadowWorksTools/src/refresh"
	"MeadowWorksTools/src/sde"
	"cmp"
	"context"
	"flag"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// The SDE groups of what the two kinds of moon reaction make.
const (
	intermediateGroup = 428 // Intermediate Materials, e.g. Dysporite
	compositeGroup    = 429 // Composite, e.g. Ferrogel
)

// reaction is one formula's run, valued.
type reaction struct {
	name     string
	product  int64
	quantity int64
	inputs   map[int64]int64
	// worth and cost by the app's prices; ok is false when something had
	// no price
	worth, cost float64
	ok          bool
	// the same by raw Jita market prices
	rawWorth, rawCost float64
	rawOK             bool
}

func main() {
	live := flag.Bool("live", false, "fetch today's Jita order book from ESI instead of reading the database")
	flag.Parse()
	log.SetFlags(0)
	if err := godotenv.Load("config/.env"); err != nil {
		log.Fatalf("loading config/.env (run this from the repository root): %v", err)
	}
	ctx := context.Background()
	sde.LoadInBackground()
	if !sde.WaitLoaded(ctx, 30*time.Minute) {
		log.Fatal("the SDE didn't load")
	}
	blueprints, err := sde.Blueprints()
	if err != nil {
		log.Fatal(err)
	}

	kinds := map[int64][]*reaction{}
	var typeIDs []int64
	for formulaID, blueprint := range blueprints {
		if len(blueprint.Reaction) != 1 || len(blueprint.ReactionInputs) == 0 {
			continue
		}
		if _, published := sde.Get(formulaID); !published {
			continue
		}
		for product, quantity := range blueprint.Reaction {
			group, _ := sde.GroupID(product)
			// Unrefined products (the alchemy formulas) share the
			// intermediates' group but are a different kind of reaction.
			if group != intermediateGroup && group != compositeGroup ||
				strings.HasPrefix(sde.TypeName(product), "Unrefined ") {
				continue
			}
			kinds[group] = append(kinds[group], &reaction{
				name: sde.TypeName(product), product: product, quantity: quantity, inputs: blueprint.ReactionInputs,
			})
			typeIDs = append(typeIDs, product)
			for input := range blueprint.ReactionInputs {
				typeIDs = append(typeIDs, input)
			}
		}
	}
	slices.Sort(typeIDs)
	typeIDs = slices.Compact(typeIDs)

	var appPrices, rawPrices map[int64]float64
	if *live {
		appPrices, rawPrices = livePrices(ctx)
		fmt.Println("Live Jita prices from ESI, with the reaction pricing rules applied (no fixed prices).")
	} else {
		appPrices, rawPrices = savedPrices(ctx, typeIDs)
	}
	fmt.Println("Value added is per run: product's worth minus inputs' cost (fuel blocks included).")

	value := func(book map[int64]float64, r *reaction) (worth, cost float64, ok bool) {
		price, found := book[r.product]
		if !found || price <= 0 {
			return 0, 0, false
		}
		for input, quantity := range r.inputs {
			p, found := book[input]
			if !found || p <= 0 {
				return 0, 0, false
			}
			cost += float64(quantity) * p
		}
		return float64(r.quantity) * price, cost, true
	}

	for _, kind := range []struct {
		group int64
		title string
	}{{intermediateGroup, "Intermediate reactions"}, {compositeGroup, "Complex reactions"}} {
		list := kinds[kind.group]
		for _, r := range list {
			r.worth, r.cost, r.ok = value(appPrices, r)
			r.rawWorth, r.rawCost, r.rawOK = value(rawPrices, r)
		}
		slices.SortFunc(list, func(a, b *reaction) int {
			return cmp.Compare(b.worth-b.cost, a.worth-a.cost)
		})
		fmt.Printf("\n%s (%d)\n", kind.title, len(list))
		fmt.Printf("  %-30s %14s %14s %14s %8s   %14s %8s\n",
			"Product", "Inputs", "Product", "Value added", "Margin", "Raw Jita added", "Margin")
		var sum, sumMargin, rawSum, rawSumMargin float64
		var n, rawN int
		for _, r := range list {
			line := fmt.Sprintf("  %-30s", fmt.Sprintf("%s x%d", r.name, r.quantity))
			if r.ok {
				added := r.worth - r.cost
				line += fmt.Sprintf(" %14s %14s %14s %7.1f%%", isk(r.cost), isk(r.worth), isk(added), 100*added/r.cost)
				sum += added
				sumMargin += added / r.cost
				n++
			} else {
				line += fmt.Sprintf(" %55s", "something has no price")
			}
			if r.rawOK {
				added := r.rawWorth - r.rawCost
				line += fmt.Sprintf("   %14s %7.1f%%", isk(added), 100*added/r.rawCost)
				rawSum += added
				rawSumMargin += added / r.rawCost
				rawN++
			} else {
				line += fmt.Sprintf("   %23s", "no market price")
			}
			fmt.Println(line)
		}
		if n > 0 {
			fmt.Printf("  Average of %d: %s added per run, %.1f%% margin\n", n, isk(sum/float64(n)), 100*sumMargin/float64(n))
		}
		if rawN > 0 {
			fmt.Printf("  By raw Jita prices, average of %d: %s added per run, %.1f%% margin\n",
				rawN, isk(rawSum/float64(rawN)), 100*rawSumMargin/float64(rawN))
		}
	}
}

// isk writes an amount in ISK with thousands separators and no decimals.
func isk(amount float64) string {
	s := fmt.Sprintf("%.0f", amount)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// savedPrices reads the app's prices for valuing the items now and their
// raw Jita 4-4 sell prices on the newest saved day.
func savedPrices(ctx context.Context, typeIDs []int64) (app, raw map[int64]float64) {
	app, err := db.LoadLatestJitaPrices(ctx, typeIDs)
	if err != nil {
		log.Fatal(err)
	}
	markets, err := db.LoadLatestMarketPrices(ctx, typeIDs)
	if err != nil {
		log.Fatal(err)
	}
	raw = map[int64]float64{}
	for typeID, p := range markets[prices.MarketJita] {
		if p.HasSell {
			raw[typeID] = p.Sell
		}
	}
	day, _ := db.LatestPriceDay(ctx)
	fmt.Printf("Saved prices of %s.\n", day.Format(time.DateOnly))
	return app, raw
}

// livePrices fetches Jita's order book and works out both sets of prices
// the way the daily refresh does (refresh.saveJitaAndPlex).
func livePrices(ctx context.Context) (app, raw map[int64]float64) {
	daily, err := prices.FetchDaily(ctx, &esi.Client{})
	if err != nil {
		log.Fatal(err)
	}
	intermediates, unrefined, err := refresh.ReactionValuing()
	if err != nil {
		log.Fatal(err)
	}
	app = map[int64]float64{}
	for _, p := range prices.ValueReactions(daily.JitaSellPrices(), intermediates, unrefined) {
		app[p.TypeId] = p.SellPrice
	}
	raw = map[int64]float64{}
	for _, p := range prices.Summarize(daily.Jita, daily.Averages) {
		if p.HasSell {
			raw[p.TypeId] = p.Sell
		}
	}
	return app, raw
}
