package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/flwrenn/shared-runners/internal/config"
)

const sample = "../../capacity.example.json"

func tempFile(t *testing.T, data string) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(filename, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestPlan(t *testing.T) {
	c, err := config.Load(sample)
	if err != nil {
		t.Fatal(err)
	}
	c.Linux.PerJob.VCPU = 1
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	resized := tempFile(t, string(b))
	for _, tc := range []struct {
		proposed                string
		reserved, slots, starts int
		drain                   bool
	}{
		{"../../examples/two-slots.json", 1, 2, 1, false},
		{sample, 2, 1, 0, false},
		{resized, 0, 1, 0, true},
	} {
		var out bytes.Buffer
		err := run([]string{"plan", "-current", sample, "-config", tc.proposed, "-reserved", fmt.Sprint(tc.reserved), "-json"}, &out, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		var p preview
		if err := json.Unmarshal(out.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if p.Current == nil || *p.Current != 1 || p.Slots != tc.slots || p.Reserved != tc.reserved || p.CanStart != tc.starts || p.Drain != tc.drain || len(p.Limiting) == 0 {
			t.Errorf("%+v => %s", tc, out.String())
		}
	}
}

func TestInvalidInputDoesNotPrintPlan(t *testing.T) {
	for _, args := range [][]string{
		{"plan", "-config", tempFile(t, "{}")},
		{"plan", "-config", sample, "-reserved", "-1"},
		{"plan", "-config", sample, "-current", tempFile(t, "null")},
		{"plan", "oops"},
	} {
		var out bytes.Buffer
		if err := run(args, &out, io.Discard); err == nil || out.Len() > 0 {
			t.Errorf("accepted %q: %v / %s", args, err, out.String())
		}
	}
}
