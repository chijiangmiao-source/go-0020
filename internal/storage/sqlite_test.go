package storage_test

import (
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/storage"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestSQLiteRecoversBatchWindowAndEventsAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.db")
	repository := openSQLiteBatch(t, path, nil)
	command := storage.SubmitSampleCommand{
		Sample:          storageSample(domain.SourcePressure, 1, 1, "durable-key"),
		ExpectedVersion: 0, RequiredSources: []domain.Source{domain.SourcePressure},
	}
	receipt, err := repository.SubmitSample(context.Background(), command)
	if err != nil || !receipt.Complete {
		t.Fatalf("submit durable sample: %+v %v", receipt, err)
	}
	stableFrom := time.Date(2026, 8, 27, 10, 0, 2, 0, time.UTC)
	stableBatch, err := repository.Batch(context.Background(), "batch-1")
	if err != nil {
		t.Fatal(err)
	}
	stableBatch.StableSince = &stableFrom
	stableBatch.UpdatedAt = stableFrom
	if _, err := repository.CommitState(context.Background(), storage.StateCommit{
		ExpectedVersion: stableBatch.Version,
		Batch:           stableBatch,
		Transition: domain.Transition{
			BatchID: stableBatch.ID, From: stableBatch.Stage, To: stableBatch.Stage,
			ReasonCode: "stability_started", OccurredAt: stableFrom,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.OpenSQLite(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	batch, err := reopened.Batch(context.Background(), "batch-1")
	if err != nil || batch.Stage != domain.StagePrecheck || !batch.Frozen || batch.StableSince == nil || !batch.StableSince.Equal(stableFrom) {
		t.Fatalf("recovered batch: %+v %v", batch, err)
	}
	window, err := reopened.LatestCompleteWindow(context.Background(), "batch-1", []domain.Source{domain.SourcePressure})
	if err != nil || window.Version != 1 || window.Samples[domain.SourcePressure].IdempotencyKey != "durable-key" {
		t.Fatalf("recovered window: %+v %v", window, err)
	}
	replay, err := reopened.SubmitSample(context.Background(), command)
	if err != nil || !replay.Replayed || replay.WindowVersion != 1 {
		t.Fatalf("recovered idempotency result: %+v %v", replay, err)
	}
	events, err := reopened.Events(context.Background(), "batch-1", 0)
	if err != nil || len(events) != 3 || events[1].Type != "sample.accepted" || events[2].Type != "batch.transitioned" {
		t.Fatalf("recovered events: %+v %v", events, err)
	}
}

func TestSQLiteSnapshotFaultRollsBackAndCanRetryAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot-fault.db")
	injected := errors.New("snapshot transaction interrupted")
	repository := openSQLiteBatch(t, path, &singleFault{point: storage.FaultBeforeSnapshotLock, err: injected})
	command := stateCommit(t, domain.StageReplacement)
	if _, err := repository.CommitState(context.Background(), command); !errors.Is(err, injected) {
		t.Fatalf("expected injected snapshot error, got %v", err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.OpenSQLite(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	batch, err := reopened.Batch(context.Background(), "batch-1")
	if err != nil || batch.Stage != domain.StagePrecheck || batch.Version != 1 {
		t.Fatalf("fault left partial batch state: %+v %v", batch, err)
	}
	if _, err := reopened.Snapshot(context.Background(), "batch-1", domain.StagePrecheck); !domain.HasCode(err, domain.CodeNotFound) {
		t.Fatalf("fault left partial snapshot: %v", err)
	}
	updated, err := reopened.CommitState(context.Background(), command)
	if err != nil || updated.Stage != domain.StageReplacement || updated.Version != 2 {
		t.Fatalf("safe retry failed: %+v %v", updated, err)
	}
	if _, err := reopened.Snapshot(context.Background(), "batch-1", domain.StagePrecheck); err != nil {
		t.Fatalf("retry did not lock snapshot: %v", err)
	}
}

func TestSQLiteConsumeFaultPreservesSingleUseCertificate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "consume-fault.db")
	injected := errors.New("consume transaction interrupted")
	repository := openSQLiteBatch(t, path, &singleFault{point: storage.FaultBeforeConsume, err: injected})
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	batch, err := repository.Batch(context.Background(), "batch-1")
	if err != nil {
		t.Fatal(err)
	}
	batch.Stage = domain.StageReleased
	batch.TerminalReason = "retests_passed"
	transition := domain.Transition{BatchID: batch.ID, From: domain.StageRetest, To: domain.StageReleased, ReasonCode: "retests_passed", OccurredAt: now}
	certificate := domain.ReleaseCertificate{ID: "cert-1", BatchID: batch.ID, Digest: "digest", IssuedAt: now}
	if _, replayed, err := repository.CommitRelease(context.Background(), storage.ReleaseCommit{
		ExpectedVersion: 1, Batch: batch, Transition: transition, Certificate: certificate,
	}); err != nil || replayed {
		t.Fatalf("issue certificate: replay=%v err=%v", replayed, err)
	}
	if _, err := repository.ConsumeCertificate(context.Background(), certificate.ID, "winner", now); !errors.Is(err, injected) {
		t.Fatalf("expected consume fault, got %v", err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.OpenSQLite(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	before, err := reopened.Certificate(context.Background(), certificate.ID)
	if err != nil || before.ConsumedAt != nil {
		t.Fatalf("fault persisted partial consumption: %+v %v", before, err)
	}
	first, err := reopened.ConsumeCertificate(context.Background(), certificate.ID, "winner", now)
	if err != nil || first.Replayed || first.Certificate.ConsumedAt == nil {
		t.Fatalf("consume retry: %+v %v", first, err)
	}
	replay, err := reopened.ConsumeCertificate(context.Background(), certificate.ID, "winner", now.Add(time.Second))
	if err != nil || !replay.Replayed {
		t.Fatalf("winner replay: %+v %v", replay, err)
	}
	if _, err := reopened.ConsumeCertificate(context.Background(), certificate.ID, "loser", now); !domain.HasCode(err, domain.CodeCertificateConsumed) {
		t.Fatalf("loser should observe consumed certificate: %v", err)
	}
}

func TestSQLiteConcurrentWindowCompletionHasOneWinner(t *testing.T) {
	repository := openSQLiteBatch(t, filepath.Join(t.TempDir(), "concurrent.db"), nil)
	defer repository.Close()
	ctx := context.Background()
	for index, source := range domain.RequiredSources[:4] {
		_, err := repository.SubmitSample(ctx, storage.SubmitSampleCommand{
			Sample:          storageSample(source, 1, 1, "sqlite-setup-"+string(source)),
			ExpectedVersion: int64(index), RequiredSources: domain.RequiredSources,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for sequence := int64(1); sequence <= 2; sequence++ {
		wait.Add(1)
		go func(sequence int64) {
			defer wait.Done()
			<-start
			_, err := repository.SubmitSample(ctx, storage.SubmitSampleCommand{
				Sample:          storageSample(domain.SourcePump, sequence, 1, "sqlite-winner-"+time.Unix(sequence, 0).Format(time.RFC3339)),
				ExpectedVersion: 4, RequiredSources: domain.RequiredSources,
			})
			results <- err
		}(sequence)
	}
	close(start)
	wait.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("expected one SQLite optimistic winner, got %d", successes)
	}
}

func openSQLiteBatch(t *testing.T, path string, faults storage.FaultInjector) *storage.SQLiteRepository {
	t.Helper()
	repository, err := storage.OpenSQLite(path, faults)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	batch := domain.TreatmentBatch{
		ID: "batch-1", MaterialCategory: "古籍", LoadCount: 1, RecipeVersion: "v1",
		CalibrationVersions: map[domain.Source]string{}, Stage: domain.StagePrecheck,
		Checkpoint: domain.StagePrecheck, Version: 1, Frozen: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := repository.CreateBatch(context.Background(), batch); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	return repository
}

func stateCommit(t *testing.T, to domain.Stage) storage.StateCommit {
	t.Helper()
	now := time.Date(2026, 8, 27, 10, 0, 5, 0, time.UTC)
	batch := domain.TreatmentBatch{
		ID: "batch-1", MaterialCategory: "古籍", LoadCount: 1, RecipeVersion: "v1",
		CalibrationVersions: map[domain.Source]string{}, Stage: to, Checkpoint: to,
		Version: 1, Frozen: true, CreatedAt: now.Add(-time.Hour), UpdatedAt: now,
	}
	snapshot, err := domain.NewEvidenceSnapshot(batch.ID, domain.StagePrecheck, 1, now.Add(-time.Second), now, []domain.EvidenceValue{
		{Source: domain.SourcePressure, Sequence: 1, ObservedAt: now, Quantity: domain.Quantity{Value: 0, Unit: domain.UnitPascal}},
	})
	if err != nil {
		t.Fatal(err)
	}
	transition := domain.Transition{
		BatchID: batch.ID, From: domain.StagePrecheck, To: to, ReasonCode: "interlocks_satisfied",
		SnapshotDigest: snapshot.Digest, Window: 1, OccurredAt: now,
	}
	return storage.StateCommit{ExpectedVersion: 1, Batch: batch, Transition: transition, Snapshot: &snapshot}
}
