package hosts

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
)

// Fake is a single-writer host. Its zero value is an empty host.
// Keep it across controller restarts and edit Present between calls
// to simulate resources disappearing or changing owners.
type Fake struct {
	Present     Inventory
	Unavailable bool
	Stale       bool

	revision Revision
	issued   map[AttemptID]Allocation
	next     uint64
}

func (f *Fake) IssuedAllocations(current Revision) (map[AttemptID]Allocation, error) {
	if err := f.CheckHistory(current, nil); err != nil {
		return nil, err
	}
	return maps.Clone(f.issued), nil
}

func (f *Fake) CheckHistory(current Revision, save func(Revision) error) error {
	if current != f.revision {
		return ErrOwnership
	}
	if save == nil {
		return nil
	}
	next := Revision(rand.Text())
	if err := save(next); err != nil {
		return err
	}
	f.revision = next
	return nil
}

func (f *Fake) ready(ctx context.Context) error {
	if f.Unavailable {
		return ErrUnavailable
	}
	if f.Stale {
		return ErrStale
	}
	return ctx.Err()
}

func (f *Fake) Provision(ctx context.Context, id AttemptID) (Allocation, error) {
	return f.ProvisionAt(ctx, id, "")
}

func (f *Fake) ProvisionAt(ctx context.Context, id AttemptID, current Revision) (Allocation, error) {
	if err := f.CheckHistory(current, nil); err != nil {
		return Allocation{}, err
	}
	if err := f.ready(ctx); err != nil {
		return Allocation{}, err
	}
	if !id.Valid() {
		return Allocation{}, ErrInvalidAttempt
	}
	if a, ok := f.issued[id]; ok {
		return a, nil
	}
	if hasOwner(f.Present.Workers, id) || hasOwner(f.Present.Workspaces, id) {
		return Allocation{}, ErrOwnership
	}
	if f.issued == nil {
		f.issued = make(map[AttemptID]Allocation)
	}
	if f.Present.Workers == nil {
		f.Present.Workers = make(map[WorkerID]AttemptID)
	}
	if f.Present.Workspaces == nil {
		f.Present.Workspaces = make(map[WorkspaceID]AttemptID)
	}
	a := f.nextAllocation(id)
	f.issued[id] = a
	f.Present.Workers[a.Worker] = id
	f.Present.Workspaces[a.Workspace] = id
	return a, nil
}

func hasOwner[K comparable](resources map[K]AttemptID, id AttemptID) bool {
	for _, owner := range resources {
		if owner == id {
			return true
		}
	}
	return false
}

func (f *Fake) nextAllocation(id AttemptID) Allocation {
	for {
		f.next++
		a := Allocation{
			Attempt:   id,
			Worker:    WorkerID(fmt.Sprintf("worker-%d", f.next)),
			Workspace: WorkspaceID(fmt.Sprintf("workspace-%d", f.next)),
		}
		_, workerExists := f.Present.Workers[a.Worker]
		_, workspaceExists := f.Present.Workspaces[a.Workspace]
		if !workerExists && !workspaceExists {
			return a
		}
	}
}

func (f *Fake) Inventory(ctx context.Context) (Inventory, error) {
	if err := f.ready(ctx); err != nil {
		return Inventory{}, err
	}
	return Inventory{
		Workers:    maps.Clone(f.Present.Workers),
		Workspaces: maps.Clone(f.Present.Workspaces),
	}, nil
}

func (f *Fake) Cleanup(ctx context.Context, a Allocation) error {
	if err := f.ready(ctx); err != nil {
		return err
	}
	if issued, ok := f.issued[a.Attempt]; !ok || issued != a {
		return ErrOwnership
	}
	if owner, ok := f.Present.Workers[a.Worker]; ok && owner != a.Attempt {
		return ErrOwnership
	}
	if owner, ok := f.Present.Workspaces[a.Workspace]; ok && owner != a.Attempt {
		return ErrOwnership
	}
	delete(f.Present.Workers, a.Worker)
	delete(f.Present.Workspaces, a.Workspace)
	return nil
}
