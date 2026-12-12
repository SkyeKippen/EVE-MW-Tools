package db

import (
	"MeadowWorksTools/src/esi"
	"MeadowWorksTools/src/stockpile"
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ReplaceAssetNames swaps the owner's saved container names for the ones
// just fetched. Unnamed containers, which ESI calls "None", aren't saved.
func ReplaceAssetNames(ctx context.Context, ownerID int64, names []esi.AssetName) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())

	if _, err := tx.Exec(ctx, `DELETE FROM lifetime_indy.asset_names WHERE owner_id = $1`, ownerID); err != nil {
		return err
	}
	seen := map[int64]bool{}
	rows := [][]any{}
	for _, n := range names {
		name := strings.TrimSpace(n.Name)
		if name == "" || name == "None" || seen[n.ItemId] {
			continue
		}
		seen[n.ItemId] = true
		rows = append(rows, []any{ownerID, n.ItemId, name})
	}
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"lifetime_indy", "asset_names"},
		[]string{"owner_id", "item_id", "name"}, pgx.CopyFromRows(rows))
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SaveCorporationName saves the name of one of the users' corporations.
func SaveCorporationName(ctx context.Context, corporationID int64, name string) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx,
		`INSERT INTO lifetime_indy.corporations (corporation_id, name) VALUES ($1, $2)
		ON CONFLICT (corporation_id) DO UPDATE SET name = excluded.name, updated_at = now()`,
		corporationID, name)
	return err
}

// SaveCorporationDivisions saves the names of the corporation's hangar
// divisions, 1 to 7 in order, "" for a default name.
func SaveCorporationDivisions(ctx context.Context, corporationID int64, names []string) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx,
		`INSERT INTO lifetime_indy.corporations (corporation_id, hangar_divisions) VALUES ($1, $2)
		ON CONFLICT (corporation_id) DO UPDATE SET hangar_divisions = excluded.hangar_divisions, updated_at = now()`,
		corporationID, names)
	return err
}

// LoadContainerNames loads what containers are labelled with: the user's
// characters, the corporations among ownerIDs with their division names,
// and the names given to the owners' cans.
func LoadContainerNames(ctx context.Context, userID int64, ownerIDs []int64) (stockpile.Names, error) {
	names := stockpile.Names{Owners: map[int64]stockpile.Owner{}, Assets: map[int64]string{}}
	conn, err := connectDB()
	if err != nil {
		return names, err
	}
	rows, err := conn.Query(ctx,
		`SELECT character_id, character_name, false, '{}'::text[] FROM lifetime_indy.user_characters WHERE user_id = $1
		UNION ALL
		SELECT corporation_id, name, true, hangar_divisions FROM lifetime_indy.corporations WHERE corporation_id = ANY($2)`,
		userID, ownerIDs)
	if err != nil {
		return names, err
	}
	var owner stockpile.Owner
	_, err = pgx.ForEachRow(rows, []any{&owner.ID, &owner.Name, &owner.Corporation, &owner.Divisions}, func() error {
		names.Owners[owner.ID] = owner
		return nil
	})
	if err != nil {
		return names, err
	}
	rows, err = conn.Query(ctx,
		`SELECT item_id, name FROM lifetime_indy.asset_names WHERE owner_id = ANY($1)`, ownerIDs)
	if err != nil {
		return names, err
	}
	var itemID int64
	var name string
	_, err = pgx.ForEachRow(rows, []any{&itemID, &name}, func() error {
		names.Assets[itemID] = name
		return nil
	})
	return names, err
}

// LoadAssetsAtPlaces loads the owners' saved assets at each of placeIDs,
// by place, for finding containers and counting what's in them.
func LoadAssetsAtPlaces(ctx context.Context, ownerIDs, placeIDs []int64) (map[int64][]stockpile.Asset, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT place_id, owner_id, item_id, type_id, quantity, location_id, location_flag, is_singleton
		FROM lifetime_indy.assets WHERE owner_id = ANY($1) AND place_id = ANY($2)`, ownerIDs, placeIDs)
	if err != nil {
		return nil, err
	}
	byPlace := map[int64][]stockpile.Asset{}
	var placeID int64
	var a stockpile.Asset
	_, err = pgx.ForEachRow(rows, []any{&placeID, &a.OwnerID, &a.ItemID, &a.TypeID, &a.Quantity, &a.LocationID, &a.Flag, &a.Singleton}, func() error {
		byPlace[placeID] = append(byPlace[placeID], a)
		return nil
	})
	return byPlace, err
}

// LoadBlueprintsAtPlaces loads the owners' saved blueprints at each of
// placeIDs, by place.
func LoadBlueprintsAtPlaces(ctx context.Context, ownerIDs, placeIDs []int64) (map[int64][]stockpile.Blueprint, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT place_id, owner_id, item_id, type_id, location_id, quantity, runs
		FROM lifetime_indy.blueprints WHERE owner_id = ANY($1) AND place_id = ANY($2)`, ownerIDs, placeIDs)
	if err != nil {
		return nil, err
	}
	byPlace := map[int64][]stockpile.Blueprint{}
	var placeID int64
	var b stockpile.Blueprint
	_, err = pgx.ForEachRow(rows, []any{&placeID, &b.OwnerID, &b.ItemID, &b.TypeID, &b.LocationID, &b.Quantity, &b.Runs}, func() error {
		byPlace[placeID] = append(byPlace[placeID], b)
		return nil
	})
	return byPlace, err
}

// SetStockpileContainer narrows one of the user's stockpiles at a place to
// the container, or counts its whole place again when c is nil. It's
// stockpile.ErrNotFound when the stockpile isn't the user's or is
// system-wide.
func SetStockpileContainer(ctx context.Context, userID, stockpileID int64, c *stockpile.Container) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	kind, owner, item, division, label := containerColumns(c)
	tag, err := conn.Exec(ctx,
		`UPDATE lifetime_indy.stockpiles SET container_kind = $3, container_owner_id = $4, container_item_id = $5,
			container_division = $6, container_label = $7
		WHERE stockpile_id = $1 AND user_id = $2 AND place_id IS NOT NULL`,
		stockpileID, userID, kind, owner, item, division, label)
	if err == nil && tag.RowsAffected() == 0 {
		return stockpile.ErrNotFound
	}
	return err
}

// containerColumns is c as the stockpiles table's container columns, all
// NULL for nil.
func containerColumns(c *stockpile.Container) (kind, owner, item, division, label any) {
	if c == nil {
		return nil, nil, nil, nil, ""
	}
	return c.Kind, c.OwnerID, nullIfZero(c.ItemID), nullIfZero(int64(c.Division)), c.Label
}
