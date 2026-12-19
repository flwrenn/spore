package scheduler

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func enqueue(t *testing.T, s *State, jobs ...Job) {
	t.Helper()
	for _, j := range jobs {
		if err := s.Enqueue(j); err != nil {
			t.Fatalf("Enqueue(%+v): %v", j, err)
		}
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func complete(t *testing.T, s *State, id string) {
	t.Helper()
	ok(t, s.Finish(id))
	ok(t, s.Cleanup(id, true))
}

func ids(jobs []Job) string {
	out := make([]string, len(jobs))
	for i, j := range jobs {
		out[i] = j.ID
	}
	return strings.Join(out, " ")
}

func activeIDs(s *State) string {
	var out []string
	for _, a := range s.Snapshot().Active {
		out = append(out, a.ID+":"+a.Phase)
	}
	return strings.Join(out, " ")
}

func drain(t *testing.T, s *State) string {
	t.Helper()
	var order []Job
	for {
		started := s.Dispatch()
		if len(started) == 0 {
			return ids(order)
		}
		for _, j := range started {
			order = append(order, j)
			complete(t, s, j.ID)
		}
	}
}

func expect(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestArrivingOwnerGetsNextSlotBeforeActiveOwnersQueue(t *testing.T) {
	s := New(1)
	enqueue(t, s, Job{"A1", "a", "r"}, Job{"A2", "a", "r"})
	expect(t, "first dispatch", ids(s.Dispatch()), "A1")

	enqueue(t, s, Job{"B1", "b", "r"})
	expect(t, "dispatch with a full slot", ids(s.Dispatch()), "")

	complete(t, s, "A1")
	expect(t, "next slot", ids(s.Dispatch()), "B1")
	complete(t, s, "B1")
	expect(t, "slot after that", ids(s.Dispatch()), "A2")
}

func TestRotationAfterExclusiveUse(t *testing.T) {
	s := New(1)
	enqueue(t, s, Job{"A1", "a", "web"}, Job{"A2", "a", "web"}, Job{"A3", "a", "web"}, Job{"A4", "a", "web"})
	expect(t, "first", ids(s.Dispatch()), "A1")
	complete(t, s, "A1")
	expect(t, "second", ids(s.Dispatch()), "A2")
	enqueue(t, s, Job{"B1", "b", "api"}, Job{"B2", "b", "api"})
	complete(t, s, "A2")
	expect(t, "rotation", drain(t, s), "B1 A3 B2 A4")
}

func TestOnlyDispatchStartsJobs(t *testing.T) {
	s := New(0)
	enqueue(t, s, Job{"A1", "a", "web"})
	ok(t, s.SetSlots(1))
	s.SetPaused(false)
	ok(t, s.SetOnline("a", true))
	expect(t, "active before dispatch", activeIDs(s), "")
	expect(t, "dispatched", ids(s.Dispatch()), "A1")
}

func TestArrivingRepoGetsNextSlotWithinOwner(t *testing.T) {
	s := New(1)
	enqueue(t, s, Job{"X1", "a", "x"}, Job{"X2", "a", "x"})
	expect(t, "first dispatch", ids(s.Dispatch()), "X1")

	enqueue(t, s, Job{"Y1", "a", "y"})
	complete(t, s, "X1")
	expect(t, "next slot", ids(s.Dispatch()), "Y1")
	complete(t, s, "Y1")
	expect(t, "slot after that", ids(s.Dispatch()), "X2")
}

func TestOwnersRotateFirstThenReposAndEachRepoIsFIFO(t *testing.T) {
	s := New(1)
	enqueue(t, s,
		Job{"a-x-1", "a", "x"}, Job{"a-x-2", "a", "x"}, Job{"a-x-3", "a", "x"},
		Job{"a-y-1", "a", "y"},
		Job{"b-x-1", "b", "x"}, Job{"b-x-2", "b", "x"},
		Job{"c-z-1", "c", "z"},
	)
	expect(t, "start order", drain(t, s),
		"a-x-1 b-x-1 c-z-1 a-y-1 b-x-2 a-x-2 a-x-3")
}

func TestRotationFillsSeveralSlotsInOneDispatch(t *testing.T) {
	s := New(3)
	enqueue(t, s,
		Job{"A1", "a", "r"}, Job{"A2", "a", "r"}, Job{"A3", "a", "r"},
		Job{"B1", "b", "r"},
	)
	expect(t, "dispatch", ids(s.Dispatch()), "A1 B1 A2")
	expect(t, "second dispatch", ids(s.Dispatch()), "")
}

func TestOfflineOwnerWaitsThenRejoinsRotation(t *testing.T) {
	s := New(1)
	ok(t, s.SetOnline("a", false))
	enqueue(t, s, Job{"A1", "a", "r"}, Job{"B1", "b", "r"}, Job{"B2", "b", "r"})

	expect(t, "dispatch while a is offline", ids(s.Dispatch()), "B1")
	complete(t, s, "B1")

	ok(t, s.SetOnline("a", true))
	expect(t, "after reconnect", drain(t, s), "A1 B2")
}

func TestReconnectSharesSlotsInOneDispatch(t *testing.T) {
	s := New(2)
	enqueue(t, s,
		Job{"A1", "a", "web"}, Job{"A2", "a", "web"}, Job{"A3", "a", "web"}, Job{"A4", "a", "web"},
	)
	expect(t, "initial starts", ids(s.Dispatch()), "A1 A2")
	enqueue(t, s,
		Job{"B1", "b", "api"}, Job{"B2", "b", "api"}, Job{"B3", "b", "api"}, Job{"B4", "b", "api"},
	)
	ok(t, s.SetOnline("a", false))
	expect(t, "after disconnect", activeIDs(s), "A1:running A2:running")
	complete(t, s, "A1")
	complete(t, s, "A2")
	expect(t, "offline starts", ids(s.Dispatch()), "B1 B2")
	expect(t, "still queued", ids(s.Snapshot().Waiting), "A3 A4 B3 B4")

	ok(t, s.SetOnline("a", true))
	expect(t, "reconnect with full slots", ids(s.Dispatch()), "")
	complete(t, s, "B1")
	complete(t, s, "B2")
	expect(t, "first batch after reconnect", ids(s.Dispatch()), "A3 B3")
	complete(t, s, "A3")
	complete(t, s, "B3")
	expect(t, "second batch", ids(s.Dispatch()), "A4 B4")
}

func TestOnlyOfflineOwnersLeaveSlotsIdle(t *testing.T) {
	s := New(2)
	ok(t, s.SetOnline("a", false))
	enqueue(t, s, Job{"A1", "a", "r"})
	expect(t, "dispatch", ids(s.Dispatch()), "")
	expect(t, "waiting", ids(s.Snapshot().Waiting), "A1")
}

func TestZeroSlotsPauseAndShrinkNeverInterruptActiveJobs(t *testing.T) {
	s := New(2)
	enqueue(t, s, Job{"A1", "a", "r"}, Job{"B1", "b", "r"}, Job{"C1", "c", "r"})
	expect(t, "dispatch", ids(s.Dispatch()), "A1 B1")

	ok(t, s.SetSlots(0))
	s.SetPaused(true)
	expect(t, "dispatch at zero slots, paused", ids(s.Dispatch()), "")
	expect(t, "active", activeIDs(s), "A1:running B1:running")

	ok(t, s.SetSlots(1))
	s.SetPaused(false)
	complete(t, s, "A1")
	expect(t, "dispatch while over capacity", ids(s.Dispatch()), "")

	complete(t, s, "B1")
	s.SetPaused(true)
	expect(t, "dispatch while paused", ids(s.Dispatch()), "")
	s.SetPaused(false)
	expect(t, "dispatch after resume", ids(s.Dispatch()), "C1")
}

func TestCancelRemovesWaitingJobAndSendsRunningJobToCleaning(t *testing.T) {
	s := New(1)
	enqueue(t, s, Job{"A1", "a", "r"}, Job{"A2", "a", "r"}, Job{"A3", "a", "r"})
	s.Dispatch()

	ok(t, s.Cancel("A2"))
	expect(t, "waiting", ids(s.Snapshot().Waiting), "A3")

	ok(t, s.Cancel("A1"))
	expect(t, "active", activeIDs(s), "A1:cleaning")
	expect(t, "dispatch during cleanup", ids(s.Dispatch()), "")
}

func TestSlotIsHeldUntilCleanupSucceeds(t *testing.T) {
	s := New(1)
	enqueue(t, s, Job{"A1", "a", "r"}, Job{"A2", "a", "r"})
	s.Dispatch()

	steps := []struct {
		name   string
		event  func() error
		active string
	}{
		{"finish", func() error { return s.Finish("A1") }, "A1:cleaning"},
		{"failed cleanup", func() error { return s.Cleanup("A1", false) }, "A1:quarantined"},
		{"repeated failed cleanup", func() error { return s.Cleanup("A1", false) }, "A1:quarantined"},
	}
	for _, step := range steps {
		ok(t, step.event())
		expect(t, "active after "+step.name, activeIDs(s), step.active)
		expect(t, "dispatch after "+step.name, ids(s.Dispatch()), "")
	}

	ok(t, s.Cleanup("A1", true))
	expect(t, "dispatch after successful cleanup", ids(s.Dispatch()), "A2")
}

func TestEnqueueIsIdempotentForEveryJobState(t *testing.T) {
	s := New(1)
	done, cancelled, active, queued := Job{"done", "a", "r"}, Job{"cancelled", "a", "r"}, Job{"active", "a", "r"}, Job{"queued", "a", "r"}
	enqueue(t, s, done, cancelled)
	ok(t, s.Cancel("cancelled"))
	s.Dispatch()
	complete(t, s, "done")
	enqueue(t, s, active, queued)
	s.Dispatch()

	before := s.Snapshot()
	enqueue(t, s, done, cancelled, active, queued)
	if after := s.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Errorf("re-enqueue changed state:\n before %+v\n after  %+v", before, after)
	}
	expect(t, "waiting", ids(before.Waiting), "queued")
	expect(t, "active", activeIDs(s), "active:running")
}

func TestInvalidEventsErrorWithoutMutation(t *testing.T) {
	s := New(2)
	ok(t, s.SetOnline("z", false))
	enqueue(t, s,
		Job{"waiting", "a", "r"}, Job{"running", "b", "r"}, Job{"cleaning", "c", "r"},
		Job{"quarantined", "d", "r"}, Job{"closed", "e", "r"},
	)
	ok(t, s.Cancel("closed"))
	ok(t, s.SetSlots(3))
	ok(t, s.SetOnline("a", false))
	expect(t, "setup dispatch", ids(s.Dispatch()), "running cleaning quarantined")
	ok(t, s.Finish("cleaning"))
	ok(t, s.Finish("quarantined"))
	ok(t, s.Cleanup("quarantined", false))

	invalid := map[string]func() error{
		"enqueue empty id":            func() error { return s.Enqueue(Job{"", "a", "r"}) },
		"enqueue blank id":            func() error { return s.Enqueue(Job{" \t", "a", "r"}) },
		"enqueue empty owner":         func() error { return s.Enqueue(Job{"new", "", "r"}) },
		"enqueue blank owner":         func() error { return s.Enqueue(Job{"new", "\n", "r"}) },
		"enqueue empty repo":          func() error { return s.Enqueue(Job{"new", "a", ""}) },
		"enqueue blank repo":          func() error { return s.Enqueue(Job{"new", "a", "  "}) },
		"enqueue other owner same id": func() error { return s.Enqueue(Job{"waiting", "b", "r"}) },
		"enqueue other repo same id":  func() error { return s.Enqueue(Job{"closed", "e", "other"}) },
		"negative slots":              func() error { return s.SetSlots(-1) },
		"set online blank owner":      func() error { return s.SetOnline(" ", false) },
		"cancel unknown":              func() error { return s.Cancel("nope") },
		"cancel cleaning":             func() error { return s.Cancel("cleaning") },
		"cancel quarantined":          func() error { return s.Cancel("quarantined") },
		"cancel closed":               func() error { return s.Cancel("closed") },
		"finish unknown":              func() error { return s.Finish("nope") },
		"finish waiting":              func() error { return s.Finish("waiting") },
		"finish cleaning":             func() error { return s.Finish("cleaning") },
		"finish quarantined":          func() error { return s.Finish("quarantined") },
		"finish closed":               func() error { return s.Finish("closed") },
		"cleanup unknown":             func() error { return s.Cleanup("nope", true) },
		"cleanup waiting":             func() error { return s.Cleanup("waiting", true) },
		"cleanup running":             func() error { return s.Cleanup("running", true) },
		"failed cleanup of running":   func() error { return s.Cleanup("running", false) },
		"cleanup closed":              func() error { return s.Cleanup("closed", false) },
	}
	before := s.Snapshot()
	for name, event := range invalid {
		if err := event(); err == nil {
			t.Errorf("%s: no error", name)
		}
		if after := s.Snapshot(); !reflect.DeepEqual(before, after) {
			t.Errorf("%s mutated state:\n before %+v\n after  %+v", name, before, after)
		}
	}

	// The rejected enqueues must not have replaced or added a record.
	enqueue(t, s, Job{"waiting", "a", "r"}, Job{"closed", "e", "r"})
	ok(t, s.SetOnline("a", true))
	ok(t, s.SetSlots(5))
	expect(t, "dispatch after rejected events", ids(s.Dispatch()), "waiting")
}

func TestSnapshotIsOrderedDetachedAndEncodesEmptyLists(t *testing.T) {
	empty, err := json.Marshal(New(0).Snapshot())
	ok(t, err)
	expect(t, "empty snapshot", string(empty),
		`{"slots":0,"paused":false,"offline":[],"waiting":[],"active":[]}`)

	s := New(2)
	for _, owner := range []string{"zed", "amy", "kim"} {
		ok(t, s.SetOnline(owner, false))
	}
	ok(t, s.SetOnline("kim", true))
	s.SetPaused(true)
	enqueue(t, s, Job{"3", "c", "r"}, Job{"1", "a", "r"}, Job{"2", "a", "r"}, Job{"0", "b", "r"})
	s.SetPaused(false)
	s.Dispatch()
	ok(t, s.Finish("3"))
	s.SetPaused(true)

	const want = `{"slots":2,"paused":true,"offline":["amy","zed"],` +
		`"waiting":[{"id":"2","owner":"a","repo":"r"},{"id":"0","owner":"b","repo":"r"}],` +
		`"active":[{"id":"3","owner":"c","repo":"r","phase":"cleaning"},{"id":"1","owner":"a","repo":"r","phase":"running"}]}`
	snap := s.Snapshot()
	got, err := json.Marshal(snap)
	ok(t, err)
	expect(t, "snapshot", string(got), want)

	snap.Offline[0], snap.Waiting[0], snap.Active[0] = "mutated", Job{}, Active{}
	again, err := json.Marshal(s.Snapshot())
	ok(t, err)
	expect(t, "snapshot after mutating the previous one", string(again), want)
}

func replay(t *testing.T, seed int64) string {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	owners := []string{"a", "b", "c"}
	repos := []string{"x", "y"}
	jobFor := func(n int) Job {
		return Job{ID: fmt.Sprint("j", n), Owner: owners[n%3], Repo: repos[n%2]}
	}

	s := New(2)
	started := map[string]bool{}
	var transcript strings.Builder

	for step := 0; step < 2000; step++ {
		before := s.Snapshot()
		id := jobFor(rng.Intn(60)).ID
		freed := ""
		var event string
		var err error
		switch rng.Intn(10) {
		case 0, 1, 2:
			j := jobFor(rng.Intn(60))
			event, err = "enqueue "+j.ID, s.Enqueue(j)
		case 3:
			n := rng.Intn(5) - 1
			event, err = fmt.Sprint("slots ", n), s.SetSlots(n)
		case 4:
			paused := rng.Intn(3) == 0
			event = fmt.Sprint("paused ", paused)
			s.SetPaused(paused)
		case 5:
			owner, online := owners[rng.Intn(3)], rng.Intn(3) > 0
			event, err = fmt.Sprint("online ", owner, online), s.SetOnline(owner, online)
		case 6:
			event, err = "cancel "+id, s.Cancel(id)
		case 7:
			event, err = "finish "+id, s.Finish(id)
		case 8:
			event, err = "cleanup ok "+id, s.Cleanup(id, true)
			if err == nil {
				freed = id
			}
		case 9:
			event, err = "cleanup failed "+id, s.Cleanup(id, false)
		}

		after := s.Snapshot()
		if err != nil && !reflect.DeepEqual(before, after) {
			t.Fatalf("seed %d step %d: %s failed with %v but changed state", seed, step, event, err)
		}
		stillActive := map[string]bool{}
		for _, a := range after.Active {
			stillActive[a.ID] = true
		}
		for _, a := range before.Active {
			if !stillActive[a.ID] && a.ID != freed {
				t.Fatalf("seed %d step %d: %s freed active job %s", seed, step, event, a.ID)
			}
		}

		offline := map[string]bool{}
		for _, owner := range after.Offline {
			offline[owner] = true
		}
		eligible := map[string]bool{}
		for _, j := range after.Waiting {
			if !offline[j.Owner] {
				eligible[j.ID] = true
			}
		}

		dispatched := s.Dispatch()
		final := s.Snapshot()
		for _, j := range dispatched {
			if !eligible[j.ID] {
				t.Fatalf("seed %d step %d: started ineligible job %s", seed, step, j.ID)
			}
			if started[j.ID] {
				t.Fatalf("seed %d step %d: started %s twice", seed, step, j.ID)
			}
			started[j.ID] = true
		}
		if len(dispatched) > 0 && (final.Paused || len(final.Active) > final.Slots) {
			t.Fatalf("seed %d step %d: started %s with paused=%v, %d active, %d slots",
				seed, step, ids(dispatched), final.Paused, len(final.Active), final.Slots)
		}
		if !final.Paused && len(final.Active) < final.Slots && len(dispatched) < len(eligible) {
			t.Fatalf("seed %d step %d: left a slot idle with eligible jobs waiting", seed, step)
		}
		if len(final.Active) != len(after.Active)+len(dispatched) {
			t.Fatalf("seed %d step %d: dispatch changed active jobs it did not start", seed, step)
		}

		fmt.Fprintf(&transcript, "%s err=%v -> %s\n", event, err != nil, ids(dispatched))
	}
	fmt.Fprintf(&transcript, "%+v\n", s.Snapshot())
	return transcript.String()
}

func TestReplayHoldsInvariantsAndIsDeterministic(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		first := replay(t, seed)
		if second := replay(t, seed); first != second {
			t.Fatalf("seed %d: two replays of the same events diverged", seed)
		}
	}
}
