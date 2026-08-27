package storage

import (
	"archive-deacidification-chamber/internal/domain"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// CommitState writes the optimistic batch version, transition, immutable
// snapshot, and resumable event in one SQLite transaction.
func (s *SQLiteRepository) CommitState(ctx context.Context, command StateCommit) (domain.TreatmentBatch, error) {
	tx, err := beginTx(ctx, s.db)
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	defer rollback(tx)
	current, err := batchTx(ctx, tx, command.Batch.ID)
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	if current.Version != command.ExpectedVersion {
		return domain.TreatmentBatch{}, versionConflict("version", "batch version changed")
	}
	if command.Snapshot != nil {
		exists, err := existsTx(ctx, tx, `SELECT 1 FROM snapshots WHERE batch_id = ? AND stage = ?`, command.Batch.ID, command.Snapshot.Stage)
		if err != nil {
			return domain.TreatmentBatch{}, err
		}
		if exists {
			return domain.TreatmentBatch{}, versionConflict("snapshot", "stage evidence is already locked")
		}
		if err := s.faults.Check(FaultBeforeSnapshotLock); err != nil {
			return domain.TreatmentBatch{}, err
		}
	}
	if err := s.faults.Check(FaultBeforeTransition); err != nil {
		return domain.TreatmentBatch{}, err
	}
	updated, err := updateBatchTx(ctx, tx, command.Batch.Clone(), current.Version)
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	if command.Snapshot != nil {
		body, err := json.Marshal(command.Snapshot)
		if err != nil {
			return domain.TreatmentBatch{}, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO snapshots (batch_id, stage, body, digest) VALUES (?, ?, ?, ?)`,
			command.Snapshot.BatchID, command.Snapshot.Stage, body, command.Snapshot.Digest)
		if err != nil {
			return domain.TreatmentBatch{}, constraintError(err, "snapshot")
		}
	}
	if err := insertTransitionTx(ctx, tx, command.Transition, updated.Version); err != nil {
		return domain.TreatmentBatch{}, err
	}
	if err := insertEventTx(ctx, tx, updated.ID, "batch.transitioned", command.Transition.OccurredAt, command.Transition); err != nil {
		return domain.TreatmentBatch{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.TreatmentBatch{}, constraintError(err, "transition")
	}
	return updated, nil
}

// Snapshot returns exactly the canonical body locked during the transition.
func (s *SQLiteRepository) Snapshot(ctx context.Context, batchID string, stage domain.Stage) (domain.EvidenceSnapshot, error) {
	var body []byte
	err := s.db.QueryRowContext(ctx, `SELECT body FROM snapshots WHERE batch_id = ? AND stage = ?`, batchID, stage).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.EvidenceSnapshot{}, notFound("snapshot", "evidence snapshot was not found")
	}
	if err != nil {
		return domain.EvidenceSnapshot{}, err
	}
	var snapshot domain.EvidenceSnapshot
	if err := json.Unmarshal(body, &snapshot); err != nil {
		return domain.EvidenceSnapshot{}, err
	}
	return snapshot, nil
}
