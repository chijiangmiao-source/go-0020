package service_test

import (
	"archive-deacidification-chamber/internal/bootstrap"
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/service"
	"archive-deacidification-chamber/internal/storage"
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type serviceClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *serviceClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *serviceClock) Add(duration time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(duration)
	c.mu.Unlock()
}

type sequentialIDs struct {
	mu   sync.Mutex
	next int
}

func (g *sequentialIDs) NewID(prefix string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.next++
	return fmt.Sprintf("%s-%d", prefix, g.next), nil
}

func TestCreateBatchFreezesCatalogVersions(t *testing.T) {
	application, repository, _, _ := newServiceHarness(t)
	batch := createServiceBatch(t, application)
	if !batch.Frozen || batch.Stage != domain.StagePrecheck || batch.Version != 1 {
		t.Fatalf("unexpected frozen batch: %+v", batch)
	}
	batch.CalibrationVersions[domain.SourcePressure] = "changed"
	persisted, err := repository.Batch(context.Background(), batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.CalibrationVersions[domain.SourcePressure] != "identity-v1" {
		t.Fatal("caller mutated a frozen persisted version")
	}
}

func TestAdvanceLocksSnapshotAgainstLateSamples(t *testing.T) {
	application, repository, clock, _ := newServiceHarness(t)
	batch := createServiceBatch(t, application)
	submitServiceWindow(t, application, batch.ID, 1, nil)
	if _, err := application.Advance(context.Background(), batch.ID); !domain.HasCode(err, domain.CodeStabilityPending) {
		t.Fatalf("first stable window should start timer, got %v", err)
	}
	clock.Add(5 * time.Second)
	result, err := application.Advance(context.Background(), batch.ID)
	if err != nil || result.Batch.Stage != domain.StageReplacement || result.SnapshotDigest == "" {
		t.Fatalf("stable advance failed: %+v %v", result, err)
	}
	locked, err := repository.Snapshot(context.Background(), batch.ID, domain.StagePrecheck)
	if err != nil {
		t.Fatal(err)
	}
	submitServiceWindow(t, application, batch.ID, 2, map[domain.Source]int64{domain.SourcePressure: -3000})
	afterLate, err := repository.Snapshot(context.Background(), batch.ID, domain.StagePrecheck)
	if err != nil {
		t.Fatal(err)
	}
	if locked.Digest != afterLate.Digest || fmt.Sprint(locked.Values) != fmt.Sprint(afterLate.Values) {
		t.Fatal("late samples changed locked transition evidence")
	}
}

func TestStaleEvidencePersistsStabilityReset(t *testing.T) {
	application, repository, clock, _ := newServiceHarness(t)
	batch := createServiceBatch(t, application)
	submitServiceWindow(t, application, batch.ID, 1, nil)
	if _, err := application.Advance(context.Background(), batch.ID); !domain.HasCode(err, domain.CodeStabilityPending) {
		t.Fatalf("expected timer start, got %v", err)
	}
	clock.Add(2*time.Minute + time.Nanosecond)
	if _, err := application.Advance(context.Background(), batch.ID); !domain.HasCode(err, domain.CodeStaleSample) {
		t.Fatalf("expected stale evidence, got %v", err)
	}
	persisted, err := repository.Batch(context.Background(), batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.StableSince != nil {
		t.Fatal("stale evidence did not clear the persisted stability baseline")
	}
}

func TestPauseResumeThenSevereIsolation(t *testing.T) {
	application, repository, _, _ := newServiceHarness(t)
	batch := createServiceBatch(t, application)
	submitServiceWindow(t, application, batch.ID, 1, map[domain.Source]int64{domain.SourceHumidity: 34999})
	if _, err := application.Advance(context.Background(), batch.ID); !domain.HasCode(err, domain.CodePaused) {
		t.Fatalf("one-unit humidity breach should pause, got %v", err)
	}
	paused, _ := repository.Batch(context.Background(), batch.ID)
	if paused.Stage != domain.StagePaused || paused.Checkpoint != domain.StagePrecheck {
		t.Fatalf("pause checkpoint lost: %+v", paused)
	}
	resumed, err := application.Resume(context.Background(), batch.ID, "operator_confirmed")
	if err != nil || resumed.Stage != domain.StagePrecheck || resumed.StableSince != nil {
		t.Fatalf("resume failed: %+v %v", resumed, err)
	}
	submitServiceWindow(t, application, batch.ID, 2, map[domain.Source]int64{domain.SourceConcentration: 200001})
	if _, err := application.Advance(context.Background(), batch.ID); !domain.HasCode(err, domain.CodeQuarantined) {
		t.Fatalf("severe concentration should quarantine, got %v", err)
	}
	if _, err := application.Resume(context.Background(), batch.ID, "late"); !domain.HasCode(err, domain.CodeInvalidTransition) {
		t.Fatalf("quarantine should reject recovery, got %v", err)
	}
}

func TestRetestReleaseAndSingleConsumption(t *testing.T) {
	application, repository, clock, versions := newServiceHarness(t)
	stable := clock.Now().Add(-5 * time.Second)
	batch := domain.TreatmentBatch{
		ID: "retest-batch", MaterialCategory: "古籍", LoadCount: 3,
		RecipeVersion: bootstrap.DefaultRecipeVersion, CalibrationVersions: versions,
		Stage: domain.StageRetest, Checkpoint: domain.StageRetest, Version: 1, Frozen: true,
		StableSince: &stable, CreatedAt: clock.Now(), UpdatedAt: clock.Now(),
	}
	if err := repository.CreateBatch(context.Background(), batch); err != nil {
		t.Fatal(err)
	}
	submitServiceWindow(t, application, batch.ID, 1, nil)
	readings := []domain.RetestReading{
		{Point: "A", Value: domain.Quantity{Value: 7000, Unit: domain.UnitMilliPH}},
		{Point: "A", Value: domain.Quantity{Value: 7500, Unit: domain.UnitMilliPH}},
		{Point: "B", Value: domain.Quantity{Value: 8500, Unit: domain.UnitMilliPH}},
		{Point: "C", Value: domain.Quantity{Value: 7600, Unit: domain.UnitMilliPH}},
	}
	persisted, err := application.AddRetests(context.Background(), batch.ID, readings)
	if err != nil || len(persisted) != 3 {
		t.Fatalf("distinct retests: %d %v", len(persisted), err)
	}
	certificate, replayed, err := application.Release(context.Background(), batch.ID)
	if err != nil || replayed || certificate.ID == "" {
		t.Fatalf("first release: %+v replay=%v err=%v", certificate, replayed, err)
	}
	replayedCertificate, replayed, err := application.Release(context.Background(), batch.ID)
	if err != nil || !replayed || replayedCertificate.ID != certificate.ID {
		t.Fatalf("release replay: %+v replay=%v err=%v", replayedCertificate, replayed, err)
	}
	first, err := application.ConsumeCertificate(context.Background(), certificate.ID, "consume-winner")
	if err != nil || first.Replayed || first.Certificate.ConsumedAt == nil {
		t.Fatalf("first consume: %+v %v", first, err)
	}
	replay, err := application.ConsumeCertificate(context.Background(), certificate.ID, "consume-winner")
	if err != nil || !replay.Replayed {
		t.Fatalf("winner replay: %+v %v", replay, err)
	}
	if _, err := application.ConsumeCertificate(context.Background(), certificate.ID, "loser"); !domain.HasCode(err, domain.CodeCertificateConsumed) {
		t.Fatalf("second key must lose, got %v", err)
	}
}

func newServiceHarness(t *testing.T) (*service.Service, *storage.SQLiteRepository, *serviceClock, map[domain.Source]string) {
	t.Helper()
	recipe := bootstrap.DefaultRecipe()
	calibrations := bootstrap.DefaultCalibrations()
	catalog, err := service.NewCatalog([]domain.ProcessRecipe{recipe}, calibrations)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := storage.OpenSQLite(filepath.Join(t.TempDir(), "service.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	clock := &serviceClock{now: time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)}
	return service.New(repository, catalog, clock, &sequentialIDs{}), repository, clock, bootstrap.DefaultCalibrationVersions()
}

func createServiceBatch(t *testing.T, application *service.Service) domain.TreatmentBatch {
	t.Helper()
	batch, err := application.CreateBatch(context.Background(), service.CreateBatchRequest{
		MaterialCategory: "线装古籍", LoadCount: 24, RecipeVersion: bootstrap.DefaultRecipeVersion,
		CalibrationVersions: bootstrap.DefaultCalibrationVersions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return batch
}

func submitServiceWindow(t *testing.T, application *service.Service, batchID string, window int64, overrides map[domain.Source]int64) {
	t.Helper()
	values := map[domain.Source]int64{
		domain.SourcePressure: 0, domain.SourceTemperature: 22000, domain.SourceHumidity: 45000,
		domain.SourceConcentration: 50, domain.SourcePump: 0,
	}
	for source, value := range overrides {
		values[source] = value
	}
	for index, source := range domain.RequiredSources {
		_, err := application.SubmitSample(context.Background(), batchID, service.SubmitSampleRequest{
			Source: source, Sequence: window, Window: window, ObservedAt: time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC),
			RawValue: values[source], IdempotencyKey: fmt.Sprintf("%s-%d", source, window), ExpectedVersion: int64(index),
		})
		if err != nil {
			t.Fatalf("submit %s: %v", source, err)
		}
	}
}
