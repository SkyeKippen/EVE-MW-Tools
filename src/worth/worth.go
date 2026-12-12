// Package worth splits ISK amounts into liquid ISK, assets and PLEX, for the
// My Worth page.
package worth

import "time"

// PlexTypeID is PLEX's type ID. PLEX is counted on its own, never as an
// asset.
const PlexTypeID = 44992

// Split is an amount of ISK split by what it is in.
type Split struct {
	Liquid float64 // ISK itself
	Assets float64 // items, at their Jita sell price
	Plex   float64 // PLEX, at its sell price
	// Industry is what running manufacturing and reaction jobs will make,
	// at its Jita sell price: items that have left the hangars as inputs
	// and aren't back as products yet.
	Industry float64
}

// Total is the parts together.
func (s Split) Total() float64 {
	return s.Liquid + s.Assets + s.Plex + s.Industry
}

// Percent gives part as a percentage of the total, or 0 when the total is 0.
func (s Split) Percent(part float64) float64 {
	total := s.Total()
	if total == 0 {
		return 0
	}
	return part / total * 100
}

// ValueHoldings prices how many of each type are held. PLEX goes into plex
// and everything else into assets. Types with no price are left out and
// counted in unpriced.
func ValueHoldings(quantities map[int64]int64, prices map[int64]float64) (assets, plex float64, unpriced int) {
	for typeID, quantity := range quantities {
		price, ok := prices[typeID]
		switch {
		case !ok:
			unpriced++
		case typeID == PlexTypeID:
			plex += float64(quantity) * price
		default:
			assets += float64(quantity) * price
		}
	}
	return assets, plex, unpriced
}

// IndustryJob is a running manufacturing or reaction job.
type IndustryJob struct {
	InstallerID     int64
	Reaction        bool
	BlueprintTypeID int64
	ProductTypeID   int64
	Runs            int64
}

// UnitsPerRun says how many items one run of the job makes, and false when
// the blueprint or product isn't known.
type UnitsPerRun func(job IndustryJob) (int64, bool)

// JobOutputs adds up what the jobs will make, per installer and product
// type. Jobs whose units per run aren't known are left out and counted in
// unknown.
func JobOutputs(jobs []IndustryJob, units UnitsPerRun) (byInstaller map[int64]map[int64]int64, unknown int) {
	byInstaller = map[int64]map[int64]int64{}
	for _, job := range jobs {
		perRun, ok := units(job)
		if !ok {
			unknown++
			continue
		}
		products := byInstaller[job.InstallerID]
		if products == nil {
			products = map[int64]int64{}
			byInstaller[job.InstallerID] = products
		}
		products[job.ProductTypeID] += job.Runs * perRun
	}
	return byInstaller, unknown
}

// ValueOutputs prices what jobs will make, like ValueHoldings but as one
// amount. Types with no price are left out and counted in unpriced.
func ValueOutputs(quantities map[int64]int64, prices map[int64]float64) (value float64, unpriced int) {
	assets, plex, unpriced := ValueHoldings(quantities, prices)
	return assets + plex, unpriced
}

// Snapshot is what one character or corporation held at one time.
type Snapshot struct {
	OwnerID int64
	TakenAt time.Time
	Split
}

// Point is one time on the net worth graph, totalled across owners.
type Point struct {
	Time     time.Time `json:"time"`
	Liquid   float64   `json:"liquid"`
	Assets   float64   `json:"assets"`
	Plex     float64   `json:"plex"`
	Industry float64   `json:"industry"`
	NetWorth float64   `json:"netWorth"`
}

// HistoryStart is when the net worth graph starts: it shows only snapshots
// taken after it. Snapshots up to then were imported from the old Stockpile Manager, which counted
// PLEX inside assets, so they can't show PLEX on its own.
var HistoryStart = time.Date(2026, time.October, 18, 11, 0, 0, 0, time.UTC)

// After keeps only the points taken after start; points are oldest first.
func After(points []Point, start time.Time) []Point {
	for i, p := range points {
		if p.Time.After(start) {
			return points[i:]
		}
	}
	return []Point{}
}

// Series totals snapshots (oldest first) into one point per time. An owner
// with no snapshot at some time counts with their last one, so a refresh
// that couldn't read them doesn't show as a drop in net worth.
func Series(snapshots []Snapshot) []Point {
	last := map[int64]Split{}
	points := []Point{}
	for i := 0; i < len(snapshots); {
		takenAt := snapshots[i].TakenAt
		for ; i < len(snapshots) && snapshots[i].TakenAt.Equal(takenAt); i++ {
			last[snapshots[i].OwnerID] = snapshots[i].Split
		}
		p := Point{Time: takenAt}
		for _, split := range last {
			p.Liquid += split.Liquid
			p.Assets += split.Assets
			p.Plex += split.Plex
			p.Industry += split.Industry
		}
		p.NetWorth = p.Liquid + p.Assets + p.Plex + p.Industry
		points = append(points, p)
	}
	return points
}
