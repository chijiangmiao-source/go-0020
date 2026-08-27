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

func TestSampleIdempotencyReplayAndConflict(t *testing.T) {
	repository := newRepository(t, nil)
	sample := storageSample(domain.SourcePressure, 1, 1, "key-1")
	command := storage.SubmitSampleCommand{Sample: sample, ExpectedVersion: 0, RequiredSources: []domain.Source{domain.SourcePressure}}
	first, err := repository.SubmitSample(context.Background(), command)
	if err != nil || first.Replayed || first.WindowVersion != 1 {
		t.Fatalf("first submit: %+v %v", first, err)
	}
	replay, err := repository.SubmitSample(context.Background(), command)
	if err != nil || !replay.Replayed || replay.WindowVersion != first.WindowVersion {
		t.Fatalf("safe replay: %+v %v", replay, err)
	}
	command.Sample.RawValue++
	if _, err := repository.SubmitSample(context.Background(), command); !domain.HasCode(err, domain.CodeIdempotencyConflict) {
		t.Fatalf("different payload should conflict, got %v", err)
	}
}

func TestSampleSequenceMustIncrease(t *testing.T) {
	repository := newRepository(t, nil)
	first := storage.SubmitSampleCommand{
		Sample: storageSample(domain.SourcePressure, 2, 1, "key-1"), ExpectedVersion: 0,
		RequiredSources: []domain.Source{domain.SourcePressure, domain.SourceHumidity},
	}
	if _, err := repository.SubmitSample(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	second := storage.SubmitSampleCommand{
		Sample: storageSample(domain.SourcePressure, 1, 2, "key-2"), ExpectedVersion: 0,
		RequiredSources: []domain.Source{domain.SourcePressure},
	}
	if _, err := repository.SubmitSample(context.Background(), second); !domain.HasCode(err, domain.CodeSequenceConflict) {
		t.Fatalf("backward sequence should fail, got %v", err)
	}
}

func TestConcurrentCompletionHasOneOptimisticWinner(t *testing.T) {
	repository := newRepository(t, nil)
	ctx := context.Background()
	for index, source := range domain.RequiredSources[:4] {
		_, err := repository.SubmitSample(ctx, storage.SubmitSampleCommand{
			Sample: storageSample(source, 1, 1, "setup-"+string(source)), ExpectedVersion: int64(index), RequiredSources: domain.RequiredSources,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for index := 0; index < 2; index++ {
		go func(sequence int64) {
			<-start
			_, err := repository.SubmitSample(ctx, storage.SubmitSampleCommand{
				Sample:          storageSample(domain.SourcePump, sequence, 1, "winner-key-"+time.Unix(sequence, 0).Format(time.RFC3339)),
				ExpectedVersion: 4, RequiredSources: domain.RequiredSources,
			})
			results <- err
		}(int64(index + 1))
	}
	close(start)
	successes := 0
	for index := 0; index < 2; index++ {
		if err := <-results; err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("expected one optimistic winner, got %d", successes)
	}
	window, err := repository.LatestCompleteWindow(ctx, "batch-1", domain.RequiredSources)
	if err != nil || !window.Complete(domain.RequiredSources) || window.Version != 5 {
		t.Fatalf("winning window: %+v %v", window, err)
	}
}

func TestFaultLeavesNoPartialSampleAndEventsResume(t *testing.T) {
	injected := errors.New("injected sample failure")
	faults := &singleFault{point: storage.FaultAfterSampleValidation, err: injected}
	repository := newRepository(t, faults)
	command := storage.SubmitSampleCommand{
		Sample: storageSample(domain.SourcePressure, 1, 1, "retry-key"), ExpectedVersion: 0,
		RequiredSources: []domain.Source{domain.SourcePressure},
	}
	if _, err := repository.SubmitSample(context.Background(), command); !errors.Is(err, injected) {
		t.Fatalf("expected injected error, got %v", err)
	}
	receipt, err := repository.SubmitSample(context.Background(), command)
	if err != nil || receipt.WindowVersion != 1 || receipt.Replayed {
		t.Fatalf("retry should see no partial state: %+v %v", receipt, err)
	}
	events, err := repository.Events(context.Background(), "batch-1", 0)
	if err != nil || len(events) != 2 {
		t.Fatalf("created and accepted events: %d %v", len(events), err)
	}
	continued, err := repository.Events(context.Background(), "batch-1", events[0].Sequence)
	if err != nil || len(continued) != 1 || continued[0].Type != "sample.accepted" {
		t.Fatalf("event continuation: %+v %v", continued, err)
	}
}

type singleFault struct {
	mu    sync.Mutex
	point storage.FaultPoint
	err   error
	fired bool
}

func (f *singleFault) Check(point storage.FaultPoint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if point == f.point && !f.fired {
		f.fired = true
		return f.err
	}
	return nil
}

func newRepository(t *testing.T, faults storage.FaultInjector) *storage.SQLiteRepository {
	t.Helper()
	repository, err := storage.OpenSQLite(filepath.Join(t.TempDir(), "repository.db"), faults)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	batch := domain.TreatmentBatch{
		ID: "batch-1", MaterialCategory: "古籍", LoadCount: 1, RecipeVersion: "v1",
		CalibrationVersions: map[domain.Source]string{}, Stage: domain.StagePrecheck,
		Checkpoint: domain.StagePrecheck, Version: 1, Frozen: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := repository.CreateBatch(context.Background(), batch); err != nil {
		t.Fatal(err)
	}
	return repository
}

func storageSample(source domain.Source, sequence, window int64, key string) domain.SensorSample {
	return domain.SensorSample{
		BatchID: "batch-1", Source: source, Sequence: sequence, Window: window,
		ObservedAt: time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC), RawValue: 1, IdempotencyKey: key,
	}
}
