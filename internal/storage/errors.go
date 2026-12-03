// Package storage provides the repositories shared by the SIGMA core nodes:
// HLR subscribers, EIR equipment, SMSC messages and CDRs.
package storage

import "errors"

// Repository errors.
var (
	ErrNotFound    = errors.New("storage: not found")
	ErrConflict    = errors.New("storage: already exists")
	ErrInvalid     = errors.New("storage: invalid record")
	ErrCapacity    = errors.New("storage: capacity exceeded")
	ErrUnavailable = errors.New("storage: backend unavailable")
)
