package db

import (
	"MeadowWorksTools/src/fixedprices"
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// LoadFixedPriceChanges returns every fixed price set or removed on the
// Admin page for the items, or for every item when typeIDs is nil, oldest
// first.
func LoadFixedPriceChanges(ctx context.Context, typeIDs []int64) ([]fixedprices.Change, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT type_id, effective_from, price::float8, note, set_at, set_by
		FROM lifetime_indy.fixed_prices
		WHERE $1::bigint[] IS NULL OR type_id = ANY($1)
		ORDER BY effective_from, type_id`,
		typeIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (fixedprices.Change, error) {
		var change fixedprices.Change
		err := row.Scan(&change.TypeID, &change.From, &change.Price, &change.Note, &change.SetAt, &change.SetBy)
		return change, err
	})
}

// SaveFixedPrice sets an item's fixed price from day on, or removes it when
// price is nil. A second change on the same day replaces the first.
func SaveFixedPrice(ctx context.Context, typeID int64, day time.Time, price *float64, note, setBy string) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx,
		`INSERT INTO lifetime_indy.fixed_prices (type_id, effective_from, price, note, set_by)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (type_id, effective_from) DO UPDATE
		SET price = excluded.price, note = excluded.note, set_at = now(), set_by = excluded.set_by`,
		typeID, day, price, note, setBy)
	return err
}

// LoadLatestJitaPricesOnly returns each type's most recently saved Jita sell
// price, without fixed prices, for showing next to them on the Admin page.
func LoadLatestJitaPricesOnly(ctx context.Context, typeIDs []int64) (map[int64]float64, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT DISTINCT ON (type_id) type_id, sell_price::float8 FROM lifetime_indy.jita_sell_prices
		WHERE type_id = ANY($1) ORDER BY type_id, price_date DESC`,
		typeIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prices := map[int64]float64{}
	for rows.Next() {
		var typeID int64
		var price float64
		if err := rows.Scan(&typeID, &price); err != nil {
			return nil, err
		}
		prices[typeID] = price
	}
	return prices, rows.Err()
}
