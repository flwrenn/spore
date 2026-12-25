package controller_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"github.com/flwrenn/spore/internal/config"
	"github.com/flwrenn/spore/internal/controller"
	"github.com/flwrenn/spore/internal/hosts"
)

type host struct {
	hosts.Fake
	requests []hosts.AttemptID
	before   func(hosts.AttemptID)
	after    func(*hosts.Allocation)
}

func (h *host) ProvisionAt(ctx context.Context, id hosts.AttemptID, revision hosts.Revision) (hosts.Allocation, error) {
	h.requests = append(h.requests, id)
	if h.before != nil {
		h.before(id)
	}
	a, err := h.Fake.ProvisionAt(ctx, id, revision)
	if err == nil && h.after != nil {
		h.after(&a)
	}
	return a, err
}

func create(t *testing.T, h hosts.Host) (*controller.Controller, string) {
	t.Helper()
	initial, err := config.Load("../../capacity.example.json")
	check(t, err)
	path := filepath.Join(t.TempDir(), "controller")
	c, err := controller.Create(path, initial, h)
	check(t, err)
	return c, path
}

func openOnly(t *testing.T, path string, h hosts.Host) *controller.Controller {
	t.Helper()
	c, err := controller.Open(path, h)
	check(t, err)
	return c
}

func reopen(t *testing.T, path string, h hosts.Host) *controller.Controller {
	t.Helper()
	c := openOnly(t, path, h)
	check(t, c.Reconcile(t.Context()))
	return c
}

func cleanUp(t *testing.T, c *controller.Controller, h hosts.Host, id hosts.AttemptID) {
	t.Helper()
	a, ok := c.Allocation(id)
	if !ok {
		t.Fatalf("no allocation for %s", id)
	}
	check(t, h.Cleanup(t.Context(), a))
	check(t, c.Reconcile(t.Context()))
	check(t, c.Provision(t.Context()))
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func apply(t *testing.T, c *controller.Controller, events ...string) {
	t.Helper()
	for _, event := range events {
		if err := c.Apply(event); err != nil {
			t.Fatalf("%s: %v", event, err)
		}
		check(t, c.Provision(t.Context()))
	}
}

func interruptProvision(t *testing.T, c *controller.Controller, h *host, id hosts.AttemptID, stage string) {
	t.Helper()
	stop := errors.New("stop controller")
	interrupt := func(attempt hosts.AttemptID) {
		if attempt == id {
			panic(stop)
		}
	}
	if stage == "before" {
		h.before = interrupt
	} else {
		h.after = func(a *hosts.Allocation) { interrupt(a.Attempt) }
	}
	defer func() {
		h.before, h.after = nil, nil
		if got := recover(); got != stop {
			t.Fatalf("expected interruption, got %v", got)
		}
	}()
	check(t, c.Provision(t.Context()))
}

func TestRestartDuringDispatch(t *testing.T) {
	order := []hosts.AttemptID{"A", "B", "C"}
	for i, id := range order {
		for _, stage := range []string{"before", "after"} {
			t.Run(stage+" "+string(id), func(t *testing.T) {
				h := new(host)
				c, path := create(t, h)
				apply(t, c, "pause", "capacity 3 6 12 72", "enqueue A alice web",
					"enqueue C alice web", "enqueue B bob api", "enqueue D bob api")
				check(t, c.Apply("resume"))
				c = reopen(t, path, h)
				if active := c.Snapshot().Active; len(active) != len(order) || len(h.requests) != 0 {
					t.Fatalf("before provisioning: held %+v, requests %v", active, h.requests)
				}
				interruptProvision(t, c, h, id, stage)
				created := i
				if stage == "after" {
					created++
				}
				c = reopen(t, path, h)
				before := c.Snapshot()
				if len(before.Active) != len(order) || len(before.Waiting) != 1 || before.Waiting[0].ID != "D" {
					t.Fatalf("incomplete dispatch after restart: %+v", before)
				}
				for j, job := range before.Active {
					_, confirmed := c.Allocation(order[j])
					if job.ID != string(order[j]) || job.Phase != "booting" || confirmed != (j < i) {
						t.Fatalf("reservation %d: %+v confirmed=%v", j, job, confirmed)
					}
				}
				inventory, err := h.Inventory(t.Context())
				check(t, err)
				if len(inventory.Workers) != created || len(inventory.Workspaces) != created {
					t.Fatalf("inventory at interruption: %+v", inventory)
				}
				if err := c.Apply("boot " + string(id) + " ok"); !errors.Is(err, controller.ErrPending) {
					t.Fatalf("boot before provisioning finished: %v", err)
				}
				wantRequests := slices.Concat(order[:i+1], order[i:])
				for range 2 {
					check(t, c.Provision(t.Context()))
					c = reopen(t, path, h)
					if !reflect.DeepEqual(c.Snapshot(), before) || !slices.Equal(h.requests, wantRequests) {
						t.Fatalf("recovered %+v with requests %v", c.Snapshot(), h.requests)
					}
					if len(h.Present.Workers) != len(order) || len(h.Present.Workspaces) != len(order) {
						t.Fatalf("unexpected inventory: %+v", h.Present)
					}
					for j, attempt := range order {
						a, ok := c.Allocation(attempt)
						if !ok || a.Attempt != attempt || h.Present.Workers[a.Worker] != attempt || h.Present.Workspaces[a.Workspace] != attempt {
							t.Fatalf("allocation for %s: %+v in %+v", attempt, a, h.Present)
						}
						if j < created && (inventory.Workers[a.Worker] != attempt || inventory.Workspaces[a.Workspace] != attempt) {
							t.Fatalf("replaced allocation for %s: %+v, original inventory %+v", attempt, a, inventory)
						}
					}
				}
			})
		}
	}
}

func TestPauseAndRotationSurviveRestart(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	apply(t, c, "enqueue A1 alice web", "enqueue C1 carol web", "offline carol",
		"enqueue A2 alice web", "enqueue B1 bob api", "enqueue A3 alice app",
		"boot A1 ok", "finish A1", "export A1 ok", "pause")
	cleanUp(t, c, h, "A1")
	apply(t, c, "capacity 2 4 8 48")
	c = reopen(t, path, h)
	check(t, c.Provision(t.Context()))
	s := c.Snapshot()
	if !s.Paused || s.Slots != 2 || !slices.Equal(s.Offline, []string{"carol"}) ||
		len(s.Waiting) != 4 || len(s.Active) != 0 || !slices.Equal(h.requests, []hosts.AttemptID{"A1"}) {
		t.Fatalf("recovered %+v with requests %v", s, h.requests)
	}
	apply(t, c, "resume")
	c = reopen(t, path, h)
	if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1", "A3"}) {
		t.Fatalf("owner/repo rotation: %v", h.requests)
	}
	apply(t, c, "boot B1 failed", "export B1 failed", "  cleanup\tB1 failed ", "online carol")
	c = openOnly(t, path, h)
	s = c.Snapshot()
	if _, ok := c.Allocation("B1"); !ok || !s.Paused || s.Active[0].Phase != "quarantined" || len(h.requests) != 3 {
		t.Fatalf("lost quarantine or pause: %+v, %v", s, h.requests)
	}
	check(t, c.Reconcile(t.Context()))
	cleanUp(t, c, h, "B1")
	apply(t, c, "enqueue A1 alice web")
	if s := c.Snapshot(); !s.Paused || len(s.Active) != 1 || len(h.requests) != 3 {
		t.Fatalf("started before resume: %+v, %v", s, h.requests)
	}
	apply(t, c, "resume")
	if !slices.Equal(h.requests, []hosts.AttemptID{"A1", "B1", "A3", "C1"}) {
		t.Fatalf("requests after reconnect: %v", h.requests)
	}
}

func TestCleanupFailurePrecedesPendingRequest(t *testing.T) {
	h := new(host)
	c, path, _ := cleaning(t, h)
	check(t, c.Apply("capacity 2 4 8 48"))
	if err := c.Apply("cleanup B1 failed"); !errors.Is(err, controller.ErrPending) {
		t.Fatalf("quarantined a job without a worker: %v", err)
	}
	apply(t, c, "cleanup A1 failed", "enqueue C1 carol web")
	c = reopen(t, path, h)
	check(t, c.Provision(t.Context()))
	if s := c.Snapshot(); !s.Paused || len(s.Active) != 2 || s.Active[0].Phase != "quarantined" ||
		s.Active[1].ID != "B1" || len(s.Waiting) != 2 || s.Waiting[1].ID != "C1" ||
		!slices.Equal(h.requests, []hosts.AttemptID{"A1"}) {
		t.Fatalf("after reporting failure: %+v, requests %v", s, h.requests)
	}
}

func TestReconnectWhilePaused(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	want := []hosts.AttemptID{"A1", "B1", "A2", "B2", "A3", "B3"}
	apply(t, c, "enqueue A1 alice web", "boot A1 ok",
		"enqueue B1 bob api", "enqueue B2 bob api", "enqueue B3 bob api",
		"enqueue A2 alice web", "enqueue A3 alice web",
		"offline alice", "finish A1", "export A1 ok")
	cleanUp(t, c, h, "A1")
	apply(t, c, "boot B1 ok", "pause", "online alice", "finish B1", "export B1 ok")
	cleanUp(t, c, h, "B1")

	c = reopen(t, path, h)
	s := c.Snapshot()
	if !s.Paused || len(s.Active) != 0 || len(s.Waiting) != 4 || !slices.Equal(h.requests, want[:2]) {
		t.Fatalf("paused with a free slot: %+v, requests %v", s, h.requests)
	}
	apply(t, c, "resume")
	for _, attempt := range want[2:] {
		id := string(attempt)
		apply(t, c, "boot "+id+" ok", "finish "+id, "export "+id+" ok")
		cleanUp(t, c, h, attempt)
	}
	s = c.Snapshot()
	if !slices.Equal(h.requests, want) || len(s.Active) != 0 || len(s.Waiting) != 0 || len(s.Completed) != len(want) {
		t.Fatalf("after resume: %+v, requests %v, want %v", s, h.requests, want)
	}
	for _, job := range s.Completed {
		if job.Outcome != "succeeded" {
			t.Errorf("%s finished with %s", job.ID, job.Outcome)
		}
	}
}

func TestFailedWritesStopDispatch(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	apply(t, c, "pause", "capacity 2 4 8 48", "enqueue A alice web", "enqueue B bob api")
	block := func() {
		check(t, os.Rename(path, path+".saved"))
		check(t, os.Mkdir(path, 0700))
	}
	restore := func() {
		check(t, os.Remove(path))
		check(t, os.Rename(path+".saved", path))
	}
	before := c.Snapshot()
	block()
	if err := c.Apply("resume"); err == nil || !reflect.DeepEqual(c.Snapshot(), before) || len(h.requests) != 0 {
		t.Fatalf("advanced on failed reservation write: %v, %+v, %v", err, c.Snapshot(), h.requests)
	}
	restore()

	check(t, c.Apply("resume"))
	h.after = func(*hosts.Allocation) { block() }
	if err := c.Provision(t.Context()); err == nil || !slices.Equal(h.requests, []hosts.AttemptID{"A"}) {
		t.Fatalf("advanced on failed allocation write: %v, %v", err, h.requests)
	}
	h.after = nil
	restore()
	if _, ok := c.Allocation("A"); ok {
		t.Fatal("exposed uncommitted reply")
	}
	if err := c.Apply("boot A ok"); !errors.Is(err, controller.ErrPending) {
		t.Fatal("advanced past failed allocation write")
	}
	c = reopen(t, path, h)
	if len(c.Snapshot().Active) != 2 {
		t.Fatalf("lost reservation after failed write: %+v", c.Snapshot())
	}
	check(t, c.Provision(t.Context()))
	if !slices.Equal(h.requests, []hosts.AttemptID{"A", "A", "B"}) || len(h.Present.Workers) != 2 || len(h.Present.Workspaces) != 2 {
		t.Fatalf("requests %v, inventory %+v", h.requests, h.Present)
	}
}

func TestUnsyncableDirectoryStopsSaveBeforeItChangesTheFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs directory permissions that apply to this user")
	}
	h := new(host)
	c, path := create(t, h)
	dir := filepath.Dir(path)
	check(t, os.Chmod(dir, 0300)) // files can be replaced, but the directory cannot be opened
	t.Cleanup(func() { os.Chmod(dir, 0700) })
	if err := c.Apply("enqueue A alice web"); !errors.Is(err, os.ErrPermission) {
		t.Errorf("saved without syncing the directory: %v", err)
	}
	check(t, os.Chmod(dir, 0700))
	c = reopen(t, path, h)
	if s := c.Snapshot(); len(s.Active)+len(s.Waiting) != 0 {
		t.Fatalf("kept an event after a failed save: %+v", s)
	}
	apply(t, c, "enqueue A alice web")
}

func TestHostUnavailableBlocksNewEvents(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	h.Unavailable = true
	check(t, c.Apply("enqueue A alice web"))
	if err := c.Provision(t.Context()); !errors.Is(err, hosts.ErrUnavailable) {
		t.Fatalf("unavailable host: %v", err)
	}
	c = openOnly(t, path, h)
	if err := c.Reconcile(t.Context()); !errors.Is(err, hosts.ErrUnavailable) {
		t.Fatalf("recovery: %v", err)
	}
	if err := c.Provision(t.Context()); !errors.Is(err, controller.ErrUnreconciled) {
		t.Fatalf("provisioned without inventory: %v", err)
	}
	if err := c.Apply("enqueue B bob api"); !errors.Is(err, controller.ErrUnreconciled) {
		t.Fatal("accepted demand during failed recovery")
	}
	h.Unavailable = false
	check(t, c.Reconcile(t.Context()))
	if err := c.Apply("enqueue B bob api"); !errors.Is(err, controller.ErrPending) {
		t.Fatal("accepted demand before provisioning finished")
	}
	check(t, c.Provision(t.Context()))
	apply(t, c, "boot A ok")
	s := reopen(t, path, h).Snapshot()
	if len(s.Active) != 1 || s.Active[0].ID != "A" || s.Active[0].Phase != "running" || len(s.Waiting) != 0 {
		t.Fatalf("recovered %+v", s)
	}
}

func TestRejectInvalidAllocation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*hosts.Allocation, hosts.Allocation)
	}{
		{"wrong attempt", func(a *hosts.Allocation, _ hosts.Allocation) { a.Attempt = "other" }},
		{"missing worker", func(a *hosts.Allocation, _ hosts.Allocation) { a.Worker = "" }},
		{"missing disk", func(a *hosts.Allocation, _ hosts.Allocation) { a.Workspace = "" }},
		{"unissued disk", func(a *hosts.Allocation, _ hosts.Allocation) { a.Workspace = "wrong-disk" }},
		{"shared worker", func(a *hosts.Allocation, held hosts.Allocation) { a.Worker = held.Worker }},
		{"shared disk", func(a *hosts.Allocation, held hosts.Allocation) { a.Workspace = held.Workspace }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := new(host)
			c, path := create(t, h)
			apply(t, c, "capacity 2 4 8 48", "enqueue A alice web")
			first, _ := c.Allocation("A")
			check(t, c.Apply("enqueue B bob api"))
			h.after = func(a *hosts.Allocation) { tc.change(a, first) }
			if err := c.Provision(t.Context()); err == nil {
				t.Fatal("accepted invalid allocation")
			}
			h.after = nil
			c = reopen(t, path, h)
			check(t, c.Provision(t.Context()))
			if a, ok := c.Allocation("B"); !ok || a.Attempt != "B" || !slices.Equal(h.requests, []hosts.AttemptID{"A", "B", "B"}) {
				t.Fatalf("recovered %+v with requests %v", a, h.requests)
			}
		})
	}
}

func TestHostRejectsAnotherHistory(t *testing.T) {
	h := new(host)
	alice, path := create(t, h)
	apply(t, alice, "enqueue A1 alice web")
	first, _ := alice.Allocation("A1")

	cfg, err := config.Load("../../capacity.example.json")
	check(t, err)
	other := path + ".other"
	if _, err := controller.Create(other, cfg, h); !errors.Is(err, hosts.ErrOwnership) {
		t.Errorf("second history on the same host: %v", err)
	}
	if _, err := os.Stat(other); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("second history published: %v", err)
	}

	bob, foreign := create(t, new(host))
	apply(t, bob, "enqueue A1 bob api")
	if _, err := controller.Open(foreign, h); !errors.Is(err, hosts.ErrOwnership) {
		t.Errorf("opened Bob's history on Alice's host: %v", err)
	}
	if a, ok := reopen(t, path, h).Allocation("A1"); !ok || a != first {
		t.Fatalf("lost Alice's allocation: %+v", a)
	}
}

func TestCreateRefusesStandaloneAllocations(t *testing.T) {
	cfg, err := config.Load("../../capacity.example.json")
	check(t, err)
	for _, stage := range []string{"live", "cleaned"} {
		t.Run(stage, func(t *testing.T) {
			h := new(hosts.Fake)
			a, err := h.Provision(t.Context(), "A1")
			check(t, err)
			if stage == "cleaned" {
				check(t, h.Cleanup(t.Context(), a))
			}
			path := filepath.Join(t.TempDir(), "state")
			if _, err := controller.Create(path, cfg, h); !errors.Is(err, hosts.ErrOwnership) {
				t.Errorf("created history over a standalone allocation: %v", err)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("published a new history: %v", err)
			}
			got, err := h.Provision(t.Context(), "A1")
			check(t, err)
			if got != a {
				t.Fatalf("standalone allocation changed: %+v", got)
			}
		})
	}
}

func TestBoundHostRejectsStandaloneProvision(t *testing.T) {
	h := new(hosts.Fake)
	c, path := create(t, h)
	check(t, c.Apply("enqueue A1 alice web"))
	if _, err := h.Provision(t.Context(), "A1"); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("standalone provision on a bound host: %v", err)
	}
	if len(h.Present.Workers)+len(h.Present.Workspaces) != 0 {
		t.Fatal("standalone request created resources")
	}
	check(t, c.Provision(t.Context()))
	if _, ok := reopen(t, path, h).Allocation("A1"); !ok {
		t.Fatal("controller lost its reservation")
	}
}

func TestStaleCopyCannotForkHistory(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	data, err := os.ReadFile(path)
	check(t, err)
	copyPath := path + ".copy"
	check(t, os.WriteFile(copyPath, data, 0600))
	stale := reopen(t, copyPath, h)

	apply(t, c, "enqueue A1 alice web")
	if _, err := controller.Open(copyPath, h); !errors.Is(err, hosts.ErrOwnership) {
		t.Errorf("opened a stale copy: %v", err)
	}
	if err := stale.Apply("enqueue A1 bob api"); !errors.Is(err, hosts.ErrOwnership) {
		t.Errorf("forked a stale copy: %v", err)
	}
	check(t, os.Rename(path, path+".moved"))
	if _, ok := reopen(t, path+".moved", h).Allocation("A1"); !ok {
		t.Fatal("lost the original reservation after rename")
	}
}

func TestRejectedControllerCopyKeepsOwner(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	apply(t, c, "pause", "offline carol", "resume")
	stale := *c
	apply(t, c, "enqueue A1 alice web")
	first, _ := c.Allocation("A1")

	if err := stale.Apply("enqueue A1 bob api"); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("stale enqueue: %v", err)
	}
	apply(t, c, "boot A1 ok")
	fresh := reopen(t, path, h)
	got, _ := fresh.Allocation("A1")
	if job := fresh.Snapshot().Active[0]; job.Owner != "alice" || got != first {
		t.Fatalf("rejected enqueue changed Alice's reservation: job=%+v allocation=%+v", job, got)
	}
}

func TestFailedCreateLeavesHostUnbound(t *testing.T) {
	h := new(host)
	cfg, err := config.Load("../../capacity.example.json")
	check(t, err)
	path := filepath.Join(t.TempDir(), "missing", "state")
	if _, err := controller.Create(path, cfg, h); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("create in missing directory: %v", err)
	}
	create(t, h)
}

func TestLegacyHistoryBindsOnce(t *testing.T) {
	legacy, err := os.ReadFile("testdata/unbound")
	check(t, err)
	path := filepath.Join(t.TempDir(), "state")
	check(t, os.WriteFile(path, legacy, 0600))
	h := new(host)
	want, err := h.Provision(t.Context(), "A1")
	check(t, err)
	if got, ok := reopen(t, path, h).Allocation("A1"); !ok || got != want {
		t.Fatalf("legacy allocation: %+v", got)
	}
	upgraded, err := os.ReadFile(path)
	check(t, err)
	if _, err := controller.Open(path, new(host)); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("upgraded file on a fresh host: %v", err)
	}
	reopen(t, path, h)
	again, err := os.ReadFile(path)
	check(t, err)
	if !bytes.Equal(again, upgraded) {
		t.Fatal("reopening changed the upgraded history")
	}
	check(t, os.WriteFile(path, legacy, 0600))
	if _, err := controller.Open(path, h); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("legacy file on a bound host: %v", err)
	}
}

func TestLegacyQuarantinePausesBeforeRelease(t *testing.T) {
	// This history reserved B1 after quarantining A1, before the pause rule.
	legacy, err := os.ReadFile("testdata/quarantined")
	check(t, err)
	for _, stage := range []string{"present", "cleaned"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state")
			check(t, os.WriteFile(path, legacy, 0600))
			h := new(host)
			a, err := h.Provision(t.Context(), "A1")
			check(t, err)
			if stage == "cleaned" {
				check(t, h.Cleanup(t.Context(), a))
			}
			c := reopen(t, path, h)
			check(t, c.Provision(t.Context()))
			if s := c.Snapshot(); !s.Paused || len(s.Waiting) != 1 || s.Waiting[0].ID != "A2" || len(h.requests) != 0 {
				t.Fatalf("after upgrade: %+v, requests %v", s, h.requests)
			}
			if stage == "present" {
				cleanUp(t, c, h, "A1")
			}
			c = reopen(t, path, h)
			if s := c.Snapshot(); !s.Paused || len(s.Active) != 1 || s.Active[0].ID != "B1" || len(h.requests) != 0 {
				t.Fatalf("after release: %+v, requests %v", s, h.requests)
			}
			apply(t, c, "resume")
			if !slices.Equal(h.requests, []hosts.AttemptID{"B1", "A2"}) {
				t.Fatalf("requests after resume: %v", h.requests)
			}
		})
	}
}

func TestLegacyHistoryRequiresCompletedAllocation(t *testing.T) {
	legacy, err := os.ReadFile("testdata/pending")
	check(t, err)
	path := filepath.Join(t.TempDir(), "state")
	check(t, os.WriteFile(path, legacy, 0600))
	h := new(hosts.Fake)
	if _, err := controller.Open(path, h); !errors.Is(err, hosts.ErrOwnership) {
		t.Fatalf("opened history without a record for completed A1: %v", err)
	}
	after, err := os.ReadFile(path)
	check(t, err)
	if !bytes.Equal(legacy, after) {
		t.Fatal("rewrote rejected legacy file")
	}

	a, err := h.Provision(t.Context(), "A1")
	check(t, err)
	check(t, h.Cleanup(t.Context(), a))
	b, err := h.Provision(t.Context(), "B1")
	check(t, err)
	c := reopen(t, path, h)
	check(t, c.Provision(t.Context()))
	if got, ok := c.Allocation("B1"); !ok || got != b {
		t.Fatalf("lost B1's pending reply: %+v", got)
	}
}

func TestLegacyHistoryRejectsUnrelatedAllocations(t *testing.T) {
	legacy, err := os.ReadFile("testdata/unbound")
	check(t, err)
	for _, stage := range []string{"missing", "different pair", "extra cleaned"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state")
			check(t, os.WriteFile(path, legacy, 0600))
			h := new(hosts.Fake)
			if stage == "different pair" {
				h.Present.Workers = map[hosts.WorkerID]hosts.AttemptID{"worker-1": "other"}
				_, err := h.Provision(t.Context(), "A1")
				check(t, err)
			}
			if stage == "extra cleaned" {
				_, err := h.Provision(t.Context(), "A1")
				check(t, err)
				b, err := h.Provision(t.Context(), "B1")
				check(t, err)
				check(t, h.Cleanup(t.Context(), b))
			}
			if _, err := controller.Open(path, h); !errors.Is(err, hosts.ErrOwnership) {
				t.Fatalf("opened inconsistent legacy file: %v", err)
			}
			after, err := os.ReadFile(path)
			check(t, err)
			if !bytes.Equal(legacy, after) {
				t.Fatal("rewrote rejected legacy file")
			}
			_, err = h.Provision(t.Context(), "A1")
			check(t, err)
		})
	}
}

func TestCreateRefusesOverwriteAndOpenRequiresState(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	apply(t, c, "enqueue A alice web")
	cfg, err := config.Load("../../capacity.example.json")
	check(t, err)
	if _, err := controller.Create(path, cfg, h); !errors.Is(err, os.ErrExist) {
		t.Fatalf("create over existing state: %v", err)
	}
	if _, ok := reopen(t, path, h).Allocation("A"); !ok {
		t.Fatal("overwrote a confirmed allocation")
	}
	if _, err := controller.Open(path+".missing", h); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open missing state: %v", err)
	}
}

func TestRejectInvalidInputAndDamagedHistory(t *testing.T) {
	h := new(host)
	c, path := create(t, h)
	for _, event := range []string{"enqueue bad\x00id alice web", "boot A ok", "capacity -1 4 8 48"} {
		if err := c.Apply(event); err == nil {
			t.Fatalf("accepted %q", event)
		}
	}
	apply(t, c, "enqueue A alice web")
	data, err := os.ReadFile(path)
	check(t, err)
	data = bytes.Replace(data, []byte("alice"), []byte("carol"), 1)
	check(t, os.WriteFile(path, data, 0600))
	if _, err := controller.Open(path, h); err == nil || !slices.Equal(h.requests, []hosts.AttemptID{"A"}) {
		t.Fatalf("damaged file: %v, requests %v", err, h.requests)
	}
}
