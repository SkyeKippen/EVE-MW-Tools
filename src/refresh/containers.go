package refresh

import (
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/esi"
	"MeadowWorksTools/src/sde"
	"context"
	"time"
)

// ScopeCorporationDivisions lets the refresh read a corporation's hangar
// division names, so stockpiles narrowed to a division can name it.
const ScopeCorporationDivisions = "esi-corporations.read_divisions.v1"

// assetNamesFunc is GetCharacterAssetNames or GetCorporationAssetNames.
type assetNamesFunc func(ctx context.Context, ownerID int64, itemIDs []int64, accessToken string) ([]esi.AssetName, error)

// containerIDs lists the owner's assembled cargo containers, the only items
// whose names stockpiles use. ESI refuses a names request with any item
// that isn't a singleton.
func containerIDs(assets []esi.Asset) []int64 {
	var ids []int64
	for _, asset := range assets {
		if asset.IsSingleton && sde.IsContainer(asset.TypeId) {
			ids = append(ids, asset.ItemId)
		}
	}
	return ids
}

// sdeWait is how long saving container names waits for the SDE, which
// tells containers apart. The refresh right after the server starts runs
// while the SDE is still loading, and skipping the names then would leave
// them missing until the next hourly refresh.
var sdeWait = 5 * time.Minute

// saveContainerNames saves the names the owner gave the cargo containers
// among assets, their whole asset list just saved. It does nothing when
// the assets couldn't be read, so the names saved last time stay, and
// fails when the SDE still isn't loaded after sdeWait.
func saveContainerNames(ctx context.Context, ownerID int64, assets []esi.Asset, accessToken string, lookUp assetNamesFunc) error {
	if assets == nil {
		return nil
	}
	if !sde.WaitLoaded(ctx, sdeWait) {
		return sde.ErrNotLoaded
	}
	ids := containerIDs(assets)
	var names []esi.AssetName
	if len(ids) > 0 {
		var err error
		if names, err = lookUp(ctx, ownerID, ids, accessToken); err != nil {
			return err
		}
	}
	return db.ReplaceAssetNames(ctx, ownerID, names)
}

// saveCorporationName saves the corporation's name, which needs no scope.
func (r *Refresher) saveCorporationName(ctx context.Context, corporationID int64) error {
	names, err := r.ESI.GetNames(ctx, []int64{corporationID})
	if err != nil {
		return err
	}
	if name, ok := names[corporationID]; ok {
		return db.SaveCorporationName(ctx, corporationID, name)
	}
	return nil
}

// divisionNames lists the hangar division names 1 to 7, "" for a default
// name.
func divisionNames(divisions esi.CorporationDivisions) []string {
	names := make([]string, 7)
	for _, d := range divisions.Hangar {
		if d.Division >= 1 && d.Division <= len(names) {
			names[d.Division-1] = d.Name
		}
	}
	return names
}
