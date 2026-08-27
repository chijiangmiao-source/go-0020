// Package service coordinates domain decisions with explicit atomic storage boundaries.
package service

import (
	"archive-deacidification-chamber/internal/process"
	"archive-deacidification-chamber/internal/storage"
	"crypto/rand"
	"encoding/hex"
	"io"
)

// IDGenerator makes identifiers deterministic in tests and unpredictable in production.
type IDGenerator interface {
	NewID(prefix string) (string, error)
}

// RandomIDs uses cryptographic random bytes and contains no process state.
type RandomIDs struct{}

// NewID returns a compact prefixed identifier.
func (RandomIDs) NewID(prefix string) (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(buffer), nil
}

// Close releases the persistent adapter used by the runnable application.
func (s *Service) Close() error {
	if closer, ok := s.repository.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

// Service is the reachable application boundary for HTTP and future scanners.
type Service struct {
	repository storage.Repository
	catalog    *Catalog
	clock      process.Clock
	ids        IDGenerator
	evaluator  *process.Evaluator
	machine    process.Machine
	retests    process.RetestValidator
}

// New wires the process engine to a repository implementation.
func New(repository storage.Repository, catalog *Catalog, clock process.Clock, ids IDGenerator) *Service {
	if ids == nil {
		ids = RandomIDs{}
	}
	return &Service{
		repository: repository, catalog: catalog, clock: clock, ids: ids,
		evaluator: process.NewEvaluator(clock, catalog),
	}
}
