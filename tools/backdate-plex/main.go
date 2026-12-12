// Command backdate-plex gives PLEX a Jita sell price on every day that has
// saved Jita prices but none for PLEX, since PLEX's prices started being
// saved later than the rest. Days before PLEX's first saved price take that
// oldest price; a day missing in between takes the price of the day before.
//
// Run it from the repository root, like the app, so it finds config/.env:
//
//	go run ./tools/backdate-plex          # shows what would be added
//	go run ./tools/backdate-plex -apply   # saves it
//
// It only adds prices, never changes a saved one, so running it again adds
// nothing. The Prices page's PLEX market history is not touched.
package main

import (
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/prices"
	"MeadowWorksTools/src/worth"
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
	apply := flag.Bool("apply", false, "save the prices; without it, only show them")
	flag.Parse()
	log.SetFlags(0)
	if err := godotenv.Load("config/.env"); err != nil {
		log.Fatalf("loading config/.env (run this from the repository root): %v", err)
	}
	ctx := context.Background()

	days, err := db.LoadJitaPriceDays(ctx)
	if err != nil {
		log.Fatal(err)
	}
	history, err := db.LoadJitaPriceHistory(ctx, []int64{worth.PlexTypeID})
	if err != nil {
		log.Fatal(err)
	}
	saved := map[time.Time]float64{}
	for day, list := range history {
		saved[day] = list[0].SellPrice
	}
	if len(saved) == 0 {
		log.Fatal("PLEX has no saved Jita price yet, so there's nothing to backdate from")
	}
	filled := prices.FillMissingDays(days, saved)
	fmt.Printf("PLEX has a price on %d of %d saved days\n", len(saved), len(days))
	if len(filled) == 0 {
		fmt.Println("no days to fill")
		return
	}
	filledDays := slices.SortedFunc(maps.Keys(filled), time.Time.Compare)
	fmt.Printf("%d days to fill, %s to %s:\n", len(filled),
		filledDays[0].Format(time.DateOnly), filledDays[len(filledDays)-1].Format(time.DateOnly))
	for _, day := range filledDays {
		fmt.Printf("  %s  %.2f\n", day.Format(time.DateOnly), filled[day])
	}

	if !*apply {
		fmt.Println("\nNothing saved. Run again with -apply to save.")
		return
	}
	if err := db.BackfillJitaPrices(ctx, worth.PlexTypeID, filled); err != nil {
		log.Fatalf("saving: %v", err)
	}
	fmt.Printf("saved PLEX prices for %d days\n", len(filled))
}
