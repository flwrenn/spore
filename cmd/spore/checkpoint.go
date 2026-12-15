package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/flwrenn/spore/internal/config"
	"github.com/flwrenn/spore/internal/scenario"
)

type checkpoint struct {
	Initial   config.Config `json:"initial"`
	Events    []string      `json:"events"`
	Lifecycle bool          `json:"lifecycle,omitempty"`
}

func (c checkpoint) encode() ([]byte, error) {
	if err := c.Initial.Validate(); err != nil {
		return nil, err
	}
	if len(c.Events) == 0 {
		return nil, fmt.Errorf("no events")
	}
	for i, event := range c.Events {
		if !utf8.ValidString(event) || strings.TrimSpace(event) == "" || strings.Contains(event, "\n") {
			return nil, fmt.Errorf("event %d must be one nonempty UTF-8 line", i+1)
		}
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "spore-v1 %x\n%s", sha256.Sum256(payload), payload), nil
}

func (c checkpoint) save(path string) error {
	data, err := c.encode()
	if err != nil {
		return fmt.Errorf("save checkpoint %s: %w", path, err)
	}
	return scenario.WriteCheckpoint(path, data, os.Link)
}

func loadCheckpoint(path string) (checkpoint, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return checkpoint{}, err
	}
	header, payload, ok := bytes.Cut(data, []byte("\n"))
	if !ok || !bytes.HasPrefix(header, []byte("spore-v1 ")) {
		return checkpoint{}, fmt.Errorf("%s: invalid or unsupported checkpoint header", path)
	}
	var c checkpoint
	if err := json.Unmarshal(payload, &c); err != nil {
		return checkpoint{}, fmt.Errorf("%s: invalid checkpoint: %w", path, err)
	}
	expected, err := c.encode()
	if err != nil {
		return checkpoint{}, fmt.Errorf("%s: invalid checkpoint: %w", path, err)
	}
	if !bytes.Equal(data, expected) {
		return checkpoint{}, fmt.Errorf("%s: checkpoint checksum or encoding mismatch", path)
	}
	return c, nil
}
