package db

import (
	"MeadowWorksTools/src/prices"
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// LoadJitaPriceHistory returns every saved daily Jita sell price of the
// items as saved, without fixed prices applied, by day.
func LoadJitaPriceHistory(ctx context.Context, typeIDs []int64) (map[time.Time][]prices.Price, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT type_id, price_date, sell_price::float8, coalesce(min_price, 0)::float8, coalesce(volume, 0),
			coalesce(order_count, 0)
		FROM lifetime_indy.jita_sell_prices WHERE type_id = ANY($1) ORDER BY price_date, type_id`,
		typeIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := map[time.Time][]prices.Price{}
	for rows.Next() {
		var p prices.Price
		var day time.Time
		if err := rows.Scan(&p.TypeId, &day, &p.SellPrice, &p.MinPrice, &p.Volume, &p.OrderCount); err != nil {
			return nil, err
		}
		days[day] = append(days[day], p)
	}
	return days, rows.Err()
}

// SaveJitaPriceChanges sets the given days' Jita sell prices, all in one
// transaction. A type with no price saved that day is added with the
// order book details given; one that has a price keeps its order book
// details and only its sell price changes.
func SaveJitaPriceChanges(ctx context.Context, changes map[time.Time][]prices.Price) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		for day, list := range changes {
			for _, p := range list {
				batch.Queue(`INSERT INTO lifetime_indy.jita_sell_prices
					(type_id, price_date, sell_price, min_price, volume, order_count)
					VALUES ($1, $2, $3, $4, $5, $6)
					ON CONFLICT (type_id, price_date)
					DO UPDATE SET sell_price = excluded.sell_price, updated_at = now()`,
					p.TypeId, day, p.SellPrice, p.MinPrice, p.Volume, p.OrderCount)
			}
		}
		return tx.SendBatch(ctx, batch).Close()
	})
}

// LoadDeliveriesOfProducts returns the recorded jobs that made any of the
// items: JobID, ProductTypeID and CompletedDate only.
func LoadDeliveriesOfProducts(ctx context.Context, productIDs []int64) ([]DeliveredJob, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT job_id, product_type_id, completed_date FROM lifetime_indy.delivered_jobs
		WHERE product_type_id = ANY($1)`, productIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (DeliveredJob, error) {
		var job DeliveredJob
		err := row.Scan(&job.JobID, &job.ProductTypeID, &job.CompletedDate)
		return job, err
	})
}

// LoadJitaPriceDays returns every day with saved Jita sell prices, oldest
// first.
func LoadJitaPriceDays(ctx context.Context) ([]time.Time, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT DISTINCT price_date FROM lifetime_indy.jita_sell_prices ORDER BY price_date`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[time.Time])
}

// BackfillJitaPrices adds a Jita sell price for the type on each of the
// days, with no order book details since none were seen. Days that already
// have a price keep it.
func BackfillJitaPrices(ctx context.Context, typeID int64, byDay map[time.Time]float64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		for day, price := range byDay {
			batch.Queue(`INSERT INTO lifetime_indy.jita_sell_prices (type_id, price_date, sell_price)
				VALUES ($1, $2, $3) ON CONFLICT (type_id, price_date) DO NOTHING`, typeID, day, price)
		}
		return tx.SendBatch(ctx, batch).Close()
	})
}
