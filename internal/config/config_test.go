package config_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flwrenn/shared-runners/internal/config"
)

const example = "../../capacity.example.json"

func TestCapacity(t *testing.T) {
	c, err := config.Load(example)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int, limits ...string) {
		t.Helper()
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		slots, got := c.Capacity()
		if slots != want || !slices.Equal(got, limits) {
			t.Fatalf("Capacity() = %d, %v; want %d, %v", slots, got, want, limits)
		}
	}
	check(1, "max_jobs")
	c.Linux.MaxJobs = 2
	check(2, "max_jobs", "vcpu", "ram_gib", "workspace_gib")
	c.Linux.Budget.RAMGiB = 4
	check(1, "ram_gib")
	c.Linux.Budget.WorkspaceGiB = 0
	check(0, "workspace_gib")
	c.Linux.Budget = config.Resources{VCPU: 3, RAMGiB: 7, WorkspaceGiB: 47}
	check(1, "vcpu", "ram_gib", "workspace_gib")
	c.Linux.MaxJobs = 0
	check(0, "max_jobs")
	c.Linux.Budget = config.Resources{}
	check(0, "max_jobs", "vcpu", "ram_gib", "workspace_gib")
}

func TestLoad(t *testing.T) {
	src, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, src); err != nil {
		t.Fatal(err)
	}
	data := compact.String()
	for _, tt := range []struct {
		name, from, to, field string
	}{
		{"pause", `"max_jobs":1`, `"max_jobs":0`, ""},
		{"no budget", `"vcpu":4`, `"vcpu":0`, ""},
		{"unsupported version", `"schema_version":1`, `"schema_version":2`, "schema_version"},
		{"missing budget", `"ram_gib":8,`, "", "linux.budget.ram_gib"},
		{"missing ceiling", `"max_jobs":1,`, "", "linux.max_jobs"},
		{"unknown key", `"vcpu"`, `"cpu"`, "linux.budget.cpu"},
		{"case mismatch", `"max_jobs"`, `"MAX_JOBS"`, "linux.MAX_JOBS"},
		{"duplicate object", `"diagnostics":`, `"linux":{},"diagnostics":`, "linux"},
		{"duplicate budget", `"vcpu":4`, `"vcpu":4, "vcpu":2`, "linux.budget.vcpu"},
		{"negative ceiling", `"max_jobs":1`, `"max_jobs":-1`, "linux.max_jobs"},
		{"negative budget", `"ram_gib":8`, `"ram_gib":-1`, "linux.budget.ram_gib"},
		{"fraction", `"vcpu":4`, `"vcpu":1.5`, "linux.budget.vcpu"},
		{"overflow", `"max_jobs":1`, `"max_jobs":999999999999999999999`, "linux.max_jobs"},
		{"string", `"max_jobs":1`, `"max_jobs":"1"`, "linux.max_jobs"},
		{"null", `"max_jobs":1`, `"max_jobs":null`, "linux.max_jobs"},
		{"null object", `"budget":{"vcpu":4,"ram_gib":8,"workspace_gib":48}`, `"budget":null`, "linux.budget"},
		{"zero CPU cost", `"vcpu":2`, `"vcpu":0`, "linux.per_job.vcpu"},
		{"zero RAM cost", `"ram_gib":4`, `"ram_gib":0`, "linux.per_job.ram_gib"},
		{"zero workspace cost", `"workspace_gib":24`, `"workspace_gib":0`, "linux.per_job.workspace_gib"},
		{"zero retention", `"retention_days":7`, `"retention_days":0`, "diagnostics.retention_days"},
		{"excess retention", `"retention_days":7`, `"retention_days":8`, "diagnostics.retention_days"},
		{"zero quota", `"quota_gib":2`, `"quota_gib":0`, "diagnostics.quota_gib"},
		{"missing value", `"quota_gib":2`, `"quota_gib":`, "diagnostics.quota_gib"},
		{"truncated object", `"quota_gib":2}}`, `"quota_gib":2`, "diagnostics"},
		{"trailing comma", `"quota_gib":2}}`, `"quota_gib":2,}}`, "diagnostics"},
		{"trailing data", `"quota_gib":2}}`, `"quota_gib":2}}{}`, "trailing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "capacity.json")
			changed := strings.Replace(data, tt.from, tt.to, 1)
			if changed == data {
				t.Fatalf("example missing %q", tt.from)
			}
			if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
				t.Fatal(err)
			}
			c, err := config.Load(path)
			if tt.field == "" {
				if err != nil {
					t.Fatal(err)
				}
				if slots, _ := c.Capacity(); slots != 0 {
					t.Fatalf("expected a pause, got %d slots", slots)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("want an error naming %q, got %v", tt.field, err)
			}
			if c != (config.Config{}) {
				t.Fatal("invalid input returned a partial config")
			}
		})
	}
}
