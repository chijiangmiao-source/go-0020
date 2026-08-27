package storage

import (
	"archive-deacidification-chamber/internal/domain"
	"context"
	"database/sql"
	"errors"
	"time"
)

// AddRetests upserts independent named points and the corresponding event atomically.
func (s *SQLiteRepository) AddRetests(ctx context.Context, batchID string, readings []domain.RetestReading, at time.Time) error {
	tx, err := beginTx(ctx, s.db)
	if err != nil {
		return err
	}
	defer rollback(tx)
	if _, err := batchTx(ctx, tx, batchID); err != nil {
		return err
	}
	for _, reading := range readings {
		_, err := tx.ExecContext(ctx, `INSERT INTO retests (batch_id, point, value, unit, recorded_at)
            VALUES (?, ?, ?, ?, ?)
            ON CONFLICT(batch_id, point) DO UPDATE SET
            value = excluded.value, unit = excluded.unit, recorded_at = excluded.recorded_at`,
			batchID, reading.Point, reading.Value.Value, reading.Value.Unit, formatTime(reading.RecordedAt))
		if err != nil {
			return err
		}
	}
	if err := insertEventTx(ctx, tx, batchID, "retests.recorded", at, readings); err != nil {
		return err
	}
	return tx.Commit()
}

// Retests reloads unique points in deterministic order for release validation.
func (s *SQLiteRepository) Retests(ctx context.Context, batchID string) ([]domain.RetestReading, error) {
	if _, err := s.Batch(ctx, batchID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT point, value, unit, recorded_at
        FROM retests WHERE batch_id = ? ORDER BY point`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	readings := make([]domain.RetestReading, 0)
	for rows.Next() {
		var reading domain.RetestReading
		var recorded string
		if err := rows.Scan(&reading.Point, &reading.Value.Value, &reading.Value.Unit, &recorded); err != nil {
			return nil, err
		}
		reading.BatchID = batchID
		reading.RecordedAt, err = parseTime(recorded)
		if err != nil {
			return nil, err
		}
		readings = append(readings, reading)
	}
	return readings, rows.Err()
}

// CommitRelease creates the unique certificate and terminal batch transition together.
func (s *SQLiteRepository) CommitRelease(ctx context.Context, command ReleaseCommit) (domain.ReleaseCertificate, bool, error) {
	tx, err := beginTx(ctx, s.db)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	defer rollback(tx)
	if certificate, found, err := certificateForBatchTx(ctx, tx, command.Batch.ID); err != nil {
		return domain.ReleaseCertificate{}, false, err
	} else if found {
		return certificate, true, nil
	}
	current, err := batchTx(ctx, tx, command.Batch.ID)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	if current.Version != command.ExpectedVersion {
		return domain.ReleaseCertificate{}, false, versionConflict("version", "batch version changed")
	}
	if err := s.faults.Check(FaultBeforeTransition); err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	updated, err := updateBatchTx(ctx, tx, command.Batch.Clone(), current.Version)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO certificates
        (id, batch_id, digest, issued_at, consumed_at, consume_key)
        VALUES (?, ?, ?, ?, NULL, '')`, command.Certificate.ID, command.Certificate.BatchID,
		command.Certificate.Digest, formatTime(command.Certificate.IssuedAt))
	if err != nil {
		return domain.ReleaseCertificate{}, false, constraintError(err, "certificate")
	}
	if err := insertTransitionTx(ctx, tx, command.Transition, updated.Version); err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	if err := insertEventTx(ctx, tx, updated.ID, "release.issued", command.Certificate.IssuedAt, command.Certificate); err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ReleaseCertificate{}, false, constraintError(err, "certificate")
	}
	return command.Certificate.Clone(), false, nil
}

// Certificate fetches one release record without exposing its consume key in JSON.
func (s *SQLiteRepository) Certificate(ctx context.Context, id string) (domain.ReleaseCertificate, error) {
	certificate, found, err := certificateRow(s.db.QueryRowContext(ctx, `SELECT id, batch_id, digest,
        issued_at, consumed_at, consume_key FROM certificates WHERE id = ?`, id))
	if err != nil {
		return domain.ReleaseCertificate{}, err
	}
	if !found {
		return domain.ReleaseCertificate{}, notFound("certificate_id", "certificate was not found")
	}
	return certificate, nil
}

// CertificateForBatch supports idempotent reads after terminal release.
func (s *SQLiteRepository) CertificateForBatch(ctx context.Context, batchID string) (domain.ReleaseCertificate, error) {
	certificate, found, err := certificateRow(s.db.QueryRowContext(ctx, `SELECT id, batch_id, digest,
        issued_at, consumed_at, consume_key FROM certificates WHERE batch_id = ?`, batchID))
	if err != nil {
		return domain.ReleaseCertificate{}, err
	}
	if !found {
		return domain.ReleaseCertificate{}, notFound("batch_id", "release certificate was not found")
	}
	return certificate, nil
}

// ConsumeCertificate elects one idempotency key and persists its event in one transaction.
func (s *SQLiteRepository) ConsumeCertificate(ctx context.Context, id, key string, at time.Time) (ConsumeResult, error) {
	tx, err := beginTx(ctx, s.db)
	if err != nil {
		return ConsumeResult{}, err
	}
	defer rollback(tx)
	certificate, found, err := certificateRow(tx.QueryRowContext(ctx, `SELECT id, batch_id, digest,
        issued_at, consumed_at, consume_key FROM certificates WHERE id = ?`, id))
	if err != nil {
		return ConsumeResult{}, err
	}
	if !found {
		return ConsumeResult{}, notFound("certificate_id", "certificate was not found")
	}
	if certificate.ConsumedAt != nil {
		if certificate.ConsumeIdempotencyKey == key {
			return ConsumeResult{Certificate: certificate.Clone(), Replayed: true}, nil
		}
		return ConsumeResult{}, domain.NewError(domain.CodeCertificateConsumed, "certificate_id", "certificate was already consumed")
	}
	if err := s.faults.Check(FaultBeforeConsume); err != nil {
		return ConsumeResult{}, err
	}
	consumedAt := at.UTC()
	result, err := tx.ExecContext(ctx, `UPDATE certificates SET consumed_at = ?, consume_key = ?
        WHERE id = ? AND consumed_at IS NULL`, formatTime(consumedAt), key, id)
	if err != nil {
		return ConsumeResult{}, err
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return ConsumeResult{}, domain.NewError(domain.CodeCertificateConsumed, "certificate_id", "certificate was already consumed")
	}
	certificate.ConsumedAt = &consumedAt
	certificate.ConsumeIdempotencyKey = key
	if err := insertEventTx(ctx, tx, certificate.BatchID, "release.consumed", at, map[string]string{"certificate_id": id}); err != nil {
		return ConsumeResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ConsumeResult{}, constraintError(err, "certificate_id")
	}
	return ConsumeResult{Certificate: certificate.Clone()}, nil
}

func certificateForBatchTx(ctx context.Context, tx *sql.Tx, batchID string) (domain.ReleaseCertificate, bool, error) {
	return certificateRow(tx.QueryRowContext(ctx, `SELECT id, batch_id, digest,
        issued_at, consumed_at, consume_key FROM certificates WHERE batch_id = ?`, batchID))
}

func certificateRow(row rowScanner) (domain.ReleaseCertificate, bool, error) {
	var certificate domain.ReleaseCertificate
	var issued string
	var consumed sql.NullString
	err := row.Scan(&certificate.ID, &certificate.BatchID, &certificate.Digest, &issued, &consumed, &certificate.ConsumeIdempotencyKey)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ReleaseCertificate{}, false, nil
	}
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	certificate.IssuedAt, err = parseTime(issued)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	if consumed.Valid {
		value, err := parseTime(consumed.String)
		if err != nil {
			return domain.ReleaseCertificate{}, false, err
		}
		certificate.ConsumedAt = &value
	}
	return certificate, true, nil
}
