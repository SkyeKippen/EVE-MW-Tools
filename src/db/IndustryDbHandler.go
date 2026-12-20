package db

import (
	"MeadowWorksTools/src/esi"
	"MeadowWorksTools/src/places"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// SaveAdjustedPrices replaces the saved adjusted prices with the day's.
func SaveAdjustedPrices(ctx context.Context, day time.Time, adjusted map[int64]float64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	type row struct {
		typeID int64
		price  float64
	}
	rows := make([]row, 0, len(adjusted))
	for typeID, price := range adjusted {
		rows = append(rows, row{typeID, price})
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM lifetime_indy.adjusted_prices`); err != nil {
			return err
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"lifetime_indy", "adjusted_prices"},
			[]string{"type_id", "adjusted_price", "price_date"},
			pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
				return []any{rows[i].typeID, rows[i].price, day}, nil
			}))
		return err
	})
}

// LatestAdjustedPriceDay returns the day the saved adjusted prices are
// from, or the zero time when none are saved.
func LatestAdjustedPriceDay(ctx context.Context) (time.Time, error) {
	conn, err := connectDB()
	if err != nil {
		return time.Time{}, err
	}
	var day *time.Time
	err = conn.QueryRow(ctx, `SELECT max(price_date) FROM lifetime_indy.adjusted_prices`).Scan(&day)
	if err != nil || day == nil {
		return time.Time{}, err
	}
	return *day, nil
}

// LoadAdjustedPrices returns the saved adjusted price of each of the types
// that has one.
func LoadAdjustedPrices(ctx context.Context, typeIDs []int64) (map[int64]float64, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT type_id, adjusted_price FROM lifetime_indy.adjusted_prices WHERE type_id = ANY($1)`, typeIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64]float64{}
	var typeID int64
	var price float64
	_, err = pgx.ForEachRow(rows, []any{&typeID, &price}, func() error {
		out[typeID] = price
		return nil
	})
	return out, err
}

// SaveCostIndices replaces the saved industry cost indices.
func SaveCostIndices(ctx context.Context, systems []esi.SystemCostIndices) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	var rows [][]any
	now := time.Now()
	for _, s := range systems {
		for activity, index := range s.Indices {
			rows = append(rows, []any{s.SolarSystemID, activity, index, now})
		}
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM lifetime_indy.industry_cost_indices`); err != nil {
			return err
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"lifetime_indy", "industry_cost_indices"},
			[]string{"solar_system_id", "activity", "cost_index", "updated_at"}, pgx.CopyFromRows(rows))
		return err
	})
}

// LoadCostIndices returns the saved cost indices of the systems, keyed by
// system and then activity.
func LoadCostIndices(ctx context.Context, systemIDs []int64) (map[int64]map[string]float64, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, `SELECT solar_system_id, activity, cost_index
		FROM lifetime_indy.industry_cost_indices WHERE solar_system_id = ANY($1)`, systemIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64]map[string]float64{}
	var systemID int64
	var activity string
	var index float64
	_, err = pgx.ForEachRow(rows, []any{&systemID, &activity, &index}, func() error {
		if out[systemID] == nil {
			out[systemID] = map[string]float64{}
		}
		out[systemID][activity] = index
		return nil
	})
	return out, err
}

// StructureSetup is the rigs and facility tax entered by hand for a
// station or structure, shared by every user. Tax is nil until someone sets
// it.
type StructureSetup struct {
	Rigs []int64
	Tax  *float64
}

// LoadStructureSetups returns the shared setups of the places that have one.
func LoadStructureSetups(ctx context.Context, locationIDs []int64) (map[int64]StructureSetup, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, `SELECT location_id, rig_type_ids, tax_percent
		FROM lifetime_indy.structure_setups WHERE location_id = ANY($1)`, locationIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64]StructureSetup{}
	var id int64
	var s StructureSetup
	_, err = pgx.ForEachRow(rows, []any{&id, &s.Rigs, &s.Tax}, func() error {
		out[id] = s
		s = StructureSetup{}
		return nil
	})
	return out, err
}

// SaveStructureRigs sets the shared hand-entered rigs of a place.
func SaveStructureRigs(ctx context.Context, locationID int64, rigs []int64, userID int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	if rigs == nil {
		rigs = []int64{}
	}
	_, err = conn.Exec(ctx, `INSERT INTO lifetime_indy.structure_setups (location_id, rig_type_ids, updated_by)
		VALUES ($1, $2, $3) ON CONFLICT (location_id) DO UPDATE
		SET rig_type_ids = excluded.rig_type_ids, updated_by = excluded.updated_by, updated_at = now()`,
		locationID, rigs, userID)
	return err
}

// SaveStructureTax sets the shared facility tax of a place, in percent.
func SaveStructureTax(ctx context.Context, locationID int64, tax float64, userID int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, `INSERT INTO lifetime_indy.structure_setups (location_id, tax_percent, updated_by)
		VALUES ($1, $2, $3) ON CONFLICT (location_id) DO UPDATE
		SET tax_percent = excluded.tax_percent, updated_by = excluded.updated_by, updated_at = now()`,
		locationID, tax, userID)
	return err
}

// LoadUserStructureRigs returns the user's own rigs for the places they
// changed from what ESI shows.
func LoadUserStructureRigs(ctx context.Context, userID int64, locationIDs []int64) (map[int64][]int64, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, `SELECT location_id, rig_type_ids FROM lifetime_indy.user_structure_rigs
		WHERE user_id = $1 AND location_id = ANY($2)`, userID, locationIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64][]int64{}
	var id int64
	var rigs []int64
	_, err = pgx.ForEachRow(rows, []any{&id, &rigs}, func() error {
		out[id] = rigs
		rigs = nil
		return nil
	})
	return out, err
}

// SaveUserStructureRigs sets the user's own rigs for a place.
func SaveUserStructureRigs(ctx context.Context, userID, locationID int64, rigs []int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	if rigs == nil {
		rigs = []int64{}
	}
	_, err = conn.Exec(ctx, `INSERT INTO lifetime_indy.user_structure_rigs (user_id, location_id, rig_type_ids)
		VALUES ($1, $2, $3) ON CONFLICT (user_id, location_id) DO UPDATE
		SET rig_type_ids = excluded.rig_type_ids, updated_at = now()`, userID, locationID, rigs)
	return err
}

// DeleteUserStructureRigs drops the user's own rigs for a place, so it uses
// the real ones again.
func DeleteUserStructureRigs(ctx context.Context, userID, locationID int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, `DELETE FROM lifetime_indy.user_structure_rigs WHERE user_id = $1 AND location_id = $2`,
		userID, locationID)
	return err
}

// LoadFittedRigs returns the rigs ESI shows fitted to each structure, from
// the assets of the corporation that owns it; structures no user's
// corporation assets cover aren't in it.
func LoadFittedRigs(ctx context.Context, locationIDs []int64) (map[int64][]int64, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, `SELECT DISTINCT ON (location_id, location_flag) location_id, type_id
		FROM lifetime_indy.assets
		WHERE location_id = ANY($1) AND owner_type = 'corporation' AND location_flag LIKE 'RigSlot%'
		ORDER BY location_id, location_flag, updated_at DESC`, locationIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64][]int64{}
	var id, typeID int64
	_, err = pgx.ForEachRow(rows, []any{&id, &typeID}, func() error {
		out[id] = append(out[id], typeID)
		return nil
	})
	return out, err
}

// ListOwnerPlaces returns up to limit named stations and structures where
// the owners have something, by name.
func ListOwnerPlaces(ctx context.Context, ownerIDs []int64, limit int) ([]places.Place, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT `+placeColumns+` FROM lifetime_indy.places
		WHERE location_id IN (`+placeCandidates+`) AND name <> ''
		ORDER BY lower(name) LIMIT $2`, ownerIDs, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPlace)
}

// LoadIndustrySettings returns the user's saved calculator settings as
// JSON, or nil when they have none.
func LoadIndustrySettings(ctx context.Context, userID int64) ([]byte, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	var settings []byte
	err = conn.QueryRow(ctx, `SELECT settings FROM lifetime_indy.industry_settings WHERE user_id = $1`,
		userID).Scan(&settings)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return settings, err
}

// SaveIndustrySettings saves the user's calculator settings, as JSON.
func SaveIndustrySettings(ctx context.Context, userID int64, settings []byte) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, `INSERT INTO lifetime_indy.industry_settings (user_id, settings) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET settings = excluded.settings, updated_at = now()`, userID, settings)
	return err
}

// SavedCalculation is a calculation the user saved by name.
type SavedCalculation struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	SavedAt time.Time `json:"savedAt"`
}

// ListCalculations returns the user's saved calculations by name.
func ListCalculations(ctx context.Context, userID int64) ([]SavedCalculation, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, `SELECT calculation_id, name, saved_at FROM lifetime_indy.industry_calculations
		WHERE user_id = $1 ORDER BY lower(name)`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SavedCalculation])
}

// LoadCalculation returns a saved calculation's name and plan, as JSON,
// and pgx.ErrNoRows when the user has no such calculation.
func LoadCalculation(ctx context.Context, userID, calculationID int64) (string, []byte, error) {
	conn, err := connectDB()
	if err != nil {
		return "", nil, err
	}
	var name string
	var plan []byte
	err = conn.QueryRow(ctx, `SELECT name, plan FROM lifetime_indy.industry_calculations
		WHERE user_id = $1 AND calculation_id = $2`, userID, calculationID).Scan(&name, &plan)
	return name, plan, err
}

// SaveCalculation saves a calculation under a name, replacing the user's
// calculation of that name, and returns its ID.
func SaveCalculation(ctx context.Context, userID int64, name string, plan []byte) (int64, error) {
	conn, err := connectDB()
	if err != nil {
		return 0, err
	}
	var id int64
	err = conn.QueryRow(ctx, `INSERT INTO lifetime_indy.industry_calculations (user_id, name, plan)
		VALUES ($1, $2, $3) ON CONFLICT (user_id, name) DO UPDATE SET plan = excluded.plan, saved_at = now()
		RETURNING calculation_id`, userID, name, plan).Scan(&id)
	return id, err
}

// DeleteCalculation deletes one of the user's saved calculations.
func DeleteCalculation(ctx context.Context, userID, calculationID int64) error {
	conn, err := connectDB()
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, `DELETE FROM lifetime_indy.industry_calculations
		WHERE user_id = $1 AND calculation_id = $2`, userID, calculationID)
	return err
}
