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
	jobs, units, err := activeJobs(ctx, installerIDs)
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return map[int64]map[int64]int64{}, nil
	}
	outputs, unknown := worth.JobOutputs(jobs, units)
	if unknown > 0 {
		log.Printf("refresh: %d active industry jobs have a blueprint or product the SDE doesn't know", unknown)
	}
	return outputs, nil
}

// ActiveJobs is like ActiveIndustry, but gives each job on its own: its
// product and how many units it will make. Jobs whose blueprint or product
// the SDE doesn't know are left out.
func ActiveJobs(ctx context.Context, installerIDs []int64) ([]JobUnits, error) {
	jobs, units, err := activeJobs(ctx, installerIDs)
	if err != nil {
		return nil, err
	}
	res := make([]JobUnits, 0, len(jobs))
	unknown := 0
	for _, job := range jobs {
		perRun, ok := units(job)
		if !ok {
			unknown++
			continue
		}
		res = append(res, JobUnits{ProductTypeID: job.ProductTypeID, Units: job.Runs * perRun})
	}
	if unknown > 0 {
		log.Printf("refresh: %d active industry jobs have a blueprint or product the SDE doesn't know", unknown)
	}
	return res, nil
}

// JobUnits is how many units of its product one running job will make.
type JobUnits struct {
	ProductTypeID int64
	Units         int64
}

// activeJobs loads the characters' running jobs, and how many units a run
// of each makes from the SDE. It doesn't need the SDE when there are no
// jobs.
func activeJobs(ctx context.Context, installerIDs []int64) ([]worth.IndustryJob, worth.UnitsPerRun, error) {
	jobs, err := db.LoadActiveIndustryJobs(ctx, installerIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("active industry jobs: %w", err)
	}
	if len(jobs) == 0 {
		return nil, nil, nil
	}
	blueprints, err := sde.Blueprints()
	if err != nil {
		return nil, nil, fmt.Errorf("blueprints for active industry jobs: %w", err)
	}
	return jobs, func(job worth.IndustryJob) (int64, bool) {
		products := blueprints[job.BlueprintTypeID].Manufacturing
		if job.Reaction {
			products = blueprints[job.BlueprintTypeID].Reaction
		}
		units, ok := products[job.ProductTypeID]
		return units, ok
	}, nil
}
