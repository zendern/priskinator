// Package sink defines where evidence records are stored. Each kind of store
// is a package under this one (ADR 0030).
package sink

import (
	"context"
	"errors"

	"github.com/zendern/priskinator/internal/evidence"
)

// Sink stores evidence records and never replaces one. Put succeeds when the
// same record is already stored, so a caller can retry, and fails when
// something else is stored under its key. A store that can't read back takes
// the key as proof instead, because the key holds the content's hash (ADR 0043).
type Sink interface {
	Put(ctx context.Context, r evidence.Record) error
}

// ErrConflict is returned when a different record is already stored under the
// same key.
var ErrConflict = errors.New("a different record is already stored")
