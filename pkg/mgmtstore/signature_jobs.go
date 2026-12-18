package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// FinishedSignatureJob is an opaque, immutable snapshot produced by the updater.
type FinishedSignatureJob struct {
	ID         string
	FeedID     string
	FinishedAt time.Time
	Payload    []byte
}

// SaveFinishedSignatureJob adds one completed job to the durable archive.
func (s *Store) SaveFinishedSignatureJob(ctx context.Context, job FinishedSignatureJob) error {
	if job.ID == "" || job.FeedID == "" || job.FinishedAt.IsZero() || len(job.Payload) == 0 {
		return ErrInvalidHistory
	}
	_, err := s.db().ExecContext(ctx, `INSERT INTO finished_signature_jobs (id, feed_id, finished_at, payload) VALUES (?, ?, ?, ?)`,
		job.ID, job.FeedID, job.FinishedAt.UTC().UnixNano(), string(job.Payload))
	return err
}

// FinishedSignatureJob returns one archived job by ID.
func (s *Store) FinishedSignatureJob(ctx context.Context, id string) (FinishedSignatureJob, bool, error) {
	var job FinishedSignatureJob
	var stamp int64
	var payload string
	err := s.db().QueryRowContext(ctx, `SELECT id, feed_id, finished_at, payload FROM finished_signature_jobs WHERE id = ?`, id).
		Scan(&job.ID, &job.FeedID, &stamp, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return FinishedSignatureJob{}, false, nil
	}
	if err != nil {
		return FinishedSignatureJob{}, false, err
	}
	job.FinishedAt = time.Unix(0, stamp).UTC()
	job.Payload = []byte(payload)
	return job, true, nil
}

// FinishedSignatureJobs lists one feed's archived jobs, newest first.
func (s *Store) FinishedSignatureJobs(ctx context.Context, feedID string) ([]FinishedSignatureJob, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, feed_id, finished_at, payload FROM finished_signature_jobs WHERE feed_id = ? ORDER BY finished_at DESC, id DESC LIMIT 50`, feedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []FinishedSignatureJob
	for rows.Next() {
		var job FinishedSignatureJob
		var stamp int64
		var payload string
		if err := rows.Scan(&job.ID, &job.FeedID, &stamp, &payload); err != nil {
			return nil, err
		}
		job.FinishedAt = time.Unix(0, stamp).UTC()
		job.Payload = []byte(payload)
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}
