package storage

// FaultPoint names a transaction boundary supported by persistent adapters.
type FaultPoint string

const (
	FaultAfterSampleValidation FaultPoint = "after_sample_validation"
	FaultBeforeSnapshotLock    FaultPoint = "before_snapshot_lock"
	FaultBeforeTransition      FaultPoint = "before_transition_commit"
	FaultBeforeConsume         FaultPoint = "before_certificate_consume"
)

// FaultInjector enables deterministic rollback tests without affecting production logic.
type FaultInjector interface {
	Check(FaultPoint) error
}

type noFaults struct{}

func (noFaults) Check(FaultPoint) error { return nil }
