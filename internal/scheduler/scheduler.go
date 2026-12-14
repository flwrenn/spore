// Package scheduler decides which waiting CI jobs start on a shared pool of
// runner slots. It is a single-writer state machine with no I/O, clock, or
// goroutines, so replaying the same events always yields the same decisions.
package scheduler

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

type Job struct {
	ID    string `json:"id"`
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
}

type Active struct {
	Job
	Phase       string `json:"phase"`
	Outcome     string `json:"outcome,omitempty"`
	Diagnostics string `json:"diagnostics,omitempty"`
}

type Result struct {
	Job
	Outcome     string `json:"outcome"`
	Diagnostics string `json:"diagnostics"`
}

type Snapshot struct {
	Slots     int      `json:"slots"`
	Paused    bool     `json:"paused"`
	Offline   []string `json:"offline"`
	Waiting   []Job    `json:"waiting"`
	Active    []Active `json:"active"`
	Completed []Result `json:"completed,omitempty"`
}

type status string

const (
	waiting     status = "waiting"
	booting     status = "booting"
	running     status = "running"
	exporting   status = "exporting"
	cleaning    status = "cleaning"
	quarantined status = "quarantined"
	// closed jobs were cancelled while waiting or cleaned up. They stay
	// recorded so that replaying their enqueue does not run them again.
	closed status = "closed"
)

type entry struct {
	job         Job
	status      status
	outcome     string
	diagnostics string
}

type queue struct{ owner, repo string }

type State struct {
	lifecycle bool
	slots     int
	paused    bool
	offline   map[string]bool

	jobs      map[string]*entry
	waiting   []*entry // arrival order
	active    []*entry // start order; each holds a slot until cleanup succeeds
	completed []Result

	// Rotation: the eligible queue that started a job least recently is next.
	// The stamp is the value of starts when the queue last started a job, and
	// zero for a queue that never has.
	starts     uint64
	ownerStart map[string]uint64
	repoStart  map[queue]uint64
}

func New(slots int) *State {
	return &State{
		slots:      slots,
		offline:    map[string]bool{},
		jobs:       map[string]*entry{},
		ownerStart: map[string]uint64{},
		repoStart:  map[queue]uint64{},
	}
}

// NewLifecycle requires explicit boot and diagnostics events for each worker.
func NewLifecycle(slots int) *State {
	s := New(slots)
	s.lifecycle = true
	return s
}

func (s *State) Enqueue(j Job) error {
	switch {
	case blank(j.ID):
		return errors.New("scheduler: enqueue: job id is empty")
	case blank(j.Owner):
		return fmt.Errorf("scheduler: enqueue %q: owner is empty", j.ID)
	case blank(j.Repo):
		return fmt.Errorf("scheduler: enqueue %q: repo is empty", j.ID)
	}
	if e, ok := s.jobs[j.ID]; ok {
		if e.job != j {
			return fmt.Errorf("scheduler: enqueue %q: id already used by %s/%s", j.ID, e.job.Owner, e.job.Repo)
		}
		return nil
	}
	e := &entry{job: j, status: waiting}
	s.jobs[j.ID] = e
	s.waiting = append(s.waiting, e)
	return nil
}

func (s *State) SetSlots(n int) error {
	if n < 0 {
		return fmt.Errorf("scheduler: set slots: %d is negative", n)
	}
	s.slots = n
	return nil
}

func (s *State) SetPaused(paused bool) {
	s.paused = paused
}

func (s *State) SetOnline(owner string, online bool) error {
	if blank(owner) {
		return errors.New("scheduler: set online: owner is empty")
	}
	if online {
		delete(s.offline, owner)
	} else {
		s.offline[owner] = true
	}
	return nil
}

func (s *State) Cancel(id string) error {
	e, err := s.find("cancel", id)
	if err != nil {
		return err
	}
	switch e.status {
	case waiting:
		s.waiting = without(s.waiting, e)
		e.outcome, e.diagnostics = "cancelled", "skipped"
		s.close(e)
	case booting, running:
		s.stop(e, "cancelled")
	default:
		return fmt.Errorf("scheduler: cancel %q: job is %s", id, e.status)
	}
	return nil
}

func (s *State) Boot(id string, success bool) error {
	e, err := s.worker("boot", id, booting)
	if err != nil {
		return err
	}
	if success {
		e.status = running
	} else {
		s.stop(e, "boot_failed")
	}
	return nil
}

func (s *State) Finish(id string) error {
	e, err := s.find("finish", id)
	if err != nil {
		return err
	}
	if e.status != running {
		return fmt.Errorf("scheduler: finish %q: job is %s", id, e.status)
	}
	s.stop(e, "succeeded")
	return nil
}

func (s *State) Fail(id string) error {
	e, err := s.worker("fail", id, running)
	if err != nil {
		return err
	}
	s.stop(e, "failed")
	return nil
}

func (s *State) stop(e *entry, outcome string) {
	if s.lifecycle {
		e.outcome = outcome
		e.status = exporting
	} else {
		e.status = cleaning
	}
}

func (s *State) Export(id string, success bool) error {
	e, err := s.worker("export", id, exporting)
	if err != nil {
		return err
	}
	if success {
		e.diagnostics = "ok"
	} else {
		e.diagnostics = "failed"
	}
	e.status = cleaning
	return nil
}

// Cleanup is the only transition that frees a slot, and only on success.
func (s *State) Cleanup(id string, success bool) error {
	e, err := s.find("cleanup", id)
	if err != nil {
		return err
	}
	if e.status != cleaning && e.status != quarantined {
		return fmt.Errorf("scheduler: cleanup %q: job is %s", id, e.status)
	}
	if !success {
		e.status = quarantined
		return nil
	}
	s.active = without(s.active, e)
	s.close(e)
	return nil
}

func (s *State) close(e *entry) {
	e.status = closed
	if s.lifecycle {
		s.completed = append(s.completed, Result{Job: e.job, Outcome: e.outcome, Diagnostics: e.diagnostics})
	}
}

// Dispatch starts waiting jobs until the slots are full or no eligible job is
// left, and returns them in start order.
func (s *State) Dispatch() []Job {
	started := []Job{}
	for !s.paused && len(s.active) < s.slots {
		e := s.next()
		if e == nil {
			break
		}
		s.waiting = without(s.waiting, e)
		if s.lifecycle {
			e.status = booting
		} else {
			e.status = running
		}
		s.active = append(s.active, e)

		s.starts++
		s.ownerStart[e.job.Owner] = s.starts
		s.repoStart[queueOf(e)] = s.starts
		started = append(started, e.job)
	}
	return started
}

// next picks the owner whose turn it is among online owners with waiting
// jobs, then that owner's repo whose turn it is, then the repo's oldest job.
// Both scans walk arrival order and replace only on a strictly older stamp,
// so ties go to the earliest arrival and each repo stays FIFO.
func (s *State) next() *entry {
	var first *entry
	for _, e := range s.waiting {
		if s.offline[e.job.Owner] {
			continue
		}
		if first == nil || s.ownerStart[e.job.Owner] < s.ownerStart[first.job.Owner] {
			first = e
		}
	}
	if first == nil {
		return nil
	}

	var pick *entry
	for _, e := range s.waiting {
		if e.job.Owner != first.job.Owner {
			continue
		}
		if pick == nil || s.repoStart[queueOf(e)] < s.repoStart[queueOf(pick)] {
			pick = e
		}
	}
	return pick
}

func (s *State) Snapshot() Snapshot {
	return s.SnapshotSince(0)
}

// SnapshotSince skips the first reported results while retaining the full queue.
func (s *State) SnapshotSince(reported int) Snapshot {
	snap := Snapshot{
		Slots:     s.slots,
		Paused:    s.paused,
		Offline:   make([]string, 0, len(s.offline)),
		Waiting:   make([]Job, 0, len(s.waiting)),
		Active:    make([]Active, 0, len(s.active)),
		Completed: slices.Clone(s.completed[reported:]),
	}
	for owner := range s.offline {
		snap.Offline = append(snap.Offline, owner)
	}
	slices.Sort(snap.Offline)
	for _, e := range s.waiting {
		snap.Waiting = append(snap.Waiting, e.job)
	}
	for _, e := range s.active {
		snap.Active = append(snap.Active, Active{
			Job: e.job, Phase: string(e.status), Outcome: e.outcome, Diagnostics: e.diagnostics,
		})
	}
	return snap
}

func (s *State) worker(op, id string, phase status) (*entry, error) {
	if !s.lifecycle {
		return nil, fmt.Errorf("scheduler: %s requires lifecycle mode", op)
	}
	e, err := s.find(op, id)
	if err != nil {
		return nil, err
	}
	if e.status != phase {
		return nil, fmt.Errorf("scheduler: %s %q: job is %s", op, id, e.status)
	}
	return e, nil
}

func (s *State) find(op, id string) (*entry, error) {
	e, ok := s.jobs[id]
	if !ok {
		return nil, fmt.Errorf("scheduler: %s %q: unknown job", op, id)
	}
	return e, nil
}

func queueOf(e *entry) queue {
	return queue{owner: e.job.Owner, repo: e.job.Repo}
}

func without(list []*entry, e *entry) []*entry {
	return slices.DeleteFunc(list, func(other *entry) bool { return other == e })
}

func blank(s string) bool {
	return strings.TrimSpace(s) == ""
}
