package scheduler

import (
	"reflect"
	"slices"
	"testing"
)

func TestLifecycleReservesThroughDiagnosticsAndCleanupRetries(t *testing.T) {
	s := NewLifecycle(1)
	job := Job{"A1", "alice", "web"}
	enqueue(t, s, job, Job{"A2", "alice", "web"})
	expect(t, "grant", ids(s.Dispatch()), "A1")
	enqueue(t, s, Job{"B1", "bob", "api"})
	check := func(phase, outcome, diagnostics string) {
		t.Helper()
		enqueue(t, s, job)
		expect(t, "dispatch during "+phase, ids(s.Dispatch()), "")
		snap := s.Snapshot()
		want := Active{Job: job, Phase: phase, Outcome: outcome, Diagnostics: diagnostics}
		if !slices.Equal(snap.Active, []Active{want}) || len(snap.Completed) != 0 {
			t.Fatalf("want only %+v active, got %+v", want, snap)
		}
	}
	check("booting", "", "")
	ok(t, s.Boot("A1", true))
	check("running", "", "")
	ok(t, s.Finish("A1"))
	check("exporting", "succeeded", "")
	ok(t, s.Export("A1", false))
	check("cleaning", "succeeded", "failed")
	for range 2 {
		ok(t, s.Cleanup("A1", false))
		check("quarantined", "succeeded", "failed")
	}
	ok(t, s.Cleanup("A1", true))
	enqueue(t, s, job)
	expect(t, "next owner", ids(s.Dispatch()), "B1")
	want := []Result{{Job: job, Outcome: "succeeded", Diagnostics: "failed"}}
	got := s.Snapshot().Completed
	if !slices.Equal(got, want) {
		t.Fatalf("completed %+v, want %+v", got, want)
	}
	got[0].Outcome = "changed"
	if !slices.Equal(s.Snapshot().Completed, want) {
		t.Fatal("snapshot exposed mutable job results")
	}
}

func TestLifecycleCancellationAndFailureResultsInCompletionOrder(t *testing.T) {
	s := NewLifecycle(4)
	a, b := Job{"A", "owner", "web"}, Job{"B", "owner", "web"}
	c, d := Job{"C", "owner", "web"}, Job{"D", "owner", "web"}
	w := Job{"W", "owner", "web"}
	enqueue(t, s, a, b, c, d, w)
	expect(t, "grants", ids(s.Dispatch()), "A B C D")
	s.SetPaused(true)
	ok(t, s.SetSlots(0))
	ok(t, s.Cancel("W"))
	ok(t, s.Cancel("A"))
	ok(t, s.Boot("B", true))
	ok(t, s.Cancel("B"))
	ok(t, s.Boot("C", false))
	ok(t, s.Boot("D", true))
	ok(t, s.Fail("D"))
	expect(t, "held during pause", activeIDs(s), "A:exporting B:exporting C:exporting D:exporting")
	for _, id := range []string{"C", "D", "B", "A"} {
		ok(t, s.Export(id, true))
		ok(t, s.Cleanup(id, true))
	}
	enqueue(t, s, w)
	want := []Result{
		{w, "cancelled", "skipped"},
		{c, "boot_failed", "ok"},
		{d, "failed", "ok"},
		{b, "cancelled", "ok"},
		{a, "cancelled", "ok"},
	}
	snap := s.Snapshot()
	if !slices.Equal(snap.Completed, want) || len(snap.Active)+len(snap.Waiting) != 0 {
		t.Fatalf("unexpected final state %+v", snap)
	}
}

func TestLifecycleRejectsInvalidEventsWithoutMutation(t *testing.T) {
	reject := func(s *State, f func() error) {
		t.Helper()
		before := s.Snapshot()
		if err := f(); err == nil || !reflect.DeepEqual(before, s.Snapshot()) {
			t.Fatalf("invalid event returned %v, before %+v, after %+v", err, before, s.Snapshot())
		}
	}
	s := New(1)
	job := Job{"A", "alice", "web"}
	enqueue(t, s, job)
	s.Dispatch()
	reject(s, func() error { return s.Boot("A", true) })
	reject(s, func() error { return s.Fail("A") })
	reject(s, func() error { return s.Export("A", true) })

	s = NewLifecycle(1)
	enqueue(t, s, job)
	s.Dispatch()
	reject(s, func() error { return s.Boot("unknown", true) })
	reject(s, func() error { return s.Finish("A") })
	reject(s, func() error { return s.Fail("A") })
	reject(s, func() error { return s.Cleanup("A", true) })
	ok(t, s.Boot("A", true))
	reject(s, func() error { return s.Boot("A", false) })
	reject(s, func() error { return s.Export("A", true) })
	ok(t, s.Fail("A"))
	reject(s, func() error { return s.Cancel("A") })
	reject(s, func() error { return s.Cleanup("A", true) })
	ok(t, s.Export("A", false))
	reject(s, func() error { return s.Export("A", true) })
	ok(t, s.Cleanup("A", true))
	reject(s, func() error { return s.Cleanup("A", true) })
}
