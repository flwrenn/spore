package controller_test

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/flwrenn/spore/internal/controller"
	"github.com/flwrenn/spore/internal/hosts"
)

func cleaning(t *testing.T, h *host) (*controller.Controller, string, hosts.Allocation) {
	t.Helper()
	c, path := create(t, h)
	apply(t, c, "enqueue A1 alice web", "enqueue A2 alice web", "enqueue B1 bob api",
		"boot A1 ok", "finish A1", "export A1 ok")
	a, ok := c.Allocation("A1")
	if !ok {
		t.Fatal("lost A1 before cleanup")
	}
	return c, path, a
}

func TestApplyCannotReleaseAReservation(t *testing.T) {
	h := new(host)
	c, path, _ := cleaning(t, h)
	before := c.Snapshot()
	c = reopen(t, path, h)
	if err := c.Apply("  cleanup\tA1   ok "); err == nil {
		t.Fatal("accepted unverified cleanup")
	}
	if got := reopen(t, path, h).Snapshot(); !reflect.DeepEqual(got, before) {
		t.Fatalf("changed reservations on unverified cleanup: %+v", got)
	}
}

func TestRestartDuringCleanup(t *testing.T) {
	for _, left := range []string{"disk", "worker", "both"} {
		t.Run(left, func(t *testing.T) {
			h := new(host)
			_, path, a := cleaning(t, h)
			if left == "disk" {
				delete(h.Present.Workers, a.Worker)
			}
			if left == "worker" {
				delete(h.Present.Workspaces, a.Workspace)
			}
			h.Present.Workers["other"] = "elsewhere"
			h.Present.Workspaces["unmanaged"] = ""
			before, err := h.Inventory(t.Context())
			check(t, err)

			c := openOnly(t, path, h)
			if err := c.Apply("capacity 2 4 8 48"); !errors.Is(err, controller.ErrUnreconciled) {
				t.Fatalf("capacity before reconciliation: %v", err)
			}
			if err := c.Provision(t.Context()); !errors.Is(err, controller.ErrUnreconciled) {
				t.Fatalf("provision before reconciliation: %v", err)
			}
			phase := "quarantined"
			if left == "both" {
				phase = "cleaning"
			}
			check(t, c.Reconcile(t.Context()))
			saved, err := os.ReadFile(path)
			check(t, err)
			c = openOnly(t, path, h)
			s := c.Snapshot()
			if held, ok := c.Allocation("A1"); !ok || held != a || len(s.Active) != 1 ||
				s.Active[0].Phase != phase || s.Paused != (phase == "quarantined") || len(s.Completed) != 0 ||
				len(s.Waiting) != 2 || s.Waiting[1].ID != "B1" || !reflect.DeepEqual(h.Present, before) {
				t.Fatalf("reservation %+v, queue %+v, inventory %+v", held, s, h.Present)
			}
			check(t, c.Reconcile(t.Context()))
			again, err := os.ReadFile(path)
			check(t, err)
			if !bytes.Equal(saved, again) {
				t.Fatal("repeated reconciliation changed the saved events")
			}

			check(t, h.Cleanup(t.Context(), a))
			c = reopen(t, path, h)
			if phase == "quarantined" {
				if got := c.Snapshot(); !got.Paused || len(got.Active) != 0 || !slices.Equal(got.Waiting, s.Waiting) {
					t.Fatalf("after releasing quarantine: %+v", got)
				}
				check(t, c.Apply("resume"))
			}
			c = openOnly(t, path, h)
			want := c.Snapshot()
			if len(want.Completed) != 1 || want.Completed[0].ID != "A1" ||
				len(want.Active) != 1 || want.Active[0].ID != "B1" ||
				len(want.Waiting) != 1 || want.Waiting[0].ID != "A2" || len(h.requests) != 1 {
				t.Fatalf("after cleanup: %+v, requests %v", want, h.requests)
			}
			for range 2 {
				check(t, c.Reconcile(t.Context()))
				check(t, c.Provision(t.Context()))
				c = openOnly(t, path, h)
				if !reflect.DeepEqual(c.Snapshot(), want) || !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1"}) {
					t.Fatalf("after replay: %+v, requests %v", c.Snapshot(), h.requests)
				}
			}
			if owner, ok := h.Present.Workspaces["unmanaged"]; !ok || owner != "" || h.Present.Workers["other"] != "elsewhere" {
				t.Fatalf("changed unrelated resources: %+v", h.Present)
			}
		})
	}
}

func TestReconcileRejectsUncertainInventory(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*host, hosts.Allocation)
		want error
	}{
		{"stale", func(h *host, a hosts.Allocation) { h.Stale = true }, hosts.ErrStale},
		{"unavailable", func(h *host, a hosts.Allocation) { h.Unavailable = true }, hosts.ErrUnavailable},
		{"wrong worker owner", func(h *host, a hosts.Allocation) { h.Present.Workers[a.Worker] = "other" }, hosts.ErrOwnership},
		{"unowned disk", func(h *host, a hosts.Allocation) { h.Present.Workspaces[a.Workspace] = "" }, hosts.ErrOwnership},
		{"extra worker", func(h *host, a hosts.Allocation) { h.Present.Workers["extra"] = a.Attempt }, hosts.ErrOwnership},
		{"extra disk", func(h *host, a hosts.Allocation) { h.Present.Workspaces["extra"] = a.Attempt }, hosts.ErrOwnership},
		{"waiting job", func(h *host, a hosts.Allocation) { h.Present.Workers["extra"] = "B1" }, hosts.ErrOwnership},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := new(host)
			c, path, a := cleaning(t, h)
			check(t, h.Cleanup(t.Context(), a))
			tc.edit(h, a)
			before := c.Snapshot()
			c = openOnly(t, path, h)
			if err := c.Reconcile(t.Context()); !errors.Is(err, tc.want) {
				t.Fatalf("reconcile returned %v, want %v", err, tc.want)
			}
			if err := c.Apply("capacity 2 4 8 48"); !errors.Is(err, controller.ErrUnreconciled) {
				t.Fatalf("capacity after failed reconciliation: %v", err)
			}
			if got := openOnly(t, path, h).Snapshot(); !reflect.DeepEqual(got, before) || len(h.requests) != 1 {
				t.Fatalf("advanced on uncertain inventory: %+v, requests %v", got, h.requests)
			}
		})
	}
}

func TestReconcileChecksAllReservationsBeforeRelease(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	apply(t, c, "capacity 2 4 8 48", "enqueue A alice web", "enqueue B bob api",
		"enqueue C carol web", "boot A failed", "export A failed", "boot B failed", "export B failed")
	a, _ := c.Allocation("A")
	check(t, h.Cleanup(t.Context(), a))
	b, _ := c.Allocation("B")
	delete(h.Present.Workers, b.Worker)
	h.Present.Workspaces["extra"] = "B"
	before := c.Snapshot()
	c = openOnly(t, path, h)
	if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) || !reflect.DeepEqual(c.Snapshot(), before) {
		t.Fatalf("released A despite conflicting disks for B: %v, %+v", err, c.Snapshot())
	}
	delete(h.Present.Workspaces, "extra")
	check(t, c.Reconcile(t.Context()))
	check(t, c.Provision(t.Context()))
	c = reopen(t, path, h)
	s := c.Snapshot()
	if !s.Paused || !slices.Equal(h.requests, []hosts.AttemptID{"A", "B"}) ||
		len(s.Active) != 1 || s.Active[0].ID != "B" || s.Active[0].Phase != "quarantined" ||
		len(s.Completed) != 1 || s.Completed[0].ID != "A" || len(s.Waiting) != 1 || s.Waiting[0].ID != "C" ||
		h.Present.Workspaces[b.Workspace] != "B" {
		t.Fatalf("after releasing A: %+v, requests %v, inventory %+v", s, h.requests, h.Present)
	}
	cleanUp(t, c, h, "B")
	apply(t, c, "resume")
	if !slices.Equal(h.requests, []hosts.AttemptID{"A", "B", "C"}) {
		t.Fatalf("requests after resume: %v", h.requests)
	}
}

func TestMissingResourcesCannotSkipLifecycle(t *testing.T) {
	for _, events := range [][]string{nil, {"boot A1 ok"}, {"boot A1 ok", "finish A1"}} {
		h := new(host)
		c, path := create(t, h)
		apply(t, c, "enqueue A1 alice web", "enqueue B1 bob api")
		apply(t, c, events...)
		before := c.Snapshot()
		h.Present = hosts.Inventory{}
		c = reopen(t, path, h)
		if !reflect.DeepEqual(c.Snapshot(), before) {
			t.Fatalf("advanced from %+v to %+v", before, c.Snapshot())
		}
	}
}

func TestProvisionRechecksAfterDispatch(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	check(t, h.Cleanup(t.Context(), a))
	check(t, c.Reconcile(t.Context()))
	c = reopen(t, path, h)
	h.Stale = true
	if err := c.Provision(t.Context()); !errors.Is(err, hosts.ErrStale) {
		t.Fatalf("provision with stale inventory: %v", err)
	}
	h.Stale = false
	h.Present.Workspaces["unexpected"] = "A1"
	if err := c.Provision(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("provision with a disk for a completed job: %v", err)
	}
	delete(h.Present.Workspaces, "unexpected")
	h.Present.Workers[a.Worker] = "elsewhere"
	if err := c.Provision(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("provision with a relabelled worker from a completed job: %v", err)
	}
	delete(h.Present.Workers, a.Worker)
	h.Present.Workspaces["first"] = "B1"
	h.Present.Workspaces["second"] = "B1"
	if err := c.Provision(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("provision with two disks for a pending job: %v", err)
	}
	delete(h.Present.Workspaces, "first")
	delete(h.Present.Workspaces, "second")
	check(t, c.Provision(t.Context()))
	if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1"}) {
		t.Fatalf("requests %v", h.requests)
	}
}

func TestRestartWithUnownedDiskFromCompletedJob(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	check(t, h.Cleanup(t.Context(), a))
	check(t, c.Reconcile(t.Context()))
	h.Present.Workspaces[a.Workspace] = ""

	c = openOnly(t, path, h)
	if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("reconciled with A1's disk still present: %v", err)
	}
	if err := c.Provision(t.Context()); !errors.Is(err, controller.ErrUnreconciled) || len(h.requests) != 1 {
		t.Fatalf("provision returned %v, requests %v", err, h.requests)
	}
	if owner, ok := h.Present.Workspaces[a.Workspace]; !ok || owner != "" {
		t.Fatal("changed the unowned disk")
	}
	delete(h.Present.Workspaces, a.Workspace)
	check(t, c.Reconcile(t.Context()))
	check(t, c.Provision(t.Context()))
	if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1"}) {
		t.Fatalf("requests after recovery: %v", h.requests)
	}
}

type issuedHost struct {
	*host
	issued map[hosts.AttemptID]hosts.Allocation
}

func (h *issuedHost) IssuedAllocations(current hosts.Revision) (map[hosts.AttemptID]hosts.Allocation, error) {
	if _, err := h.host.IssuedAllocations(current); err != nil {
		return nil, err
	}
	return maps.Clone(h.issued), nil
}

func TestCleanupRequiresMatchingIssuedAllocation(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	apply(t, c, "cancel A2")
	check(t, h.Cleanup(t.Context(), a))
	before := c.Snapshot()
	saved, err := os.ReadFile(path)
	check(t, err)

	other := a
	other.Workspace = "other-disk"
	for _, issued := range []map[hosts.AttemptID]hosts.Allocation{
		nil,
		{"A1": other},
		{"A1": a, "B1": {Attempt: "B1", Worker: "worker-B", Workspace: "disk-B"}}, // waiting
		{"A1": a, "A2": {Attempt: "A2", Worker: "worker-A", Workspace: "disk-A"}}, // cancelled while waiting
	} {
		c = openOnly(t, path, &issuedHost{h, issued})
		if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
			t.Errorf("reconcile with issued records %v: %v", issued, err)
		}
		got, err := os.ReadFile(path)
		check(t, err)
		if !bytes.Equal(got, saved) || !reflect.DeepEqual(c.Snapshot(), before) {
			t.Fatal("released A1 without a matching host record")
		}
	}
	if s := reopen(t, path, h).Snapshot(); len(s.Active) != 1 || s.Active[0].ID != "B1" {
		t.Fatalf("did not release A1 after restoring the host record: %+v", s)
	}
}

func TestIncompleteRecordOfCompletedJobBlocksSlotRelease(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(map[hosts.AttemptID]hosts.Allocation, hosts.Allocation)
	}{
		{"missing", func(issued map[hosts.AttemptID]hosts.Allocation, a hosts.Allocation) { delete(issued, "A1") }},
		{"other disk ID", func(issued map[hosts.AttemptID]hosts.Allocation, a hosts.Allocation) {
			a.Workspace = "other-disk"
			issued["A1"] = a
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := new(host)
			c, path, a := cleaning(t, h)
			apply(t, c, "cancel A2")
			cleanUp(t, c, h, "A1")
			apply(t, c, "boot B1 ok", "finish B1", "export B1 ok")
			b, _ := c.Allocation("B1")
			check(t, h.Cleanup(t.Context(), b))
			h.Present.Workspaces[a.Workspace] = "other"
			before := c.Snapshot()

			issued := map[hosts.AttemptID]hosts.Allocation{"A1": a, "B1": b}
			tc.edit(issued, a)
			c = openOnly(t, path, &issuedHost{h, issued})
			if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
				t.Errorf("reconciled with A1's disk still present: %v", err)
			}
			if got := c.Snapshot(); !reflect.DeepEqual(got, before) {
				t.Fatalf("released B1: %+v", got)
			}

			// A2 was cancelled before dispatch, so the host never issued it a record.
			delete(h.Present.Workspaces, a.Workspace)
			if s := reopen(t, path, h).Snapshot(); len(s.Active) != 0 || len(s.Completed) != 3 {
				t.Fatalf("after restoring A1's record: %+v", s)
			}
		})
	}
}

func legacyPending(t *testing.T) (*host, string, hosts.Allocation) {
	t.Helper()
	legacy, err := os.ReadFile("testdata/pending") // A1 is completed and B1 is pending
	check(t, err)
	path := filepath.Join(t.TempDir(), "state")
	check(t, os.WriteFile(path, legacy, 0600))
	h := new(host)
	a, err := h.Provision(t.Context(), "A1")
	check(t, err)
	check(t, h.Cleanup(t.Context(), a))
	return h, path, a
}

func TestIncompleteRecordOfJobCompletedBeforeIDsWereSaved(t *testing.T) {
	h, path, a := legacyPending(t)
	reopen(t, path, h)

	for _, bad := range []hosts.Allocation{
		{Attempt: "other", Worker: a.Worker, Workspace: a.Workspace},
		{Attempt: a.Attempt, Worker: a.Worker},
	} {
		c := openOnly(t, path, &issuedHost{h, map[hosts.AttemptID]hosts.Allocation{"A1": bad}})
		if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
			t.Errorf("accepted %+v for A1: %v", bad, err)
		}
	}
}

func TestReusedIDIsRejectedBeforeItIsSaved(t *testing.T) {
	for _, resource := range []string{"worker", "disk"} {
		t.Run(resource, func(t *testing.T) {
			h := new(host)
			c, path, a := cleaning(t, h)
			check(t, h.Cleanup(t.Context(), a))
			check(t, c.Reconcile(t.Context()))
			checkReusedID(t, h, path, a, resource)
		})
		t.Run(resource+" before IDs were saved", func(t *testing.T) {
			h, path, a := legacyPending(t)
			checkReusedID(t, h, path, a, resource)
		})
	}
}

func checkReusedID(t *testing.T, h *host, path string, a hosts.Allocation, resource string) {
	t.Helper()
	reusing := &issuedHost{h, map[hosts.AttemptID]hosts.Allocation{"A1": a}}
	c := reopen(t, path, reusing)
	var original hosts.Allocation
	h.after = func(b *hosts.Allocation) {
		original = *b
		if resource == "worker" {
			b.Worker = a.Worker
		} else {
			b.Workspace = a.Workspace
		}
		reusing.issued["B1"] = *b
	}
	err := c.Provision(t.Context())
	if _, ok := c.Allocation("B1"); err == nil || ok {
		t.Fatalf("gave B1 the %s ID of completed A1: %v", resource, err)
	}
	h.after = nil
	// Leave no labels that could independently invalidate the reply.
	check(t, h.Cleanup(t.Context(), original))
	if err := openOnly(t, path, reusing).Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("reconciled B1's reply with the %s ID of completed A1: %v", resource, err)
	}
	c = reopen(t, path, h)
	check(t, c.Provision(t.Context()))
}

func TestIncompleteRecordOfPendingJobBlocksSlotRelease(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record hosts.Allocation
		disks  map[hosts.WorkspaceID]hosts.AttemptID
	}{
		{"wrong attempt", hosts.Allocation{Attempt: "other", Worker: "worker-B", Workspace: "disk-B"},
			map[hosts.WorkspaceID]hosts.AttemptID{"foreign": "B1"}},
		{"no disk ID", hosts.Allocation{Attempt: "B1", Worker: "worker-B"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := new(host)
			c, path, a := cleaning(t, h)
			check(t, c.Apply("capacity 2 4 8 48"))
			check(t, h.Cleanup(t.Context(), a))
			h.Present.Workspaces = tc.disks
			before := c.Snapshot()

			c = openOnly(t, path, &issuedHost{h, map[hosts.AttemptID]hosts.Allocation{"A1": a, "B1": tc.record}})
			if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
				t.Errorf("reconciled an incomplete record for B1: %v", err)
			}
			if got := c.Snapshot(); !reflect.DeepEqual(got, before) {
				t.Fatalf("released A1: %+v", got)
			}

			h.Present.Workspaces = nil
			c = reopen(t, path, h)
			check(t, c.Provision(t.Context()))
			if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1", "A2"}) {
				t.Fatalf("requests after recovery: %v", h.requests)
			}
		})
	}
}

func TestLaterPendingClaimBlocksDispatch(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	apply(t, c, "pause", "capacity 2 4 8 48", "enqueue A alice web", "enqueue B bob api")
	check(t, c.Apply("resume"))
	h.Present.Workspaces = map[hosts.WorkspaceID]hosts.AttemptID{"foreign": "B"}

	c = openOnly(t, path, h)
	if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("reconciled a disk for an unrequested attempt: %v", err)
	}
	if err := c.Provision(t.Context()); !errors.Is(err, controller.ErrUnreconciled) || len(h.requests) != 0 {
		t.Fatalf("provision returned %v, requests %v", err, h.requests)
	}
	delete(h.Present.Workspaces, "foreign")
	check(t, c.Reconcile(t.Context()))
	check(t, c.Provision(t.Context()))
	if !slices.Equal(h.requests, []hosts.AttemptID{"A", "B"}) {
		t.Fatalf("requests after recovery: %v", h.requests)
	}
}

func TestLaterPendingReplyBlocksDispatch(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	apply(t, c, "pause", "capacity 2 4 8 48", "enqueue A alice web", "enqueue B bob api")
	check(t, c.Apply("resume"))

	b := hosts.Allocation{Attempt: "B", Worker: "worker-B", Workspace: "disk-B"}
	h.Present.Workers = map[hosts.WorkerID]hosts.AttemptID{b.Worker: b.Attempt}
	h.Present.Workspaces = map[hosts.WorkspaceID]hosts.AttemptID{b.Workspace: b.Attempt}
	c = openOnly(t, path, &issuedHost{h, map[hosts.AttemptID]hosts.Allocation{"B": b}})
	if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("accepted a host reply for B before requesting A: %v", err)
	}
	if err := c.Provision(t.Context()); !errors.Is(err, controller.ErrUnreconciled) || len(h.requests) != 0 {
		t.Fatalf("provision returned %v, requests %v", err, h.requests)
	}
}

func TestPendingClaimBlocksSlotRelease(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	check(t, c.Apply("capacity 2 4 8 48"))
	check(t, h.Cleanup(t.Context(), a))
	h.Present.Workspaces["foreign"] = "B1"
	c = openOnly(t, path, h)
	before := c.Snapshot()
	if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("reconciled a disk for unissued B1: %v", err)
	}
	if got := openOnly(t, path, h).Snapshot(); !reflect.DeepEqual(got, before) {
		t.Fatalf("released A1 before verifying B1: %+v", got)
	}
	delete(h.Present.Workspaces, "foreign")
	check(t, c.Reconcile(t.Context()))
	check(t, c.Provision(t.Context()))
	if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1", "A2"}) {
		t.Fatalf("requests after recovery: %v", h.requests)
	}
}

func TestLostReplyWithReplacementDisk(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	check(t, c.Apply("enqueue A1 alice web"))
	interruptProvision(t, c, h, "A1", "after")
	original, err := h.Inventory(t.Context())
	check(t, err)
	clear(h.Present.Workspaces)
	h.Present.Workspaces["replacement"] = "A1"

	c = openOnly(t, path, h)
	if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("recovered against a different disk: %v", err)
	}
	c = openOnly(t, path, h)
	if _, ok := c.Allocation("A1"); ok || h.Present.Workspaces["replacement"] != "A1" {
		t.Fatal("confirmed conflicting allocation or changed the replacement disk")
	}
	delete(h.Present.Workspaces, "replacement")
	check(t, c.Reconcile(t.Context()))
	check(t, c.Provision(t.Context()))
	if a, ok := c.Allocation("A1"); !ok || original.Workspaces[a.Workspace] != "A1" || len(h.Present.Workspaces) != 0 {
		t.Fatalf("retry replaced missing disk: %+v, inventory %+v", a, h.Present)
	}
}

func TestReconcileWriteFailureKeepsReservation(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	check(t, h.Cleanup(t.Context(), a))
	before := c.Snapshot()
	check(t, os.Rename(path, path+".saved"))
	check(t, os.Mkdir(path, 0700))
	if err := c.Reconcile(t.Context()); err == nil || !reflect.DeepEqual(c.Snapshot(), before) {
		t.Fatalf("released on failed write: %v, %+v", err, c.Snapshot())
	}
	if err := c.Provision(t.Context()); !errors.Is(err, controller.ErrUnreconciled) || len(h.requests) != 1 {
		t.Fatalf("provision after failed save: %v, requests %v", err, h.requests)
	}
	check(t, os.Remove(path))
	check(t, os.Rename(path+".saved", path))
	c = reopen(t, path, h)
	check(t, c.Provision(t.Context()))
	if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1"}) {
		t.Fatalf("requests after recovery: %v", h.requests)
	}
}

func TestQuarantinePausesAdditionalSlots(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	delete(h.Present.Workers, a.Worker)
	check(t, c.Reconcile(t.Context()))
	c = reopen(t, path, h)
	if err := c.Apply("  resume\t"); !errors.Is(err, controller.ErrQuarantined) {
		t.Fatal("resumed with A1's disk still present")
	}
	apply(t, c, "capacity 2 4 8 48")
	s := c.Snapshot()
	if !s.Paused || s.Slots != 2 || len(s.Active) != 1 || s.Active[0].ID != "A1" ||
		s.Active[0].Phase != "quarantined" || len(s.Waiting) != 2 || s.Waiting[1].ID != "B1" ||
		!slices.Equal(h.requests, []hosts.AttemptID{"A1"}) || h.Present.Workspaces[a.Workspace] != "A1" {
		t.Fatalf("after adding a slot: %+v, requests %v, inventory %+v", s, h.requests, h.Present)
	}
}

func TestQuarantineDefersPendingWorkerUntilResume(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	apply(t, c, "capacity 2 4 8 48", "enqueue A alice web", "enqueue B bob api", "enqueue C carol web",
		"boot A failed", "export A failed", "boot B ok")
	check(t, c.Apply("capacity 3 6 12 72"))
	a, _ := c.Allocation("A")
	delete(h.Present.Workers, a.Worker)
	check(t, c.Reconcile(t.Context()))
	check(t, c.Provision(t.Context()))
	c = reopen(t, path, h)
	check(t, c.Provision(t.Context()))
	if s := c.Snapshot(); !s.Paused || len(s.Active) != 3 || s.Active[2].ID != "C" ||
		s.Active[2].Phase != "booting" || !slices.Equal(h.requests, []hosts.AttemptID{"A", "B"}) {
		t.Fatalf("after restart: %+v, requests %v", s, h.requests)
	}
	for _, event := range []string{"boot C ok", "boot C failed", "cancel C"} {
		if err := c.Apply(event); !errors.Is(err, controller.ErrPending) {
			t.Fatalf("%s with C pending: %v", event, err)
		}
	}

	apply(t, c, "finish B", "export B ok", "cleanup B failed")
	cleanUp(t, c, h, "A")
	if err := c.Apply("resume"); !errors.Is(err, controller.ErrQuarantined) || !c.Snapshot().Paused {
		t.Fatalf("resumed with B still quarantined: %v, %+v", err, c.Snapshot())
	}
	b, _ := c.Allocation("B")
	check(t, h.Cleanup(t.Context(), b))
	h.Stale = true
	if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrStale) {
		t.Fatalf("confirmed cleanup with stale inventory: %v", err)
	}
	if err := c.Apply("resume"); !errors.Is(err, controller.ErrUnreconciled) {
		t.Fatalf("resume after failed reconciliation: %v", err)
	}
	h.Stale = false
	check(t, c.Reconcile(t.Context()))
	c = reopen(t, path, h)
	check(t, c.Provision(t.Context()))
	if s := c.Snapshot(); !s.Paused || len(s.Active) != 1 || s.Active[0].ID != "C" ||
		len(s.Completed) != 2 || !slices.Equal(h.requests, []hosts.AttemptID{"A", "B"}) {
		t.Fatalf("before resume: %+v, requests %v", s, h.requests)
	}
	check(t, c.Apply(" resume "))
	if err := c.Apply("resume"); !errors.Is(err, controller.ErrPending) {
		t.Fatalf("second resume with C pending: %v", err)
	}
	check(t, c.Provision(t.Context()))
	c = reopen(t, path, h)
	check(t, c.Provision(t.Context()))
	if got, ok := c.Allocation("C"); !ok || got.Attempt != "C" || !slices.Equal(h.requests, []hosts.AttemptID{"A", "B", "C"}) {
		t.Fatalf("after resume: %+v, requests %v", got, h.requests)
	}
}

func TestQuarantineDefersRetryAfterLostReply(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	check(t, c.Apply("capacity 2 4 8 48"))
	interruptProvision(t, c, h, "B1", "after")
	original, err := h.Inventory(t.Context())
	check(t, err)
	delete(h.Present.Workers, a.Worker)

	c = reopen(t, path, h)
	check(t, c.Provision(t.Context()))
	cleanUp(t, c, h, "A1")
	if _, ok := c.Allocation("B1"); ok || !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1"}) {
		t.Fatalf("retried B1 while paused: %v", h.requests)
	}
	apply(t, c, "resume")
	b, ok := c.Allocation("B1")
	if !ok || original.Workers[b.Worker] != "B1" || original.Workspaces[b.Workspace] != "B1" ||
		!slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1", "B1", "A2"}) {
		t.Fatalf("after resume: allocation %+v, requests %v", b, h.requests)
	}
}

func TestResumeHonorsReducedCapacityBeforeRequestingWorkers(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	check(t, c.Apply("capacity 3 6 12 72"))
	apply(t, c, "cleanup A1 failed", "capacity 0 0 0 0")
	check(t, h.Cleanup(t.Context(), a))
	c = reopen(t, path, h)
	apply(t, c, "resume")
	if s := c.Snapshot(); s.Paused || s.Slots != 0 || len(s.Active) != 2 || len(h.Present.Workers) != 0 ||
		!slices.Equal(h.requests, []hosts.AttemptID{"A1"}) {
		t.Fatalf("after resume at zero capacity: %+v, requests %v", s, h.requests)
	}

	c = reopen(t, path, h)
	apply(t, c, "capacity 1 2 4 24")
	if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1"}) {
		t.Fatalf("one available slot: %v", h.requests)
	}
	apply(t, c, "boot B1 ok", "finish B1", "export B1 ok")
	cleanUp(t, c, h, "B1")
	if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1", "A2"}) {
		t.Fatalf("after B1 released the slot: %v", h.requests)
	}
}

func TestResumeAtZeroCapacityRecoversAnIssuedWorker(t *testing.T) {
	h := new(host)
	c, path, a := cleaning(t, h)
	check(t, c.Apply("capacity 3 6 12 72"))
	interruptProvision(t, c, h, "B1", "after")
	delete(h.Present.Workers, a.Worker)
	c = reopen(t, path, h)
	apply(t, c, "capacity 0 0 0 0")
	cleanUp(t, c, h, "A1")
	original, err := h.Inventory(t.Context())
	check(t, err)

	apply(t, c, "resume", "boot B1 ok", "finish B1", "export B1 ok")
	b, ok := c.Allocation("B1")
	if !ok || original.Workers[b.Worker] != "B1" || original.Workspaces[b.Workspace] != "B1" ||
		!slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1", "B1"}) {
		t.Fatalf("recovering B1 with A2 pending: %+v, requests %v", b, h.requests)
	}
}
