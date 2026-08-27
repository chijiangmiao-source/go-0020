package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"
)

// EvidenceValue is a calibrated member of a locked transition snapshot.
type EvidenceValue struct {
	Source     Source    `json:"source"`
	Sequence   int64     `json:"sequence"`
	ObservedAt time.Time `json:"observed_at"`
	Quantity   Quantity  `json:"quantity"`
}

// EvidenceSnapshot is immutable transition evidence in canonical source order.
type EvidenceSnapshot struct {
	BatchID    string          `json:"batch_id"`
	Stage      Stage           `json:"stage"`
	Window     int64           `json:"window"`
	StableFrom time.Time       `json:"stable_from"`
	LockedAt   time.Time       `json:"locked_at"`
	Values     []EvidenceValue `json:"values"`
	Digest     string          `json:"digest"`
}

// NewEvidenceSnapshot canonicalizes values and hashes the locked content.
func NewEvidenceSnapshot(batchID string, stage Stage, window int64, stableFrom, lockedAt time.Time, values []EvidenceValue) (EvidenceSnapshot, error) {
	canonical := append([]EvidenceValue(nil), values...)
	sort.Slice(canonical, func(i, j int) bool { return canonical[i].Source < canonical[j].Source })
	payload := struct {
		BatchID    string          `json:"batch_id"`
		Stage      Stage           `json:"stage"`
		Window     int64           `json:"window"`
		StableFrom time.Time       `json:"stable_from"`
		LockedAt   time.Time       `json:"locked_at"`
		Values     []EvidenceValue `json:"values"`
	}{batchID, stage, window, stableFrom.UTC(), lockedAt.UTC(), canonical}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return EvidenceSnapshot{}, err
	}
	hash := sha256.Sum256(encoded)
	return EvidenceSnapshot{
		BatchID: batchID, Stage: stage, Window: window,
		StableFrom: stableFrom.UTC(), LockedAt: lockedAt.UTC(), Values: canonical,
		Digest: hex.EncodeToString(hash[:]),
	}, nil
}

// Clone protects a locked snapshot from mutation.
func (s EvidenceSnapshot) Clone() EvidenceSnapshot {
	clone := s
	clone.Values = append([]EvidenceValue(nil), s.Values...)
	return clone
}

// Transition records the state change paired with a snapshot.
type Transition struct {
	BatchID        string    `json:"batch_id"`
	From           Stage     `json:"from"`
	To             Stage     `json:"to"`
	ReasonCode     string    `json:"reason_code"`
	SnapshotDigest string    `json:"snapshot_digest,omitempty"`
	Window         int64     `json:"window,omitempty"`
	OccurredAt     time.Time `json:"occurred_at"`
}
