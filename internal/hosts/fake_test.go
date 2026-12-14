package hosts_test

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/flwrenn/spore/internal/hosts"
)

func TestRecoverLostReplyWithOnlyTheDiskLeft(t *testing.T) {
	fake := new(hosts.Fake)
	provision(t, fake, "A1")
	original := inventory(t, fake)
	clear(fake.Present.Workers)

	recovered := provision(t, fake, "A1")
	if recovered.Attempt != "A1" || recovered.Worker == "" || recovered.Workspace == "" ||
		original.Workers[recovered.Worker] != "A1" || original.Workspaces[recovered.Workspace] != "A1" {
		t.Fatalf("recovered %+v from original inventory %+v", recovered, original)
	}
	checkInventory(t, fake, hosts.Inventory{Workspaces: original.Workspaces})
	if err := fake.Cleanup(t.Context(), recovered); err != nil {
		t.Fatal(err)
	}
	checkInventory(t, fake, hosts.Inventory{})
}

func TestInventoryIsADetachedSnapshot(t *testing.T) {
	fake := new(hosts.Fake)
	first := provision(t, fake, "A1")
	next := provision(t, fake, "A2")
	if next.Worker == first.Worker || next.Workspace == first.Workspace {
		t.Fatalf("attempts share resources: %+v and %+v", first, next)
	}
	want := hosts.Inventory{
		Workers:    map[hosts.WorkerID]hosts.AttemptID{first.Worker: "A1", next.Worker: "A2"},
		Workspaces: map[hosts.WorkspaceID]hosts.AttemptID{first.Workspace: "A1", next.Workspace: "A2"},
	}
	got := inventory(t, fake)
	clear(got.Workers)
	got.Workspaces[first.Workspace] = "changed"
	checkInventory(t, fake, want)
}

func TestNewAttemptAfterInventoryLoss(t *testing.T) {
	fake := new(hosts.Fake)
	first := provision(t, fake, "A1")
	fake.Present = hosts.Inventory{}
	next := provision(t, fake, "A2")
	if next.Worker == first.Worker || next.Workspace == first.Workspace {
		t.Fatalf("reused resources: %+v and %+v", first, next)
	}
	if err := fake.Cleanup(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	checkInventory(t, fake, hosts.Inventory{
		Workers:    map[hosts.WorkerID]hosts.AttemptID{next.Worker: "A2"},
		Workspaces: map[hosts.WorkspaceID]hosts.AttemptID{next.Workspace: "A2"},
	})
}

func TestExistingDiskDoesNotGrantOwnership(t *testing.T) {
	old := provision(t, new(hosts.Fake), "A1")
	fake := new(hosts.Fake)
	fake.Present.Workspaces = map[hosts.WorkspaceID]hosts.AttemptID{old.Workspace: old.Attempt}
	before := inventory(t, fake)
	rejectCleanup(t, fake, old)
	if _, err := fake.Provision(t.Context(), old.Attempt); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("provisioned alongside a disk of unknown origin: %v", err)
	}
	checkInventory(t, fake, before)
	a := provision(t, fake, "B1")
	if err := fake.Cleanup(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	checkInventory(t, fake, before)
}

func TestProvisionAndCleanupRetries(t *testing.T) {
	for _, tc := range []struct {
		name              string
		worker, workspace bool
	}{
		{"both present", true, true},
		{"leftover disk", false, true},
		{"missing disk", true, false},
		{"both gone", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := new(hosts.Fake)
			provision(t, fake, "B1")
			fake.Present.Workspaces["unmanaged"] = ""
			unrelated := inventory(t, fake)
			a := provision(t, fake, "A1")
			fake.Present.Workers["extra"] = "A1"
			unrelated.Workers["extra"] = "A1"
			partial := inventory(t, fake)
			if !tc.worker {
				delete(fake.Present.Workers, a.Worker)
				delete(partial.Workers, a.Worker)
			}
			if !tc.workspace {
				delete(fake.Present.Workspaces, a.Workspace)
				delete(partial.Workspaces, a.Workspace)
			}
			checkInventory(t, fake, partial)
			for _, want := range []hosts.Inventory{partial, unrelated} {
				recovered := provision(t, fake, a.Attempt)
				if recovered != a {
					t.Fatalf("retry returned %+v, want %+v", recovered, a)
				}
				checkInventory(t, fake, want)
				if err := fake.Cleanup(t.Context(), recovered); err != nil {
					t.Fatal(err)
				}
				checkInventory(t, fake, unrelated)
			}
		})
	}
}

func TestRejectInvalidIdentitiesBeforeMutation(t *testing.T) {
	fake := new(hosts.Fake)
	a := provision(t, fake, "A1")
	b := provision(t, fake, "B1")
	before := inventory(t, fake)
	for _, id := range []hosts.AttemptID{"", " ", "A B", "A1\n", "\x00", "\xff"} {
		if _, err := fake.Provision(t.Context(), id); !errors.Is(err, hosts.ErrInvalidAttempt) {
			t.Fatalf("provision %q returned %v", id, err)
		}
		checkInventory(t, fake, before)
	}
	for _, bad := range []hosts.Allocation{
		{},
		{Attempt: "unknown", Worker: a.Worker, Workspace: a.Workspace},
		{Attempt: a.Attempt, Worker: a.Worker},
		{Attempt: a.Attempt, Workspace: a.Workspace},
		{Attempt: b.Attempt, Worker: a.Worker, Workspace: a.Workspace},
		{Attempt: a.Attempt, Worker: b.Worker, Workspace: a.Workspace},
		{Attempt: a.Attempt, Worker: a.Worker, Workspace: b.Workspace},
	} {
		rejectCleanup(t, fake, bad)
	}
}

func TestCleanupChecksBothOwnersBeforeDeletingEither(t *testing.T) {
	fake := new(hosts.Fake)
	a := provision(t, fake, "A1")
	for _, owner := range []hosts.AttemptID{"", "B1"} {
		fake.Present.Workspaces[a.Workspace] = owner
		rejectCleanup(t, fake, a)
		fake.Present.Workspaces[a.Workspace] = a.Attempt
		fake.Present.Workers[a.Worker] = owner
		rejectCleanup(t, fake, a)
		fake.Present.Workers[a.Worker] = a.Attempt
	}
}

func TestCleanupRetryPreservesReplacementDisk(t *testing.T) {
	fake := new(hosts.Fake)
	a := provision(t, fake, "A1")
	if err := fake.Cleanup(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	fake.Present.Workspaces[a.Workspace] = ""
	rejectCleanup(t, fake, a)
}

func rejectCleanup(t *testing.T, h hosts.Host, a hosts.Allocation) {
	t.Helper()
	before := inventory(t, h)
	if err := h.Cleanup(t.Context(), a); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("cleanup %+v in %+v returned %v", a, before, err)
	}
	checkInventory(t, h, before)
}

func TestUntrustedInventoryAndCancellationPreserveResources(t *testing.T) {
	fake := new(hosts.Fake)
	a := provision(t, fake, "A1")
	before := inventory(t, fake)
	checkBlocked := func(ctx context.Context, want error) {
		t.Helper()
		if _, err := fake.Inventory(ctx); !errors.Is(err, want) {
			t.Fatalf("inventory returned %v, want %v", err, want)
		}
		if _, err := fake.Provision(ctx, "B1"); !errors.Is(err, want) {
			t.Fatalf("provision returned %v, want %v", err, want)
		}
		if err := fake.Cleanup(ctx, a); !errors.Is(err, want) {
			t.Fatalf("cleanup returned %v, want %v", err, want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	checkBlocked(ctx, context.Canceled)
	checkInventory(t, fake, before)

	fake.Unavailable = true
	checkBlocked(t.Context(), hosts.ErrUnavailable)
	fake.Unavailable = false
	checkInventory(t, fake, before)
	fake.Stale = true
	checkBlocked(t.Context(), hosts.ErrStale)
	fake.Stale = false
	checkInventory(t, fake, before)
	if err := fake.Cleanup(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	checkInventory(t, fake, hosts.Inventory{})
}

func provision(t *testing.T, h hosts.Host, id hosts.AttemptID) hosts.Allocation {
	t.Helper()
	a, err := h.Provision(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func inventory(t *testing.T, h hosts.Host) hosts.Inventory {
	t.Helper()
	got, err := h.Inventory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func checkInventory(t *testing.T, h hosts.Host, want hosts.Inventory) {
	t.Helper()
	got := inventory(t, h)
	if !maps.Equal(got.Workers, want.Workers) || !maps.Equal(got.Workspaces, want.Workspaces) {
		t.Fatalf("inventory %+v, want %+v", got, want)
	}
}
