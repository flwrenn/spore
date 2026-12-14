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
	for _, job := range s.Active {
		if job.Phase != "cleaning" && job.Phase != "quarantined" {
			continue
		}
		a := c.saved.Reservations[hosts.AttemptID(job.ID)]
		_, worker := inv.Workers[a.Worker]
		_, disk := inv.Workspaces[a.Workspace]
		switch {
		case !worker && !disk:
			events = append(events, "cleanup "+job.ID+" ok")
		case worker != disk && job.Phase == "cleaning":
			events = append(events, "cleanup "+job.ID+" failed")
		}
	}
	if len(events) > 0 {
		if err := c.record(events...); err != nil {
			return err
		}
	}
	c.needsReconcile = false
	return nil
}

func (c *Controller) inventory(ctx context.Context, s scheduler.Snapshot) (hosts.Inventory, error) {
	inv, err := c.host.Inventory(ctx)
	if err != nil {
		return hosts.Inventory{}, err
	}
	workers, disks := claims(inv.Workers), claims(inv.Workspaces)
	for _, job := range s.Waiting {
		id := hosts.AttemptID(job.ID)
		if workers[id]+disks[id] != 0 {
			return hosts.Inventory{}, fmt.Errorf("waiting job %q: %w", id, hosts.ErrOwnership)
		}
	}
	for _, job := range s.Completed {
		id := hosts.AttemptID(job.ID)
		if workers[id]+disks[id] != 0 {
			return hosts.Inventory{}, fmt.Errorf("completed job %q: %w", id, hosts.ErrOwnership)
		}
	}
	for id, a := range c.saved.Reservations {
		if a == nil {
			// A lost provision reply can account for at most one pair.
			if workers[id] > 1 || disks[id] > 1 {
				return hosts.Inventory{}, fmt.Errorf("pending job %q: %w", id, hosts.ErrOwnership)
			}
			continue
		}
		if conflict(inv.Workers, a.Worker, id, workers[id]) || conflict(inv.Workspaces, a.Workspace, id, disks[id]) {
			return hosts.Inventory{}, fmt.Errorf("held job %q: %w", id, hosts.ErrOwnership)
		}
	}
	return inv, nil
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
