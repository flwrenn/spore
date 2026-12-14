package controller

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"

	"github.com/flwrenn/spore/internal/hosts"
	"github.com/flwrenn/spore/internal/scenario"
)

func (h history) encode() ([]byte, error) {
	payload, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "spore-controller-v1 %x\n%s", sha256.Sum256(payload), payload), nil
}

func (h *history) save(host hosts.Host, path string, publish func(string, string) error) error {
	return host.CheckHistory(h.Revision, func(next hosts.Revision) error {
		h.Revision = next
		data, err := h.encode()
		if err != nil {
			return err
		}
		return scenario.WriteCheckpoint(path, data, publish)
	})
}

func load(path string) (history, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return history{}, err
	}
	_, payload, _ := bytes.Cut(data, []byte("\n"))
	var h history
	if err := json.Unmarshal(payload, &h); err != nil {
		return history{}, fmt.Errorf("%s: invalid controller file: %w", path, err)
	}
	expected, err := h.encode()
	if err != nil || !bytes.Equal(data, expected) {
		return history{}, fmt.Errorf("%s: controller checksum or encoding mismatch", path)
	}
	return h, nil
}
