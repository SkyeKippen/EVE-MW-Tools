package db

import (
	"MeadowWorksTools/src/places"
	"MeadowWorksTools/src/stockpile"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ListStockpiles returns the user's stockpiles with their items, sorted by
// name.
func ListStockpiles(ctx context.Context, userID int64) ([]stockpile.Stockpile, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT stockpile_id, name, created_by_name, coalesce(place_id, 0), coalesce(solar_system_id, 0),
			coalesce(container_kind, ''), coalesce(container_owner_id, 0), coalesce(container_item_id, 0),
			coalesce(container_division, 0), container_label,
			coalesce(source_stockpile_id, 0), source_percent, me_tech1, me_tech2, me_faction, rig
		FROM lifetime_indy.stockpiles
		WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	var placeIDs, systemIDs []int64
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stockpile.Stockpile, error) {
		var s stockpile.Stockpile
		var c stockpile.Container
		var g stockpile.Generation
		err := row.Scan(&s.StockpileId, &s.Name, &s.CreatedByName, &s.Place.LocationID, &s.System.ID,
			&c.Kind, &c.OwnerID, &c.ItemID, &c.Division, &c.Label,
			&g.SourceID, &g.Percent, &g.METech1, &g.METech2, &g.MEFaction, &g.Rig)
		if c.Kind != "" {
			s.Container = &c
		}
		if g.SourceID != 0 {
			s.Generation = &g
		}
		s.SystemWide = s.System.ID != 0
		if s.SystemWide {
			systemIDs = append(systemIDs, s.System.ID)
		} else {
			placeIDs = append(placeIDs, s.Place.LocationID)
		}
		return s, err
	})
	if err != nil {
		return nil, err
	}
	saved, err := LoadPlaces(ctx, placeIDs)
	if err != nil {
		return nil, err
	}
	systems, err := LoadSystems(ctx, systemIDs)
	if err != nil {
		return nil, err
	}
	for i := range list {
		s := &list[i]
		if s.SystemWide {
			id := s.System.ID
			s.System = systems[id]
			s.System.ID = id // kept even if the system has no saved places left
			continue
		}
		s.Place = saved[s.Place.LocationID]
		s.System = places.System{ID: s.Place.SystemID, Name: s.Place.System, Region: s.Place.Region}
	}

	rows, err = conn.Query(ctx,
		`SELECT i.stockpile_id, i.stockpile_item_id, i.type_id, i.name, i.kind, i.quantity
		FROM lifetime_indy.stockpile_items i
		JOIN lifetime_indy.stockpiles s USING (stockpile_id)
		WHERE s.user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	itemsByStockpile := map[int64][]stockpile.Item{}
	var stockpileID int64
	var item stockpile.Item
	_, err = pgx.ForEachRow(rows, []any{&stockpileID, &item.StockpileItemId, &item.TypeId, &item.Name, &item.Kind, &item.Quantity}, func() error {
		itemsByStockpile[stockpileID] = append(itemsByStockpile[stockpileID], item)
		return nil
	})
	if err != nil {
		return nil, err
	}

	for i := range list {
		items := itemsByStockpile[list[i].StockpileId]
		slices.SortFunc(items, func(a, b stockpile.Item) int { return stockpile.Compare(a.Name, b.Name) })
		list[i].Items = items
	}
	slices.SortFunc(list, func(a, b stockpile.Stockpile) int { return stockpile.Compare(a.Name, b.Name) })
	return list, nil
}

// CreateStockpile makes a stockpile for the user at a saved place, counting
// only the container there unless it's nil, and returns its ID. It's
// stockpile.ErrNotFound when the place isn't saved.
func CreateStockpile(ctx context.Context, userID int64, name string, placeID int64, c *stockpile.Container, createdByID int64, createdByName string) (int64, error) {
	conn, err := connectDB()
	if err != nil {
		return 0, err
	}
	kind, owner, item, division, label := containerColumns(c)
	var id int64
	err = conn.QueryRow(ctx,
		`INSERT INTO lifetime_indy.stockpiles (user_id, name, place_id, created_by_character_id, created_by_name,
			container_kind, container_owner_id, container_item_id, container_division, container_label)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING stockpile_id`, userID, name, placeID, createdByID, createdByName,
		kind, owner, item, division, label).Scan(&id)
	if isForeignKeyViolation(err) {
		return 0, stockpile.ErrNotFound
	}
	return id, err
}

// CreateSystemStockpile makes a system-wide stockpile for the user, and
// returns its ID. It's stockpile.ErrNotFound when no saved place is in the
// system.
func CreateSystemStockpile(ctx context.Context, userID int64, name string, systemID, createdByID int64, createdByName string) (int64, error) {
	conn, err := connectDB()
	if err != nil {
		return 0, err
	}
	var id int64
	err = conn.QueryRow(ctx,
		`INSERT INTO lifetime_indy.stockpiles (user_id, name, solar_system_id, created_by_character_id, created_by_name)
		SELECT $1, $2, $3, $4, $5
		WHERE EXISTS (SELECT 1 FROM lifetime_indy.places WHERE solar_system_id = $3)
		RETURNING stockpile_id`, userID, name, systemID, createdByID, createdByName).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, stockpile.ErrNotFound
	}
	return id, err
}

// MakeStockpileSystemWide turns one of the user's stockpiles at a place
// into one counting its whole system, keeping its items and dropping any
// container it was narrowed to. It's
// stockpile.ErrNotFound when the stockpile isn't the user's, is already
// system-wide, or its place's system isn't known yet.
func MakeStockpileSystemWide(ctx context.Context, userID, stockpileID int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	tag, err := conn.Exec(ctx,
		`UPDATE lifetime_indy.stockpiles s SET solar_system_id = p.solar_system_id, place_id = NULL,
			container_kind = NULL, container_owner_id = NULL, container_item_id = NULL, container_division = NULL,
			container_label = ''
		FROM lifetime_indy.places p
		WHERE p.location_id = s.place_id AND p.solar_system_id IS NOT NULL
			AND s.stockpile_id = $1 AND s.user_id = $2`, stockpileID, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return stockpile.ErrNotFound
	}
	return err
}

// MergeStockpile moves every item of one of the user's stockpiles into
// another of theirs, then deletes it. An item both have is wanted in the
// sum of both quantities. It's stockpile.ErrNotFound when either isn't the
// user's, or they're the same one.
func MergeStockpile(ctx context.Context, userID, fromID, intoID int64) error {
	if fromID == intoID {
		return stockpile.ErrNotFound
	}
	conn, err := connectDB()
	if err != nil {
		return err
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var owned int
	err = tx.QueryRow(ctx,
		`SELECT count(*) FROM lifetime_indy.stockpiles WHERE user_id = $1 AND stockpile_id IN ($2, $3)`,
		userID, fromID, intoID).Scan(&owned)
	if err != nil {
		return err
	}
	if owned != 2 {
		return stockpile.ErrNotFound
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO lifetime_indy.stockpile_items AS i (stockpile_id, type_id, name, kind, quantity)
		SELECT $2, type_id, name, kind, quantity FROM lifetime_indy.stockpile_items WHERE stockpile_id = $1
		ON CONFLICT (stockpile_id, type_id, kind)
		DO UPDATE SET quantity = least(i.quantity + excluded.quantity, $3)`,
		fromID, intoID, stockpile.MaxQuantity)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM lifetime_indy.stockpiles WHERE stockpile_id = $1`, fromID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetStockpileGeneration makes one of the user's stockpiles generate its
// items from another of theirs, with g's settings, or with g nil stops it
// generating, keeping only its saved items. It's stockpile.ErrNotFound when
// either stockpile isn't the user's. It doesn't check for loops.
func SetStockpileGeneration(ctx context.Context, userID, stockpileID int64, g *stockpile.Generation) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	if g == nil {
		_, err = conn.Exec(ctx,
			`UPDATE lifetime_indy.stockpiles SET source_stockpile_id = NULL WHERE stockpile_id = $1 AND user_id = $2`,
			stockpileID, userID)
		return err
	}
	tag, err := conn.Exec(ctx,
		`UPDATE lifetime_indy.stockpiles s SET source_stockpile_id = src.stockpile_id, source_percent = $4,
			me_tech1 = $5, me_tech2 = $6, me_faction = $7, rig = $8
		FROM lifetime_indy.stockpiles src
		WHERE s.stockpile_id = $1 AND s.user_id = $2 AND src.stockpile_id = $3 AND src.user_id = $2
			AND src.stockpile_id <> s.stockpile_id`,
		stockpileID, userID, g.SourceID, g.Percent, g.METech1, g.METech2, g.MEFaction, g.Rig)
	if err == nil && tag.RowsAffected() == 0 {
		return stockpile.ErrNotFound
	}
	return err
}

// RenameStockpile changes the name of one of the user's stockpiles.
func RenameStockpile(ctx context.Context, userID, stockpileID int64, name string) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx,
		`UPDATE lifetime_indy.stockpiles SET name = $3 WHERE stockpile_id = $1 AND user_id = $2`,
		stockpileID, userID, name)
	return err
}

// MoveStockpile moves one of the user's stockpiles to a saved place,
// counting only the container there unless it's nil. It's
// stockpile.ErrNotFound when the place isn't saved.
func MoveStockpile(ctx context.Context, userID, stockpileID, placeID int64, c *stockpile.Container) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	kind, owner, item, division, label := containerColumns(c)
	_, err = conn.Exec(ctx,
		`UPDATE lifetime_indy.stockpiles SET place_id = $3, solar_system_id = NULL,
			container_kind = $4, container_owner_id = $5, container_item_id = $6, container_division = $7,
			container_label = $8
		WHERE stockpile_id = $1 AND user_id = $2`,
		stockpileID, userID, placeID, kind, owner, item, division, label)
	if isForeignKeyViolation(err) {
		return stockpile.ErrNotFound
	}
	return err
}

// MoveStockpileToSystem makes one of the user's stockpiles count a whole
// solar system. It's stockpile.ErrNotFound when no saved place is in the
// system.
func MoveStockpileToSystem(ctx context.Context, userID, stockpileID, systemID int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	tag, err := conn.Exec(ctx,
		`UPDATE lifetime_indy.stockpiles SET solar_system_id = $3, place_id = NULL,
			container_kind = NULL, container_owner_id = NULL, container_item_id = NULL, container_division = NULL,
			container_label = ''
		WHERE stockpile_id = $1 AND user_id = $2
			AND EXISTS (SELECT 1 FROM lifetime_indy.places WHERE solar_system_id = $3)`,
		stockpileID, userID, systemID)
	if err == nil && tag.RowsAffected() == 0 {
		return stockpile.ErrNotFound
	}
	return err
}

// DeleteStockpile deletes one of the user's stockpiles and its items.
func DeleteStockpile(ctx context.Context, userID, stockpileID int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx,
		`DELETE FROM lifetime_indy.stockpiles WHERE stockpile_id = $1 AND user_id = $2`, stockpileID, userID)
	return err
}

// SetStockpileItem adds the item to one of the user's stockpiles, or changes
// the wanted quantity if the stockpile already has it as the same kind. It's
// stockpile.ErrNotFound when the stockpile isn't the user's.
func SetStockpileItem(ctx context.Context, userID, stockpileID int64, item stockpile.Item) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	tag, err := conn.Exec(ctx,
		`INSERT INTO lifetime_indy.stockpile_items (stockpile_id, type_id, name, kind, quantity)
		SELECT stockpile_id, $3, $4, $5, $6 FROM lifetime_indy.stockpiles WHERE stockpile_id = $1 AND user_id = $2
		ON CONFLICT (stockpile_id, type_id, kind) DO UPDATE SET quantity = excluded.quantity, name = excluded.name`,
		stockpileID, userID, item.TypeId, item.Name, item.Kind, item.Quantity)
	if err == nil && tag.RowsAffected() == 0 {
		return stockpile.ErrNotFound
	}
	return err
}

// RemoveStockpileItem removes an item from one of the user's stockpiles.
func RemoveStockpileItem(ctx context.Context, userID, stockpileID, stockpileItemID int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx,
		`DELETE FROM lifetime_indy.stockpile_items i USING lifetime_indy.stockpiles s
		WHERE i.stockpile_id = s.stockpile_id AND s.user_id = $1 AND s.stockpile_id = $2 AND i.stockpile_item_id = $3`,
		userID, stockpileID, stockpileItemID)
	return err
}

type (
	PlaceType     = stockpile.PlaceType
	BlueprintRuns = stockpile.BlueprintRuns
)

// LoadStockAtPlaces counts the owners' saved items of each type at each of
// placeIDs. Items in containers and ship holds count; modules fitted to
// ships don't.
func LoadStockAtPlaces(ctx context.Context, ownerIDs, placeIDs []int64) (map[PlaceType]int64, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT place_id, type_id, sum(quantity)::bigint FROM lifetime_indy.assets
		WHERE owner_id = ANY($1) AND place_id = ANY($2) AND location_flag NOT LIKE '%Slot%'
		GROUP BY place_id, type_id`, ownerIDs, placeIDs)
	if err != nil {
		return nil, err
	}
	counts := map[PlaceType]int64{}
	var key PlaceType
	var quantity int64
	_, err = pgx.ForEachRow(rows, []any{&key.PlaceID, &key.TypeID, &quantity}, func() error {
		counts[key] = quantity
		return nil
	})
	return counts, err
}

// LoadBlueprintRunsAtPlaces totals the owners' saved blueprints of each type
// at each of placeIDs.
func LoadBlueprintRunsAtPlaces(ctx context.Context, ownerIDs, placeIDs []int64) (map[PlaceType]BlueprintRuns, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT place_id, type_id, coalesce(sum(runs) FILTER (WHERE quantity = -2), 0)::bigint, bool_or(quantity <> -2)
		FROM lifetime_indy.blueprints
		WHERE owner_id = ANY($1) AND place_id = ANY($2)
		GROUP BY place_id, type_id`, ownerIDs, placeIDs)
	if err != nil {
		return nil, err
	}
	runs := map[PlaceType]BlueprintRuns{}
	var key PlaceType
	var total BlueprintRuns
	_, err = pgx.ForEachRow(rows, []any{&key.PlaceID, &key.TypeID, &total.Runs, &total.BPO}, func() error {
		runs[key] = total
		return nil
	})
	return runs, err
}

// SavedOwnerData reports which of the owners have assets and blueprints
// saved, by owner type, so a page can say why a count is missing.
func SavedOwnerData(ctx context.Context, ownerIDs []int64) (assets, blueprints map[string]bool, err error) {
	conn, err := connectDB()
	if err != nil {
		return nil, nil, err
	}
	assets, blueprints = map[string]bool{}, map[string]bool{}
	rows, err := conn.Query(ctx,
		`SELECT 'assets', owner_type FROM lifetime_indy.assets WHERE owner_id = ANY($1) GROUP BY owner_type
		UNION ALL
		SELECT 'blueprints', owner_type FROM lifetime_indy.blueprints WHERE owner_id = ANY($1) GROUP BY owner_type`,
		ownerIDs)
	if err != nil {
		return nil, nil, err
	}
	var table, ownerType string
	_, err = pgx.ForEachRow(rows, []any{&table, &ownerType}, func() error {
		if table == "assets" {
			assets[ownerType] = true
		} else {
			blueprints[ownerType] = true
		}
		return nil
	})
	return assets, blueprints, err
}

// prefixed puts prefix before each of a comma-separated column list.
func prefixed(prefix, columns string) string {
	parts := strings.Split(columns, ",")
	for i, part := range parts {
		parts[i] = prefix + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
