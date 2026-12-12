package db

import (
	"MeadowWorksTools/src/esi"
	"MeadowWorksTools/src/worth"
	"context"

	"github.com/jackc/pgx/v5"
)

// SaveIndustryJobs stores the owner's jobs, updating ones already saved as
// they progress.
func SaveIndustryJobs(ctx context.Context, ownerID int64, ownerType string, jobs []esi.IndustryJob) error {
	batch := &pgx.Batch{}
	for _, job := range jobs {
		batch.Queue(`INSERT INTO lifetime_indy.industry_jobs
			(owner_id, owner_type, job_id, activity_id, status, installer_id, blueprint_id, blueprint_type_id,
			blueprint_location_id, output_location_id, facility_id, location_id, product_type_id, runs,
			licensed_runs, successful_runs, probability, cost, duration, start_date, end_date, pause_date,
			completed_date, completed_character_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24)
			ON CONFLICT (owner_id, job_id) DO UPDATE SET
			status = EXCLUDED.status, successful_runs = EXCLUDED.successful_runs, end_date = EXCLUDED.end_date,
			pause_date = EXCLUDED.pause_date, completed_date = EXCLUDED.completed_date,
			completed_character_id = EXCLUDED.completed_character_id, updated_at = now()`,
			ownerID, ownerType, job.JobId, job.ActivityId, job.Status, job.InstallerId, job.BlueprintId,
			job.BlueprintTypeId, job.BlueprintLocationId, job.OutputLocationId, job.FacilityId, job.LocationId,
			nullIfZero(job.ProductTypeId), job.Runs, nullIfZero(job.LicensedRuns), nullIfZero(job.SuccessfulRuns),
			nullIfZero(job.Probability), nullIfZero(job.Cost), job.Duration, job.StartDate, job.EndDate,
			nullTime(job.PauseDate), nullTime(job.CompletedDate), nullIfZero(job.CompletedCharacterId))
	}
	return sendBatch(ctx, batch)
}

// LoadActiveIndustryJobs returns the manufacturing and reaction jobs that
// are running, paused, or done but not delivered yet, so their items are in
// neither the hangars nor the lifetime totals. Only jobs installed by a
// linked character count, from their own or their corporation's job list;
// corpmates' jobs never do. A job saved for both a character and a
// corporation counts once, with its most recently saved status. With
// installerIDs nil, every linked character's jobs are returned.
func LoadActiveIndustryJobs(ctx context.Context, installerIDs []int64) ([]worth.IndustryJob, error) {
	conn, err := connectDB()
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx,
		`SELECT installer_id, activity_id, blueprint_type_id, product_type_id, runs FROM (
			SELECT DISTINCT ON (j.job_id) j.installer_id, j.activity_id, j.blueprint_type_id,
				j.product_type_id, j.runs, j.status
			FROM lifetime_indy.industry_jobs j
			JOIN lifetime_indy.user_characters c ON c.character_id = j.installer_id
			WHERE j.activity_id = ANY($1) AND j.product_type_id IS NOT NULL
				AND ($2::bigint[] IS NULL OR j.installer_id = ANY($2))
			ORDER BY j.job_id, j.updated_at DESC) latest
		WHERE status IN ('active', 'paused', 'ready')`,
		[]int{ActivityManufacturing, ActivityOldReaction, ActivityReaction}, installerIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (worth.IndustryJob, error) {
		var job worth.IndustryJob
		var activityID int
		err := row.Scan(&job.InstallerID, &activityID, &job.BlueprintTypeID, &job.ProductTypeID, &job.Runs)
		job.Reaction = activityID != ActivityManufacturing
		return job, err
	})
}
