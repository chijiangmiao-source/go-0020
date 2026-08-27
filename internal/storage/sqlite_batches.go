package storage

import (
	"archive-deacidification-chamber/internal/domain"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type rowScanner interface {
	Scan(...any) error
}

// CreateBatch atomically archives the frozen versions and initial event.
func (s *SQLiteRepository) CreateBatch(ctx context.Context, batch domain.TreatmentBatch) error {
	tx, err := beginTx(ctx, s.db)
	if err != nil {
		return err
	}
	defer rollback(tx)
	calibrations, err := json.Marshal(batch.CalibrationVersions)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO batches (
        id, material_category, load_count, recipe_version, calibration_versions,
        stage, checkpoint, version, frozen, stable_since, pause_reason,
        terminal_reason, created_at, updated_at
    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		batch.ID, batch.MaterialCategory, batch.LoadCount, batch.RecipeVersion, string(calibrations),
		batch.Stage, batch.Checkpoint, batch.Version, boolInteger(batch.Frozen), nullableTime(batch.StableSince),
		batch.PauseReason, batch.TerminalReason, formatTime(batch.CreatedAt), formatTime(batch.UpdatedAt))
	if err != nil {
		return constraintError(err, "id")
	}
	if err := insertEventTx(ctx, tx, batch.ID, "batch.created", batch.CreatedAt, batch); err != nil {
		return err
	}
	return tx.Commit()
}

// Batch reloads the full restart-critical process state.
func (s *SQLiteRepository) Batch(ctx context.Context, id string) (domain.TreatmentBatch, error) {
	return scanBatch(s.db.QueryRowContext(ctx, batchSelect+` WHERE id = ?`, id))
}

const batchSelect = `SELECT id, material_category, load_count, recipe_version,
    calibration_versions, stage, checkpoint, version, frozen, stable_since,
    pause_reason, terminal_reason, created_at, updated_at FROM batches`

func batchTx(ctx context.Context, tx *sql.Tx, id string) (domain.TreatmentBatch, error) {
	return scanBatch(tx.QueryRowContext(ctx, batchSelect+` WHERE id = ?`, id))
}

func scanBatch(row rowScanner) (domain.TreatmentBatch, error) {
	var batch domain.TreatmentBatch
	var calibrations, createdAt, updatedAt string
	var stableSince sql.NullString
	var frozen int
	err := row.Scan(
		&batch.ID, &batch.MaterialCategory, &batch.LoadCount, &batch.RecipeVersion,
		&calibrations, &batch.Stage, &batch.Checkpoint, &batch.Version, &frozen,
		&stableSince, &batch.PauseReason, &batch.TerminalReason, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TreatmentBatch{}, notFound("batch_id", "batch was not found")
	}
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	if err := json.Unmarshal([]byte(calibrations), &batch.CalibrationVersions); err != nil {
		return domain.TreatmentBatch{}, fmt.Errorf("decode frozen calibrations: %w", err)
	}
	batch.Frozen = frozen != 0
	if stableSince.Valid {
		parsed, err := parseTime(stableSince.String)
		if err != nil {
			return domain.TreatmentBatch{}, err
		}
		batch.StableSince = &parsed
	}
	var errCreated, errUpdated error
	batch.CreatedAt, errCreated = parseTime(createdAt)
	batch.UpdatedAt, errUpdated = parseTime(updatedAt)
	if errCreated != nil || errUpdated != nil {
		return domain.TreatmentBatch{}, fmt.Errorf("decode batch timestamps: %v %v", errCreated, errUpdated)
	}
	return batch, nil
}

func updateBatchTx(ctx context.Context, tx *sql.Tx, batch domain.TreatmentBatch, expected int64) (domain.TreatmentBatch, error) {
	calibrations, err := json.Marshal(batch.CalibrationVersions)
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	batch.Version = expected + 1
	result, err := tx.ExecContext(ctx, `UPDATE batches SET
        material_category = ?, load_count = ?, recipe_version = ?, calibration_versions = ?,
        stage = ?, checkpoint = ?, version = ?, frozen = ?, stable_since = ?,
        pause_reason = ?, terminal_reason = ?, created_at = ?, updated_at = ?
        WHERE id = ? AND version = ?`,
		batch.MaterialCategory, batch.LoadCount, batch.RecipeVersion, string(calibrations),
		batch.Stage, batch.Checkpoint, batch.Version, boolInteger(batch.Frozen), nullableTime(batch.StableSince),
		batch.PauseReason, batch.TerminalReason, formatTime(batch.CreatedAt), formatTime(batch.UpdatedAt),
		batch.ID, expected)
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	if rows != 1 {
		return domain.TreatmentBatch{}, versionConflict("version", "batch version changed")
	}
	return batch, nil
}

func insertTransitionTx(ctx context.Context, tx *sql.Tx, transition domain.Transition, batchVersion int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO transitions (
        batch_id, batch_version, from_stage, to_stage, reason_code,
        snapshot_digest, window_number, occurred_at
    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, transition.BatchID, batchVersion,
		transition.From, transition.To, transition.ReasonCode, transition.SnapshotDigest,
		transition.Window, formatTime(transition.OccurredAt))
	return constraintError(err, "transition")
}

func insertEventTx(ctx context.Context, tx *sql.Tx, batchID, kind string, at time.Time, body any) error {
	event, err := domain.NewEvent(batchID, kind, at, body)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO events (batch_id, type, occurred_at, data) VALUES (?, ?, ?, ?)`,
		batchID, kind, formatTime(event.At), []byte(event.Data))
	return err
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func parseTime(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return formatTime(*value)
}

func boolInteger(value bool) int {
	if value {
		return 1
	}
	return 0
}
