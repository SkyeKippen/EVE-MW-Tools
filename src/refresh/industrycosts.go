package refresh

import (
	"MeadowWorksTools/src/db"
	"context"
	"fmt"
	"log"
	"time"
)

// saveAdjustedPrices saves CCP's adjusted prices once a day, after
// downtime, for the Industry Calculator's job costs.
func (r *Refresher) saveAdjustedPrices(ctx context.Context) error {
	day := PriceDay(time.Now())
	latest, err := db.LatestAdjustedPriceDay(ctx)
	if err != nil || !latest.Before(day) {
		return err
	}
	adjusted, err := r.ESI.GetAdjustedPrices(ctx)
	if err != nil {
		return fmt.Errorf("fetching adjusted prices: %w", err)
	}
	if err := db.SaveAdjustedPrices(ctx, day, adjusted); err != nil {
		return fmt.Errorf("saving adjusted prices: %w", err)
	}
	log.Printf("refresh: saved the adjusted prices of %d types for %s", len(adjusted), day.Format(time.DateOnly))
	return nil
}

// saveCostIndices saves every solar system's industry cost indices, which
// ESI updates about once an hour.
func (r *Refresher) saveCostIndices(ctx context.Context) error {
	systems, err := r.ESI.GetIndustrySystems(ctx)
	if err != nil {
		return fmt.Errorf("fetching industry cost indices: %w", err)
	}
	if len(systems) == 0 {
		return nil
	}
	return db.SaveCostIndices(ctx, systems)
}
