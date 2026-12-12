// Command revalue-reactions applies the reaction pricing rules (see
// prices.ValueReactions) to every day of Jita prices saved before they
// existed, and re-prices the delivered jobs that made those items.
//
// Run it from the repository root, like the app, so it finds config/.env
// and data/sde:
//
//	go run ./tools/revalue-reactions          # shows what would change
//	go run ./tools/revalue-reactions -apply   # saves it
//
// It overwrites the saved Jita sell price of intermediate and unrefined
// reaction products on past days; the Prices page's market data is not
// touched. Running it again changes nothing. Net worth snapshots already
// saved keep their totals.
package main

import (
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/prices"
	"MeadowWorksTools/src/refresh"
	"MeadowWorksTools/src/sde"
	"cmp"
	"context"
	"flag"
	"fmt"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/joho/godotenv"
)

func main() {
	apply := flag.Bool("apply", false, "save the changes; without it, only show them")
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
	intermediates, unrefined, err := refresh.ReactionValuing()
	if err != nil {
		log.Fatal(err)
	}
	var products, typeIDs []int64
	add := func(list *[]int64, typeID int64) {
		if !slices.Contains(*list, typeID) {
			*list = append(*list, typeID)
		}
	}
	for product, reaction := range intermediates {
		add(&products, product)
		for input := range reaction.Inputs {
			add(&typeIDs, input)
		}
	}
	for product, materials := range unrefined {
		add(&products, product)
		for material := range materials {
			add(&typeIDs, material)
		}
	}
	for _, product := range products {
		add(&typeIDs, product)
	}
	fmt.Printf("%d intermediate and %d unrefined reaction products\n", len(intermediates), len(unrefined))

	days, err := db.LoadJitaPriceHistory(ctx, typeIDs)
	if err != nil {
		log.Fatal(err)
	}
	changes := map[time.Time][]prices.Price{}
	perItem := map[int64]int{}
	latest := map[int64]string{}
	for _, day := range slices.SortedFunc(maps.Keys(days), time.Time.Compare) {
		saved := days[day]
		old := make(map[int64]float64, len(saved))
		for _, p := range saved {
			old[p.TypeId] = p.SellPrice
		}
		list := prices.ReactionChanges(saved, intermediates, unrefined)
		if len(list) == 0 {
			continue
		}
		changes[day] = list
		for _, p := range list {
			perItem[p.TypeId]++
			was := "no price"
			if price, ok := old[p.TypeId]; ok {
				was = fmt.Sprintf("%.2f", price)
			}
			latest[p.TypeId] = fmt.Sprintf("%s: %s -> %.2f", day.Format(time.DateOnly), was, p.SellPrice)
		}
	}
	fmt.Printf("%d of %d saved days change\n", len(changes), len(days))
	for _, typeID := range slices.SortedFunc(maps.Keys(perItem), func(a, b int64) int {
		return cmp.Compare(sde.TypeName(a), sde.TypeName(b))
	}) {
		fmt.Printf("  %-34s %4d days, latest %s\n", sde.TypeName(typeID), perItem[typeID], latest[typeID])
	}

	jobs, err := db.LoadDeliveriesOfProducts(ctx, products)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d delivered jobs made these items and will be re-priced\n", len(jobs))

	if !*apply {
		fmt.Println("\nNothing saved. Run again with -apply to save.")
		return
	}
	if err := db.SaveJitaPriceChanges(ctx, changes); err != nil {
		log.Fatalf("saving prices: %v", err)
	}
	fmt.Println("saved the new prices")

	// The same pricing as the hourly refresh: each job's items at their
	// price on the day it was delivered, or the closest day saved, with
	// fixed prices applied.
	book, err := db.LoadJitaSellPrices(ctx, products)
	if err != nil {
		log.Fatal(err)
	}
	unitPrices := map[int64]float64{}
	for _, job := range jobs {
		deliveredOn := job.CompletedDate.UTC().Truncate(24 * time.Hour)
		if price, ok := book.Closest(job.ProductTypeID, deliveredOn); ok {
			unitPrices[job.JobID] = price
		}
	}
	if err := db.SetDeliveryPrices(ctx, unitPrices); err != nil {
		log.Fatalf("re-pricing delivered jobs: %v", err)
	}
	fmt.Printf("re-priced %d delivered jobs\n", len(unitPrices))
}
