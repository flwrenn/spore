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

func simulateJSON(t *testing.T, args ...string) []frame {
	t.Helper()
	var out bytes.Buffer
	if err := run(append([]string{"simulate", "-json"}, args...), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var frames []frame
	dec := json.NewDecoder(&out)
	for {
		var step frame
		if err := dec.Decode(&step); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, step)
	}
	return frames
}

func TestRecoveryRequiresExplicitFiles(t *testing.T) {
	for _, args := range [][]string{
		{"-save", ""}, {"-resume", ""}, {"-resume", "saved.spore"},
		{"-inventory", "host.json"}, {"-config", sample, "-resume", "saved.spore", "-inventory", "host.json"},
	} {
		var out bytes.Buffer
		err := run(append(append([]string{"simulate"}, args...), "../../examples/pilot.events"), &out, io.Discard)
		if err == nil || out.Len() != 0 {
			t.Errorf("unexpected simulation for %q: %v, %q", args, err, out.String())
		}
	}
}

func TestRestartDuringQuarantine(t *testing.T) {
	dir := t.TempDir()
	saved := filepath.Join(dir, "paused.spore")
	simulateJSON(t, "-config", sample, "-save", saved, "../../examples/restart-before.events")
	end := filepath.Join(dir, "finished.spore")
	frames := simulateJSON(t, "-resume", saved, "-inventory", "../../examples/restart-inventory.json", "-save", end, "../../examples/restart-after.events")
	if len(frames) != 7 || !frames[0].State.Paused || len(frames[0].State.Active) != 1 || frames[0].State.Active[0].Phase != "quarantined" {
		t.Fatalf("lost pause or quarantine, or repeated old events: %+v", frames)
	}
	starts := startHistory(frames)
	if !slices.Equal(starts, []string{"resume -> B1", "cleanup B1 ok -> A2"}) {
		t.Fatalf("unexpected resumed starts: %v", starts)
	}
	again := simulateJSON(t, "-resume", end, "-inventory", tempFile(t, "[]"), tempFile(t, "enqueue A1 alice web"))
	if len(again) != 1 || len(again[0].Started)+len(again[0].State.Active)+len(again[0].State.Waiting) != 0 {
		t.Fatalf("finished job ran again after a second restart: %+v", again)
	}
}

func TestRecoveryRefusesUnverifiedInventory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.spore")
	simulateJSON(t, "-config", sample, "-save", path, "../../examples/restart-before.events")
	for _, inventory := range []string{"[]", "null", "[", `["other"]`, `["A1","A1"]`, `["A1","extra"]`} {
		var out bytes.Buffer
		save := filepath.Join(t.TempDir(), "invalid.spore")
		err := run([]string{"simulate", "-resume", path, "-inventory", tempFile(t, inventory), "-save", save, "../../examples/restart-after.events"}, &out, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "inventory") || out.Len() != 0 {
			t.Errorf("inventory %q: err %v, output %q", inventory, err, out.String())
		}
		if _, err := os.Stat(save); !os.IsNotExist(err) {
			t.Fatal("created a checkpoint despite failed recovery")
		}
	}
}

func TestPilotTrace(t *testing.T) {
	checkTrace(t, "../../examples/pilot.events", []string{
		"enqueue A1 alice web -> A1", "cleanup A1 ok -> B1", "capacity 2 4 8 48 -> A2", "resume -> B2",
	})
}

func TestOfflineTrace(t *testing.T) {
	checkTrace(t, "../../examples/offline.events", []string{
		"resume -> B1", "cleanup B1 ok -> A1", "cleanup A1 ok -> A3", "cleanup A3 ok -> A2",
	})
}

func TestReconnectTrace(t *testing.T) {
	const path = "../../examples/reconnect.events"
	checkTrace(t, path, []string{
		"enqueue A1 alice web -> A1", "enqueue A2 alice web -> A2",
		"cleanup A1 ok -> B1", "cleanup A2 ok -> B2",
		"cleanup B1 ok -> A3", "cleanup B2 ok -> B3",
		"cleanup A3 ok -> A4", "cleanup B3 ok -> B4",
		"cleanup A4 ok -> A5", "cleanup B4 ok -> B5",
	})
	checkRestartAtEveryEventBoundary(t, path)
}

func startHistory(frames []frame) []string {
	var starts []string
	for _, f := range frames {
		for _, j := range f.Started {
			starts = append(starts, f.Event+" -> "+j.ID)
		}
	}
	return starts
}

func checkTrace(t *testing.T, path string, want []string) {
	t.Helper()
	frames := simulateJSON(t, "-config", sample, path)
	if starts := startHistory(frames); !slices.Equal(starts, want) {
		t.Fatalf("unexpected start history: %v", starts)
	}
	last := frames[len(frames)-1].State
	if len(last.Active) != 0 || len(last.Waiting) != 0 {
		t.Fatalf("unfinished: %+v", last)
	}
	if !reflect.DeepEqual(frames, simulateJSON(t, "-config", sample, path)) {
		t.Fatal("replay changed the trace")
	}
}

func TestInvalidScenario(t *testing.T) {
	for _, bad := range []string{"cleanup A1 ok", "capacity 2 4 -1 9", "capacity 3 2 1", "pause now", "unknown", "enqueue A1 bob other"} {
		var out bytes.Buffer
		input := tempFile(t, "# line one\nenqueue A1 a repo\n"+bad+"\nfinish A1\n")
		err := run([]string{"simulate", "-config", sample, input}, &out, io.Discard)
		if err == nil || !strings.Contains(err.Error(), ":3:") || strings.Contains(out.String(), "finish A1") {
			t.Errorf("%q: %v %s", bad, err, out.String())
		}
	}
}
