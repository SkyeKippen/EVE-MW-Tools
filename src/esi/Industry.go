package esi

import "context"

// SystemCostIndices is a solar system's industry cost index for each
// activity, e.g. "manufacturing", "reaction", "invention", "copying".
type SystemCostIndices struct {
	SolarSystemID int64
	Indices       map[string]float64
}

// GetIndustrySystems returns every solar system's industry cost indices,
// from /industry/systems. No scope needed; ESI caches it for an hour.
func (c *Client) GetIndustrySystems(ctx context.Context) ([]SystemCostIndices, error) {
	systems, err := get[[]struct {
		SolarSystemID int64 `json:"solar_system_id"`
		CostIndices   []struct {
			Activity  string  `json:"activity"`
			CostIndex float64 `json:"cost_index"`
		} `json:"cost_indices"`
	}](ctx, c, c.url("/industry/systems"), "")
	if err != nil {
		return nil, err
	}
	out := make([]SystemCostIndices, 0, len(systems))
	for _, s := range systems {
		indices := make(map[string]float64, len(s.CostIndices))
		for _, i := range s.CostIndices {
			indices[i.Activity] = i.CostIndex
		}
		out = append(out, SystemCostIndices{SolarSystemID: s.SolarSystemID, Indices: indices})
	}
	return out, nil
}

// GetAdjustedPrices returns CCP's adjusted price of each type, which sets
// the estimated item value industry job costs are worked out from, keyed
// by type ID, from /markets/prices. No scope needed.
func (c *Client) GetAdjustedPrices(ctx context.Context) (map[int64]float64, error) {
	prices, err := get[[]struct {
		TypeId        int64   `json:"type_id"`
		AdjustedPrice float64 `json:"adjusted_price"`
	}](ctx, c, c.url("/markets/prices"), "")
	if err != nil {
		return nil, err
	}
	adjusted := make(map[int64]float64, len(prices))
	for _, p := range prices {
		if p.AdjustedPrice > 0 {
			adjusted[p.TypeId] = p.AdjustedPrice
		}
	}
	return adjusted, nil
}
