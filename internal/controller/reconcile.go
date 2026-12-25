package controller

import (
	"context"
	"fmt"

	"github.com/flwrenn/spore/internal/hosts"
	"github.com/flwrenn/spore/internal/scheduler"
)

// Reconcile observes the host without deleting or provisioning resources.
// Apply and Provision stay blocked after a failed check or save.
func (c *Controller) Reconcile(ctx context.Context) error {
	c.needsReconcile = true
	s := c.Snapshot()
	inv, err := c.inventory(ctx, s)
	if err != nil {
		return err
	}
	var events []string
	quarantine := false
	for _, job := range s.Active {
		if job.Phase == "quarantined" {
			quarantine = true
		} else if job.Phase != "cleaning" {
			continue
		}
		a := c.saved.Reservations[hosts.AttemptID(job.ID)]
		_, worker := inv.Workers[a.Worker]
		_, disk := inv.Workspaces[a.Workspace]
		switch {
		case !worker && !disk:
			events = append(events, "cleanup "+job.ID+" ok")
		case worker != disk && job.Phase == "cleaning":
			quarantine = true
			events = append(events, "cleanup "+job.ID+" failed")
		}
	}
	if err := c.record(quarantine, events...); err != nil {
		return err
	}
	c.needsReconcile = false
	return nil
}

type inventory struct {
	hosts.Inventory
	pendingReply             hosts.AttemptID
	workerClaims, diskClaims map[hosts.AttemptID]int
	legacyWorkers            map[hosts.WorkerID]bool
	legacyDisks              map[hosts.WorkspaceID]bool
}

func (c *Controller) inventory(ctx context.Context, s scheduler.Snapshot) (inventory, error) {
	present, err := c.host.Inventory(ctx)
	if err != nil {
		return inventory{}, err
	}
	issued, err := c.host.IssuedAllocations(c.saved.Revision)
	if err != nil {
		return inventory{}, err
	}
	inv := inventory{
		Inventory:    present,
		workerClaims: claims(present.Workers),
		diskClaims:   claims(present.Workspaces),
	}
	for _, job := range s.Waiting {
		id := hosts.AttemptID(job.ID)
		if _, ok := issued[id]; ok || inv.workerClaims[id]+inv.diskClaims[id] != 0 {
			return inventory{}, fmt.Errorf("waiting job %q: %w", id, hosts.ErrOwnership)
		}
	}
	for _, job := range s.Completed {
		id := hosts.AttemptID(job.ID)
		if inv.workerClaims[id]+inv.diskClaims[id] != 0 {
			return inventory{}, fmt.Errorf("completed job %q: %w", id, hosts.ErrOwnership)
		}
		a, ok := issued[id]
		unrequested := job.Diagnostics == "skipped" // cancelled before dispatch
		if unrequested && !ok {
			continue
		}
		released, kept := c.saved.Released[id]
		if unrequested || (kept && a != released) || (!kept && !c.saved.validAllocation(id, a)) {
			return inventory{}, fmt.Errorf("record of completed job %q: %w", id, hosts.ErrOwnership)
		}
		if err := inv.check(a); err != nil {
			return inventory{}, err
		}
		if !kept {
			if inv.legacyWorkers == nil {
				inv.legacyWorkers = make(map[hosts.WorkerID]bool)
				inv.legacyDisks = make(map[hosts.WorkspaceID]bool)
			}
			inv.legacyWorkers[a.Worker] = true
			inv.legacyDisks[a.Workspace] = true
		}
	}
	// Provision saves each reply before the next request. Only the first
	// unconfirmed attempt can already have a worker or disk.
	pending := 0
	for _, job := range s.Active {
		id := hosts.AttemptID(job.ID)
		a := c.saved.Reservations[id]
		if a == nil {
			pending++
			reply, ok := issued[id]
			if !ok && inv.workerClaims[id]+inv.diskClaims[id] == 0 {
				continue
			}
			if !ok || pending > 1 || !c.saved.validAllocation(id, reply) {
				return inventory{}, fmt.Errorf("pending job %q: %w", id, hosts.ErrOwnership)
			}
			inv.pendingReply = id
			a = &reply
		} else if issued[id] != *a {
			return inventory{}, fmt.Errorf("confirmed job %q: %w", id, hosts.ErrOwnership)
		}
		if err := inv.check(*a); err != nil {
			return inventory{}, err
		}
	}
	return inv, nil
}

func (inv inventory) check(a hosts.Allocation) error {
	id := a.Attempt
	if inv.legacyWorkers[a.Worker] || inv.legacyDisks[a.Workspace] ||
		conflict(inv.Workers, a.Worker, id, inv.workerClaims[id]) ||
		conflict(inv.Workspaces, a.Workspace, id, inv.diskClaims[id]) {
		return fmt.Errorf("allocation for %q: %w", id, hosts.ErrOwnership)
	}
	return nil
}

func claims[K comparable](resources map[K]hosts.AttemptID) map[hosts.AttemptID]int {
	count := make(map[hosts.AttemptID]int)
	for _, owner := range resources {
		count[owner]++
	}
	return count
}

func conflict[K comparable](resources map[K]hosts.AttemptID, issued K, id hosts.AttemptID, count int) bool {
	owner, present := resources[issued]
	if !present {
		return count != 0
	}
	return owner != id || count != 1
}
