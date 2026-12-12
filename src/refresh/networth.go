package refresh

import (
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/worth"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
)

// TakeSnapshots records, for the hour of now, what every character and
// corporation with a saved wallet or assets holds, from what the refresh
// saved: no ESI calls. They make the net worth graph on My Worth. Running
// manufacturing and reaction jobs count as Active Industry of the character
// who installed them, corporation jobs included.
func (r *Refresher) TakeSnapshots(ctx context.Context, now time.Time) error {
	owners, err := db.LoadHoldingOwners(ctx)
	if err != nil {
		return err
	}
	industry, err := ActiveIndustry(ctx, nil)
	if err != nil {
		return err
	}
	for installerID := range industry {
		if !slices.ContainsFunc(owners, func(o db.HoldingOwner) bool { return o.ID == installerID }) {
			owners = append(owners, db.HoldingOwner{ID: installerID, Type: "character"})
		}
	}
	takenAt := now.UTC().Truncate(time.Hour)
	for _, owner := range owners {
		liquid, quantities, err := db.LoadHoldings(ctx, []int64{owner.ID})
		if err != nil {
			return fmt.Errorf("holdings of %d: %w", owner.ID, err)
		}
		outputs := industry[owner.ID]
		typeIDs := slices.Concat(slices.Collect(maps.Keys(quantities)), slices.Collect(maps.Keys(outputs)))
		prices, err := db.LoadLatestJitaPrices(ctx, typeIDs)
		if err != nil {
			return err
		}
		assets, plex, unpriced := worth.ValueHoldings(quantities, prices)
		active, unpricedOutputs := worth.ValueOutputs(outputs, prices)
		split := worth.Split{Liquid: liquid, Assets: assets, Plex: plex, Industry: active}
		unpriced += unpricedOutputs
		if err := db.SaveNetworthSnapshot(ctx, owner, takenAt, split, unpriced); err != nil {
			return err
		}
	}
	return nil
}
