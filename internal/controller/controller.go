// Package controller provisions offline lifecycle reservations on one host.
package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/flwrenn/spore/internal/config"
	"github.com/flwrenn/spore/internal/hosts"
	"github.com/flwrenn/spore/internal/scenario"
	"github.com/flwrenn/spore/internal/scheduler"
)

var (
	ErrPending      = errors.New("controller: finish provisioning before applying this event")
	ErrQuarantined  = errors.New("controller: clear all quarantined slots before resuming")
	ErrUnreconciled = errors.New("controller: reconcile the host inventory first")
)

// Controller requires a single writer per file and the same host across restarts.
type Controller struct {
	path           string
	host           hosts.Host
	saved          history
	queue          *scheduler.State
	needsReconcile bool
}

type history struct {
	Revision     hosts.Revision                        `json:"revision,omitempty"`
	Initial      config.Config                         `json:"initial"`
	Events       []string                              `json:"events"`
	Reservations map[hosts.AttemptID]*hosts.Allocation `json:"reservations"` // nil until the host reply is saved
	// Released keeps the allocation of each completed job. Older files lack it.
	Released map[hosts.AttemptID]hosts.Allocation `json:"released,omitempty"`
}

// Create starts a lifecycle simulation and refuses to replace an existing file.
func Create(path string, initial config.Config, host hosts.Host) (*Controller, error) {
	h := history{Initial: initial}
	s, err := h.replay()
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(path); err == nil {
		return nil, &os.PathError{Op: "create", Path: path, Err: os.ErrExist}
	}
	if err := h.bind(host, s.Snapshot(), path, os.Link); err != nil {
		return nil, err
	}
	return &Controller{path: path, host: host, saved: h, queue: s}, nil
}

// Open checks the saved revision against the host and replays the events.
// It upgrades a legacy file only if the host is unbound. Call Reconcile next.
func Open(path string, host hosts.Host) (*Controller, error) {
	h, err := load(path)
	if err != nil {
		return nil, err
	}
	s, err := h.replay()
	if err != nil {
		return nil, err
	}
	snapshot := s.Snapshot()
	if len(h.Reservations) != len(snapshot.Active) {
		return nil, errors.New("reservations disagree with replay")
	}
	for _, job := range snapshot.Active {
		id := hosts.AttemptID(job.ID)
		a, ok := h.Reservations[id]
		if !ok || (a == nil && job.Phase != "booting") || (a != nil && !h.validAllocation(id, *a)) {
			return nil, fmt.Errorf("invalid reservation for %q", id)
		}
	}
	if h.Revision == "" {
		err = h.bind(host, snapshot, path, os.Rename)
	} else {
		err = host.CheckHistory(h.Revision, nil)
	}
	if err != nil {
		return nil, err
	}
	return &Controller{path: path, host: host, saved: h, queue: s, needsReconcile: true}, nil
}

func (h *history) bind(host hosts.Host, snapshot scheduler.Snapshot, path string, publish func(string, string) error) error {
	issued, err := host.IssuedAllocations("")
	if err != nil {
		return err
	}
	for id, a := range h.Reservations {
		if a == nil {
			continue
		}
		if issued[id] != *a {
			return hosts.ErrOwnership
		}
		delete(issued, id)
	}
	// Provision saves each reply before asking for the next one.
	for _, job := range snapshot.Active {
		id := hosts.AttemptID(job.ID)
		if h.Reservations[id] == nil {
			delete(issued, id)
			break
		}
	}
	for _, job := range snapshot.Completed {
		if job.Diagnostics != "skipped" {
			id := hosts.AttemptID(job.ID)
			if _, ok := issued[id]; !ok {
				return hosts.ErrOwnership
			}
			delete(issued, id)
		}
	}
	if len(issued) != 0 {
		return hosts.ErrOwnership
	}
	return h.save(host, path, publish)
}

func (c *Controller) Snapshot() scheduler.Snapshot {
	return c.queue.Snapshot()
}

// Allocation reports the host's confirmed reply for a held slot.
func (c *Controller) Allocation(id hosts.AttemptID) (hosts.Allocation, bool) {
	a := c.saved.Reservations[id]
	if a == nil {
		return hosts.Allocation{}, false
	}
	return *a, true
}

// Apply saves one event and its reservations before Provision requests workers.
// Failed cleanup pauses new starts. Only Reconcile can confirm cleanup.
func (c *Controller) Apply(event string) error {
	if c.needsReconcile {
		return ErrUnreconciled
	}
	args := strings.Fields(event)
	quarantine := false
	if len(args) == 3 && args[0] == "cleanup" {
		if args[2] == "ok" {
			return errors.New("controller: use Reconcile to confirm cleanup")
		}
		quarantine = args[2] == "failed" && c.saved.Reservations[hosts.AttemptID(args[1])] != nil
	}
	if len(args) == 1 && args[0] == "resume" {
		for _, job := range c.Snapshot().Active {
			if job.Phase == "quarantined" {
				return ErrQuarantined
			}
		}
	}
	if confirmed := c.confirmedCount(); !quarantine && confirmed < len(c.saved.Reservations) {
		s := c.Snapshot()
		if !s.Paused && confirmed < s.Slots {
			return ErrPending
		}
	}
	return c.record(quarantine, event)
}

func (c *Controller) confirmedCount() int {
	n := 0
	for _, a := range c.saved.Reservations {
		if a != nil {
			n++
		}
	}
	return n
}

func (c *Controller) record(quarantine bool, events ...string) error {
	// Each release can dispatch a job. Pause before the first release,
	// even if an older history's last quarantined slot is now clear.
	if quarantine && !c.Snapshot().Paused {
		events = append([]string{"pause"}, events...)
	}
	if len(events) == 0 {
		return nil
	}
	next := c.saved
	next.Events = append(slices.Clip(next.Events), events...)
	s, err := next.replay()
	if err != nil {
		return err
	}
	active := s.Snapshot().Active
	next.Reservations = make(map[hosts.AttemptID]*hosts.Allocation, len(active))
	for _, job := range active {
		id := hosts.AttemptID(job.ID)
		a := c.saved.Reservations[id]
		if a == nil && job.Phase != "booting" {
			return ErrPending
		}
		next.Reservations[id] = a
	}
	next.Released = make(map[hosts.AttemptID]hosts.Allocation)
	maps.Copy(next.Released, c.saved.Released)
	for id, a := range c.saved.Reservations {
		if _, held := next.Reservations[id]; !held {
			next.Released[id] = *a
		}
	}
	if err := next.save(c.host, c.path, os.Rename); err != nil {
		return err
	}
	c.saved, c.queue = next, s
	return nil
}

// Provision leaves pending reservations untouched while paused. Otherwise it
// requests workers in dispatch order, reusing attempt IDs on retry.
// Only a separate boot event can mark a worker running.
func (c *Controller) Provision(ctx context.Context) error {
	if c.needsReconcile {
		return ErrUnreconciled
	}
	s := c.Snapshot()
	if s.Paused {
		return nil
	}
	available := s.Slots - c.confirmedCount()
	for _, job := range s.Active {
		id := hosts.AttemptID(job.ID)
		if c.saved.Reservations[id] != nil {
			continue
		}
		inv, err := c.inventory(ctx, s)
		if err != nil {
			return err
		}
		// Recover an issued reply even at zero capacity. A retry creates no worker.
		if available <= 0 && inv.pendingReply != id {
			return nil
		}
		a, err := c.host.ProvisionAt(ctx, id, c.saved.Revision)
		if err != nil {
			return fmt.Errorf("provision %q: %w", id, err)
		}
		if !c.saved.validAllocation(id, a) {
			return fmt.Errorf("provision %q: invalid allocation", id)
		}
		if err := inv.check(a); err != nil {
			return err
		}
		issued, err := c.host.IssuedAllocations(c.saved.Revision)
		if err != nil {
			return err
		}
		if issued[id] != a {
			return fmt.Errorf("provision %q: %w", id, hosts.ErrOwnership)
		}
		next := c.saved
		next.Reservations = maps.Clone(c.saved.Reservations)
		next.Reservations[id] = &a
		if err := next.save(c.host, c.path, os.Rename); err != nil {
			return err
		}
		c.saved = next
		available--
	}
	return nil
}

func (h history) validAllocation(id hosts.AttemptID, a hosts.Allocation) bool {
	if a.Attempt != id || a.Worker == "" || a.Workspace == "" ||
		!utf8.ValidString(string(a.Worker)) || !utf8.ValidString(string(a.Workspace)) {
		return false
	}
	for other, held := range h.Reservations {
		if other != id && held != nil && (held.Worker == a.Worker || held.Workspace == a.Workspace) {
			return false
		}
	}
	for other, released := range h.Released {
		if other != id && (released.Worker == a.Worker || released.Workspace == a.Workspace) {
			return false
		}
	}
	return true
}

func (h history) replay() (*scheduler.State, error) {
	if err := h.Initial.Validate(); err != nil {
		return nil, err
	}
	slots, _ := h.Initial.Capacity()
	s := scheduler.NewLifecycle(slots)
	for i, event := range h.Events {
		if args := strings.Fields(event); len(args) == 4 && args[0] == "enqueue" && !hosts.AttemptID(args[1]).Valid() {
			return nil, fmt.Errorf("event %d: %w", i+1, hosts.ErrInvalidAttempt)
		}
		if _, err := scenario.Advance(s, h.Initial, event); err != nil {
			return nil, fmt.Errorf("event %d: %w", i+1, err)
		}
	}
	return s, nil
}
