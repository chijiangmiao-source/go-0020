package storage

import (
	"archive-deacidification-chamber/internal/domain"
	"context"
	"database/sql"
	"errors"
)

// SubmitSample atomically enforces payload idempotency, monotonic source
// sequences, optimistic window completion, and event persistence.
func (s *SQLiteRepository) SubmitSample(ctx context.Context, command SubmitSampleCommand) (domain.SampleReceipt, error) {
	tx, err := beginTx(ctx, s.db)
	if err != nil {
		return domain.SampleReceipt{}, err
	}
	defer rollback(tx)
	sample := command.Sample
	if _, err := batchTx(ctx, tx, sample.BatchID); err != nil {
		return domain.SampleReceipt{}, err
	}
	prior, receipt, found, err := sampleByIdempotencyTx(ctx, tx, sample.BatchID, sample.IdempotencyKey)
	if err != nil {
		return domain.SampleReceipt{}, err
	}
	if found {
		if !prior.SamePayload(sample) {
			return domain.SampleReceipt{}, domain.NewError(domain.CodeIdempotencyConflict, "idempotency_key", "key was used with a different payload")
		}
		receipt.Replayed = true
		return receipt, nil
	}
	var last int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence), 0) FROM samples WHERE batch_id = ? AND source = ?`,
		sample.BatchID, sample.Source).Scan(&last); err != nil {
		return domain.SampleReceipt{}, err
	}
	if sample.Sequence <= last {
		return domain.SampleReceipt{}, domain.NewError(domain.CodeSequenceConflict, "sequence", "source sequence must strictly increase")
	}
	var windowVersion int64
	err = tx.QueryRowContext(ctx, `SELECT version FROM sample_windows WHERE batch_id = ? AND number = ?`, sample.BatchID, sample.Window).Scan(&windowVersion)
	if errors.Is(err, sql.ErrNoRows) {
		windowVersion = 0
	} else if err != nil {
		return domain.SampleReceipt{}, err
	}
	if windowVersion != command.ExpectedVersion {
		return domain.SampleReceipt{}, versionConflict("expected_version", "sample window version changed")
	}
	duplicate, err := existsTx(ctx, tx, `SELECT 1 FROM samples WHERE batch_id = ? AND window_number = ? AND source = ?`, sample.BatchID, sample.Window, sample.Source)
	if err != nil {
		return domain.SampleReceipt{}, err
	}
	if duplicate {
		return domain.SampleReceipt{}, versionConflict("source", "window already contains this source")
	}
	if err := s.faults.Check(FaultAfterSampleValidation); err != nil {
		return domain.SampleReceipt{}, err
	}
	if windowVersion == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO sample_windows (batch_id, number, version) VALUES (?, ?, 1)`, sample.BatchID, sample.Window)
		if err != nil {
			return domain.SampleReceipt{}, constraintError(err, "expected_version")
		}
	} else {
		result, updateErr := tx.ExecContext(ctx, `UPDATE sample_windows SET version = version + 1 WHERE batch_id = ? AND number = ? AND version = ?`, sample.BatchID, sample.Window, windowVersion)
		if updateErr != nil {
			return domain.SampleReceipt{}, updateErr
		}
		rows, rowsErr := result.RowsAffected()
		if rowsErr != nil || rows != 1 {
			return domain.SampleReceipt{}, versionConflict("expected_version", "sample window version changed")
		}
	}
	complete, err := completeAfterInsertTx(ctx, tx, sample, command.RequiredSources)
	if err != nil {
		return domain.SampleReceipt{}, err
	}
	receipt = domain.SampleReceipt{WindowVersion: windowVersion + 1, Complete: complete}
	_, err = tx.ExecContext(ctx, `INSERT INTO samples (
        batch_id, source, sequence, window_number, observed_at, raw_value,
        idempotency_key, receipt_version, receipt_complete
    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, sample.BatchID, sample.Source,
		sample.Sequence, sample.Window, formatTime(sample.ObservedAt), sample.RawValue,
		sample.IdempotencyKey, receipt.WindowVersion, boolInteger(receipt.Complete))
	if err != nil {
		return domain.SampleReceipt{}, constraintError(err, "sample")
	}
	if err := insertEventTx(ctx, tx, sample.BatchID, "sample.accepted", sample.ObservedAt, receipt); err != nil {
		return domain.SampleReceipt{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.SampleReceipt{}, constraintError(err, "sample")
	}
	return receipt, nil
}

func sampleByIdempotencyTx(ctx context.Context, tx *sql.Tx, batchID, key string) (domain.SensorSample, domain.SampleReceipt, bool, error) {
	var sample domain.SensorSample
	var observed string
	var complete int
	var receiptVersion int64
	err := tx.QueryRowContext(ctx, `SELECT source, sequence, window_number, observed_at,
        raw_value, receipt_version, receipt_complete FROM samples
        WHERE batch_id = ? AND idempotency_key = ?`, batchID, key).Scan(
		&sample.Source, &sample.Sequence, &sample.Window, &observed,
		&sample.RawValue, &receiptVersion, &complete)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.SensorSample{}, domain.SampleReceipt{}, false, nil
	}
	if err != nil {
		return domain.SensorSample{}, domain.SampleReceipt{}, false, err
	}
	sample.BatchID, sample.IdempotencyKey = batchID, key
	sample.ObservedAt, err = parseTime(observed)
	if err != nil {
		return domain.SensorSample{}, domain.SampleReceipt{}, false, err
	}
	return sample, domain.SampleReceipt{WindowVersion: receiptVersion, Complete: complete != 0}, true, nil
}

func completeAfterInsertTx(ctx context.Context, tx *sql.Tx, incoming domain.SensorSample, required []domain.Source) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT source FROM samples WHERE batch_id = ? AND window_number = ?`, incoming.BatchID, incoming.Window)
	if err != nil {
		return false, err
	}
	present := map[domain.Source]bool{incoming.Source: true}
	for rows.Next() {
		var source domain.Source
		if err := rows.Scan(&source); err != nil {
			_ = rows.Close()
			return false, err
		}
		present[source] = true
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	for _, source := range required {
		if !present[source] {
			return false, nil
		}
	}
	return true, nil
}

// LatestCompleteWindow returns the highest complete window reconstructed from samples.
func (s *SQLiteRepository) LatestCompleteWindow(ctx context.Context, batchID string, required []domain.Source) (domain.SampleWindow, error) {
	if _, err := s.Batch(ctx, batchID); err != nil {
		return domain.SampleWindow{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT number, version FROM sample_windows WHERE batch_id = ? ORDER BY number DESC`, batchID)
	if err != nil {
		return domain.SampleWindow{}, err
	}
	type candidate struct{ number, version int64 }
	var candidates []candidate
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.number, &item.version); err != nil {
			_ = rows.Close()
			return domain.SampleWindow{}, err
		}
		candidates = append(candidates, item)
	}
	if err := rows.Close(); err != nil {
		return domain.SampleWindow{}, err
	}
	for _, item := range candidates {
		window, err := s.loadWindow(ctx, batchID, item.number, item.version)
		if err != nil {
			return domain.SampleWindow{}, err
		}
		if window.Complete(required) {
			return window, nil
		}
	}
	return domain.SampleWindow{}, domain.NewError(domain.CodeMissingSource, "window", "no complete evidence window is available")
}

func (s *SQLiteRepository) loadWindow(ctx context.Context, batchID string, number, version int64) (domain.SampleWindow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source, sequence, observed_at, raw_value, idempotency_key
        FROM samples WHERE batch_id = ? AND window_number = ?`, batchID, number)
	if err != nil {
		return domain.SampleWindow{}, err
	}
	defer rows.Close()
	window := domain.SampleWindow{BatchID: batchID, Number: number, Version: version, Samples: make(map[domain.Source]domain.SensorSample)}
	for rows.Next() {
		var sample domain.SensorSample
		var observed string
		if err := rows.Scan(&sample.Source, &sample.Sequence, &observed, &sample.RawValue, &sample.IdempotencyKey); err != nil {
			return domain.SampleWindow{}, err
		}
		sample.BatchID, sample.Window = batchID, number
		sample.ObservedAt, err = parseTime(observed)
		if err != nil {
			return domain.SampleWindow{}, err
		}
		window.Samples[sample.Source] = sample
	}
	return window, rows.Err()
}
