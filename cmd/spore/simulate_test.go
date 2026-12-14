package main

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func playback(t *testing.T, path string) []frame {
	t.Helper()
	var out bytes.Buffer
	if err := run([]string{"simulate", "-config", sample, "-json", path}, &out, io.Discard); err != nil {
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

func checkTrace(t *testing.T, path string, want []string) {
	t.Helper()
	frames := playback(t, path)
	var starts []string
	for _, f := range frames {
		for _, j := range f.Started {
			starts = append(starts, f.Event+" -> "+j.ID)
		}
	}
	if !slices.Equal(starts, want) {
		t.Fatalf("unexpected start history: %v", starts)
	}
	last := frames[len(frames)-1].State
	if len(last.Active) != 0 || len(last.Waiting) != 0 {
		t.Fatalf("unfinished: %+v", last)
	}
	if !reflect.DeepEqual(frames, playback(t, path)) {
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
