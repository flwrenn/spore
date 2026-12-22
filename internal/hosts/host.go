// Package hosts tracks the disposable worker and workspace assigned to a job attempt.
package hosts

import (
	"context"
	"errors"
	"unicode"
	"unicode/utf8"
)

type Revision string
type AttemptID string
type WorkerID string
type WorkspaceID string

func (id AttemptID) Valid() bool {
	if id == "" || !utf8.ValidString(string(id)) {
		return false
	}
	for _, r := range id {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// An Allocation binds an attempt to the IDs issued by one host, even after cleanup.
// A host never issues the same worker or workspace ID to another attempt.
type Allocation struct {
	Attempt   AttemptID
	Worker    WorkerID
	Workspace WorkspaceID
}

// Inventory is a snapshot of present resources. An empty attempt ID marks an unowned resource.
type Inventory struct {
	Workers    map[WorkerID]AttemptID
	Workspaces map[WorkspaceID]AttemptID
}

var (
	ErrInvalidAttempt = errors.New("hosts: invalid attempt ID")
	ErrUnavailable    = errors.New("hosts: inventory unavailable")
	ErrStale          = errors.New("hosts: stale inventory")
	ErrOwnership      = errors.New("hosts: resource ownership does not match allocation")
)

// A Host refuses changes when it cannot verify its inventory.
type Host interface {
	// IssuedAllocations returns a detached copy of the host's replies at
	// the current revision, including allocations that have been cleaned up.
	IssuedAllocations(current Revision) (map[AttemptID]Allocation, error)
	// CheckHistory compares the controller's revision with the host's local
	// record, even when inventory is unavailable. Only an unbound host accepts
	// an empty revision. If save is supplied, advance only after it succeeds.
	// Hold off other callers meanwhile, so one revision is never saved twice.
	CheckHistory(current Revision, save func(next Revision) error) error
	// Provision is for standalone requests on an unbound host.
	Provision(context.Context, AttemptID) (Allocation, error)
	// ProvisionAt requires the current revision, even on retry. It returns the
	// original allocation on retry without recreating missing resources.
	// A matching owner label alone cannot establish that a request is a retry.
	ProvisionAt(context.Context, AttemptID, Revision) (Allocation, error)
	// Inventory must return an error if it cannot report a current,
	// complete view of workers and workspaces.
	Inventory(context.Context) (Inventory, error)
	// Cleanup verifies the allocation and both owners before removing either
	// resource. Repeating cleanup for the same allocation is safe.
	Cleanup(context.Context, Allocation) error
}
