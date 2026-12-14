package config

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
)

type Config struct {
	SchemaVersion int         `json:"schema_version"`
	Linux         Linux       `json:"linux"`
	Diagnostics   Diagnostics `json:"diagnostics"`
}

type Linux struct {
	MaxJobs int       `json:"max_jobs"`
	Budget  Resources `json:"budget"`
	PerJob  Resources `json:"per_job"`
}

type Resources struct {
	VCPU         int `json:"vcpu"`
	RAMGiB       int `json:"ram_gib"`
	WorkspaceGiB int `json:"workspace_gib"`
}

type Diagnostics struct {
	RetentionDays int `json:"retention_days"`
	QuotaGiB      int `json:"quota_gib"`
}

func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer f.Close()

	var c Config
	dec := json.NewDecoder(f)
	if err := readField(dec, "capacity", reflect.ValueOf(&c).Elem()); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Config{}, fmt.Errorf("%s: trailing data after capacity object", path)
	}
	if err := c.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Each JSON tag in Config is required exactly once, including explicit zeros.
func readField(dec *json.Decoder, path string, dst reflect.Value) error {
	if dst.Kind() == reflect.Int {
		var value *int
		if err := dec.Decode(&value); err != nil || value == nil {
			return fmt.Errorf("%s must be an integer", path)
		}
		dst.SetInt(int64(*value))
		return nil
	}
	token, err := dec.Token()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if token != json.Delim('{') {
		return fmt.Errorf("%s must be an object", path)
	}

	fields := make(map[string]reflect.Value)
	for i := range dst.NumField() {
		fields[dst.Type().Field(i).Tag.Get("json")] = dst.Field(i)
	}
	seen := make(map[string]bool)
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		name := key.(string)
		field, ok := fields[name]
		if !ok {
			return fmt.Errorf("unknown field %q", path+"."+name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate field %s.%s", path, name)
		}
		seen[name] = true
		if err := readField(dec, path+"."+name, field); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for i := range dst.NumField() {
		name := dst.Type().Field(i).Tag.Get("json")
		if !seen[name] {
			return fmt.Errorf("missing field %s.%s", path, name)
		}
	}
	return nil
}

type resource struct {
	name           string
	budget, perJob int
}

func (l Linux) resources() []resource {
	return []resource{
		{"vcpu", l.Budget.VCPU, l.PerJob.VCPU},
		{"ram_gib", l.Budget.RAMGiB, l.PerJob.RAMGiB},
		{"workspace_gib", l.Budget.WorkspaceGiB, l.PerJob.WorkspaceGiB},
	}
}

func (c Config) Validate() error {
	if c.SchemaVersion != 1 {
		return fmt.Errorf("unsupported schema_version %d, expected 1", c.SchemaVersion)
	}
	if c.Linux.MaxJobs < 0 {
		return fmt.Errorf("linux.max_jobs must be nonnegative")
	}
	for _, r := range c.Linux.resources() {
		if r.budget < 0 {
			return fmt.Errorf("linux.budget.%s must be nonnegative", r.name)
		}
		if r.perJob <= 0 {
			return fmt.Errorf("linux.per_job.%s must be positive", r.name)
		}
	}
	if c.Diagnostics.RetentionDays < 1 || c.Diagnostics.RetentionDays > 7 {
		return fmt.Errorf("diagnostics.retention_days must be between 1 and 7")
	}
	if c.Diagnostics.QuotaGiB <= 0 {
		return fmt.Errorf("diagnostics.quota_gib must be positive")
	}
	return nil
}

// Capacity returns the slot count and all tied limits for a validated config.
func (c Config) Capacity() (slots int, limiting []string) {
	slots, limiting = c.Linux.MaxJobs, []string{"max_jobs"}
	for _, r := range c.Linux.resources() {
		limit := r.budget / r.perJob
		if limit < slots {
			slots, limiting = limit, nil
		}
		if limit == slots {
			limiting = append(limiting, r.name)
		}
	}
	return slots, limiting
}
