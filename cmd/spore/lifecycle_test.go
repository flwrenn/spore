package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const workerExample = "../../examples/worker.events"

func TestWorkerScenario(t *testing.T) {
	frames := simulateJSON(t, "-config", sample, "-lifecycle", workerExample)
	want := []string{
		"enqueue A1 alice web -> A1", "cleanup A1 ok -> B1", "cleanup B1 ok -> A2",
		"enqueue B2 bob tooling -> B2", "cleanup B2 ok -> A3",
	}
	if got := startHistory(frames); !slices.Equal(got, want) {
		t.Fatalf("unexpected reservations: %v", got)
	}
	last := frames[len(frames)-1].State
	if len(last.Active) != 0 || len(last.Waiting) != 0 {
		t.Fatalf("unfinished jobs: %+v", last)
	}
	var outcomes []string
	for _, job := range last.Completed {
		outcomes = append(outcomes, job.ID+" "+job.Outcome+" "+job.Diagnostics)
	}
	if !slices.Equal(outcomes, []string{
		"A1 failed ok", "B1 succeeded failed", "A2 boot_failed ok", "B2 cancelled ok", "A3 succeeded ok",
	}) {
		t.Fatalf("unexpected outcomes: %v", outcomes)
	}
}

func TestWorkerRestartAtEveryEventBoundary(t *testing.T) {
	checkRestartAtEveryEventBoundary(t, workerExample, "-lifecycle")
}

func checkRestartAtEveryEventBoundary(t *testing.T, path string, flags ...string) {
	t.Helper()
	args := append([]string{"-config", sample}, flags...)
	all := simulateJSON(t, append(args, path)...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	for i := 1; i < len(all); i++ {
		prev := all[i-1]
		saved := filepath.Join(t.TempDir(), "saved.spore")
		before := tempFile(t, strings.Join(lines[:prev.Line], "\n"))
		after := tempFile(t, strings.Repeat("\n", prev.Line)+strings.Join(lines[prev.Line:], "\n"))
		simulateJSON(t, append(args, "-save", saved, before)...)
		ids := []string{}
		for _, j := range prev.State.Active {
			ids = append(ids, j.ID)
		}
		inventory, err := json.Marshal(ids)
		if err != nil {
			t.Fatal(err)
		}
		got := simulateJSON(t, "-resume", saved, "-inventory", tempFile(t, string(inventory)), after)
		if !reflect.DeepEqual(got, all[i:]) {
			t.Fatalf("continuation diverged after line %d (%s)", prev.Line, prev.Event)
		}
	}
}

func TestTextReportsOnlyNewCompletionsAfterRestart(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "completed.spore")
	simulateJSON(t, "-config", sample, "-lifecycle", "-save", saved, workerExample)
	next := tempFile(t, "enqueue C1 carol web\nboot C1 ok\nfinish C1\nexport C1 ok\ncleanup C1 ok\npause\n")
	var out bytes.Buffer
	if err := run([]string{"simulate", "-resume", saved, "-inventory", tempFile(t, "[]"), next}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "completed=") != 1 || !strings.Contains(out.String(), "completed=C1 outcome=succeeded diagnostics=ok") {
		t.Fatalf("unexpected completion history:\n%s", out.String())
	}
}

func TestLifecycleRejectsOutOfOrderEvents(t *testing.T) {
	for _, invalid := range []string{"finish A1", "boot A1 maybe", "export A1 ok", "cleanup A1 ok"} {
		input := tempFile(t, "enqueue A1 alice web\n"+invalid+"\nboot A1 ok\n")
		var out bytes.Buffer
		err := run([]string{"simulate", "-config", sample, "-lifecycle", input}, &out, io.Discard)
		if err == nil || !strings.Contains(err.Error(), ":2:") || strings.Contains(out.String(), "boot A1 ok") {
			t.Fatalf("invalid event %q: %v, %s", invalid, err, out.String())
		}
	}
}

func TestWorkerResumeChecksInventoryAndPreservesSavedMode(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "booting.spore")
	simulateJSON(t, "-config", sample, "-lifecycle", "-save", saved, tempFile(t, "enqueue A1 alice web"))
	next := tempFile(t, "boot A1 ok")
	for _, args := range [][]string{
		{"-inventory", tempFile(t, "[]")},
		{"-inventory", tempFile(t, `["A1"]`), "-lifecycle=false"},
	} {
		var out bytes.Buffer
		options := append([]string{"simulate", "-resume", saved}, args...)
		err := run(append(options, next), &out, io.Discard)
		if err == nil || out.Len() != 0 {
			t.Fatalf("unexpected continuation for %v: %v, %q", args, err, out.String())
		}
	}
}
