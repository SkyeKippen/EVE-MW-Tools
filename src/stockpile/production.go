package stockpile

import (
	"cmp"
	"math"
	"slices"
)

// JobOutput is what one running manufacturing or reaction job will make.
type JobOutput struct {
	ProductTypeID int64
	Units         int64
}

// ProductionSource is one kind of running job that adds to an item's In
// Production total: the jobs making ProductTypeID, how many of them there
// are, and how many units of the item they'll give.
type ProductionSource struct {
	ProductTypeID int64  `json:"typeId"`
	Name          string `json:"name"`
	Jobs          int    `json:"jobs"`
	Units         int64  `json:"units"`
}

// Production is what the running jobs will add to each item type, and
// where it comes from, by type ID.
type Production struct {
	Units   map[int64]int64
	Sources map[int64][]ProductionSource
}

// InProduction adds up what the running jobs will make, by type ID. A job
// making an unrefined reaction product (a key of reprocess) doesn't count as
// that product: it counts as what the product reprocesses into, at yield.
// reprocess maps each unrefined product to what one unit reprocesses into
// before the yield. Every unrefined product's units are pooled across its
// jobs before reprocessing, since they get stacked first, and only that
// total is rounded down. Each item's sources are ordered by number of jobs,
// most first, then by units.
func InProduction(jobs []JobOutput, reprocess map[int64]map[int64]int64, yield float64) Production {
	type key struct{ item, product int64 }
	type tally struct {
		jobs  int
		units int64
	}
	direct := map[key]*tally{}
	unrefined := map[int64]*tally{}
	for _, job := range jobs {
		if job.Units <= 0 {
			continue
		}
		var t *tally
		if _, ok := reprocess[job.ProductTypeID]; ok {
			if t = unrefined[job.ProductTypeID]; t == nil {
				t = &tally{}
				unrefined[job.ProductTypeID] = t
			}
		} else {
			k := key{job.ProductTypeID, job.ProductTypeID}
			if t = direct[k]; t == nil {
				t = &tally{}
				direct[k] = t
			}
		}
		t.jobs++
		t.units += job.Units
	}
	for product, t := range unrefined {
		for material, quantity := range reprocess[product] {
			units := int64(math.Floor(float64(t.units*quantity) * yield))
			if units <= 0 {
				continue
			}
			direct[key{material, product}] = &tally{jobs: t.jobs, units: units}
		}
	}

	res := Production{Units: map[int64]int64{}, Sources: map[int64][]ProductionSource{}}
	for k, t := range direct {
		res.Units[k.item] += t.units
		res.Sources[k.item] = append(res.Sources[k.item],
			ProductionSource{ProductTypeID: k.product, Jobs: t.jobs, Units: t.units})
	}
	for _, sources := range res.Sources {
		slices.SortFunc(sources, func(a, b ProductionSource) int {
			return cmp.Or(cmp.Compare(b.Jobs, a.Jobs), cmp.Compare(b.Units, a.Units),
				cmp.Compare(a.ProductTypeID, b.ProductTypeID))
		})
	}
	return res
}
