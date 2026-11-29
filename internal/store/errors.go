package store

import "errors"

// ErrNotFound is returned by store implementations when a requested row does
// not exist (or a mutation targets an absent row). Implementations MUST wrap
// it with %w so callers can test with errors.Is, and MUST NOT leak
// driver-specific error types across the interface boundary.
var ErrNotFound = errors.New("not found")

// ErrDuplicate is returned by store implementations when a unique constraint
// violation occurs (e.g. UNIQUE(provider_id, model_id)). Implementations MUST wrap
// it with %w so callers can test with errors.Is.
var ErrDuplicate = errors.New("duplicate")

// ErrLiveThread is returned by store implementations when an operation
// refuses to mutate a group's live thread — deleting it is refused (archive
// it by starting a successor instead, add-group-threads design D5).
// Implementations MUST wrap it with %w so callers can test with errors.Is.
var ErrLiveThread = errors.New("live thread")
