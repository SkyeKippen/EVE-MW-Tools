package prices

import (
	"slices"
	"time"
)

// FillMissingDays works out a price for each of days that saved has none
// for: days before the first saved price take that oldest price, and a day
// missing between saved prices takes the price of the closest day before
// it. It returns only the filled days; with nothing saved it fills nothing.
func FillMissingDays(days []time.Time, saved map[time.Time]float64) map[time.Time]float64 {
	if len(saved) == 0 {
		return nil
	}
	savedDays := make([]time.Time, 0, len(saved))
	for day := range saved {
		savedDays = append(savedDays, day)
	}
	slices.SortFunc(savedDays, time.Time.Compare)
	filled := map[time.Time]float64{}
	for _, day := range days {
		if _, ok := saved[day]; ok {
			continue
		}
		// the last saved day before this one, or the oldest
		i, _ := slices.BinarySearchFunc(savedDays, day, time.Time.Compare)
		filled[day] = saved[savedDays[max(i-1, 0)]]
	}
	return filled
}
