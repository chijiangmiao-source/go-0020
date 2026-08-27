package domain_test

import (
	"archive-deacidification-chamber/internal/domain"
	"math"
	"testing"
	"time"
)

func TestRangeUsesClosedEndpoints(t *testing.T) {
	interval := domain.Range{Min: 10, Max: 20, Unit: domain.UnitPPM}
	for _, value := range []int64{10, 20} {
		if !interval.Contains(domain.Quantity{Value: value, Unit: domain.UnitPPM}) {
			t.Fatalf("endpoint %d should be accepted", value)
		}
	}
	if interval.Contains(domain.Quantity{Value: 9, Unit: domain.UnitPPM}) || interval.Contains(domain.Quantity{Value: 21, Unit: domain.UnitPPM}) {
		t.Fatal("a value one scaled unit outside should be rejected")
	}
}

func TestCalibrationRoundsHalfAwayFromZero(t *testing.T) {
	calibration := domain.Calibration{
		Source: domain.SourcePressure, Version: "v1", Numerator: 1, Denominator: 2,
		InputMin: -10, InputMax: 10, Unit: domain.UnitPascal,
		Rounding: domain.RoundHalfAway, Enabled: true,
	}
	positive, err := calibration.Apply(1)
	if err != nil || positive.Value != 1 {
		t.Fatalf("positive half: value=%d err=%v", positive.Value, err)
	}
	negative, err := calibration.Apply(-1)
	if err != nil || negative.Value != -1 {
		t.Fatalf("negative half: value=%d err=%v", negative.Value, err)
	}
}

func TestCalibrationChecksInputAndOverflow(t *testing.T) {
	calibration := domain.Calibration{
		Source: domain.SourcePressure, Version: "v1", Numerator: 2, Denominator: 1,
		InputMin: 0, InputMax: math.MaxInt64, Unit: domain.UnitPascal,
		Rounding: domain.RoundTowardZero, Enabled: true,
	}
	if _, err := calibration.Apply(-1); !domain.HasCode(err, domain.CodeOutOfRange) {
		t.Fatalf("expected input range error, got %v", err)
	}
	if _, err := calibration.Apply(math.MaxInt64); !domain.HasCode(err, domain.CodeOverflow) {
		t.Fatalf("expected checked overflow, got %v", err)
	}
}

func TestEvidenceSnapshotIsCanonicalAndDetached(t *testing.T) {
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	values := []domain.EvidenceValue{
		{Source: domain.SourceTemperature, Sequence: 2, ObservedAt: now, Quantity: domain.Quantity{Value: 22000, Unit: domain.UnitMilliCelsius}},
		{Source: domain.SourcePressure, Sequence: 1, ObservedAt: now, Quantity: domain.Quantity{Value: 0, Unit: domain.UnitPascal}},
	}
	first, err := domain.NewEvidenceSnapshot("b1", domain.StagePrecheck, 1, now, now, values)
	if err != nil {
		t.Fatal(err)
	}
	second, err := domain.NewEvidenceSnapshot("b1", domain.StagePrecheck, 1, now, now, []domain.EvidenceValue{values[1], values[0]})
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != second.Digest || first.Values[0].Source != domain.SourcePressure {
		t.Fatal("snapshot should use canonical source order")
	}
	values[0].Quantity.Value = 1
	if first.Values[1].Quantity.Value != 22000 {
		t.Fatal("snapshot retained mutable caller storage")
	}
}
