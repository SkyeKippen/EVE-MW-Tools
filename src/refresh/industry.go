package refresh

import (
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/sde"
	"MeadowWorksTools/src/worth"
	"context"
	"fmt"
	"log"
)

// ActiveIndustry returns what the running manufacturing and reaction jobs
// installed by the characters will make, per installer and product type,
// from the saved jobs and the SDE: no ESI calls. With installerIDs nil,
// every linked character's jobs count. It fails while the SDE is still
// loading, rather than counting the jobs as nothing.
func ActiveIndustry(ctx context.Context, installerIDs []int64) (map[int64]map[int64]int64, error) {
	jobs, err := db.LoadActiveIndustryJobs(ctx, installerIDs)
	if err != nil {
		return nil, fmt.Errorf("active industry jobs: %w", err)
	}
	if len(jobs) == 0 {
		return map[int64]map[int64]int64{}, nil
	}
	blueprints, err := sde.Blueprints()
	if err != nil {
		return nil, fmt.Errorf("blueprints for active industry jobs: %w", err)
	}
	outputs, unknown := worth.JobOutputs(jobs, func(job worth.IndustryJob) (int64, bool) {
		products := blueprints[job.BlueprintTypeID].Manufacturing
		if job.Reaction {
			products = blueprints[job.BlueprintTypeID].Reaction
		}
		units, ok := products[job.ProductTypeID]
		return units, ok
	})
	if unknown > 0 {
		log.Printf("refresh: %d active industry jobs have a blueprint or product the SDE doesn't know", unknown)
	}
	return outputs, nil
}
