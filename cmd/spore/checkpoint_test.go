package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/flwrenn/spore/internal/config"
)

func TestCheckpointRoundTripAndNoClobber(t *testing.T) {
	initial, err := config.Load(sample)
	if err != nil {
		t.Fatal(err)
	}
	c := checkpoint{Initial: initial, Events: []string{"enqueue  A1\talice café", "pause"}}
	dir := t.TempDir()
	path := filepath.Join(dir, "run.spore")
	if err := c.save(path); err != nil {
		t.Fatal(err)
	}
	other := checkpoint{Initial: initial, Events: []string{"resume"}}
	if err := other.save(path); !errors.Is(err, os.ErrExist) {
		t.Fatalf("refusing overwrite: %v", err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("unexpected files after save: %v, %v", files, err)
	}
	got, err := loadCheckpoint(path)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("restored %+v, %v, want %+v", got, err, c)
	}
}

func TestCheckpointRejectsInvalidInputs(t *testing.T) {
	initial, err := config.Load(sample)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []checkpoint{
		{Events: []string{"pause"}},
		{Initial: initial},
		{Initial: initial, Events: []string{"pause", "   "}},
		{Initial: initial, Events: []string{"enqueue A1 alice \xff"}},
	} {
		path := filepath.Join(t.TempDir(), "invalid.spore")
		if err := c.save(path); err == nil {
			t.Fatalf("saved invalid checkpoint: %+v", c)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("invalid checkpoint published: %v", err)
		}
	}
}

func TestLoadCheckpointRejectsDamage(t *testing.T) {
	initial, err := config.Load(sample)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(checkpoint{Initial: initial, Events: []string{"pause"}})
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(data []byte) string { return fmt.Sprintf("spore-v1 %x\n%s", sha256.Sum256(data), data) }
	valid := wrap(body)
	if _, err := loadCheckpoint(tempFile(t, valid)); err != nil {
		t.Fatal(err)
	}
	for name, damaged := range map[string]string{
		"version":    "spore-v2" + valid[len("spore-v1"):],
		"header":     "spore-v1",
		"digest":     strings.Replace(valid, "pause", "resume", 1),
		"truncated":  valid[:len(valid)-1],
		"bad config": wrap([]byte(`{"initial":{},"events":["pause"]}`)),
		"malformed":  wrap([]byte("{")),
	} {
		if _, err := loadCheckpoint(tempFile(t, damaged)); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
