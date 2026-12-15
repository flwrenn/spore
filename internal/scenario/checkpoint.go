package scenario

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteCheckpoint syncs a private file before publishing it with os.Link
// for a new checkpoint or os.Rename for a controller update.
func WriteCheckpoint(path string, data []byte, publish func(string, string) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*.spore")
	if err != nil {
		return fmt.Errorf("save checkpoint %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("save checkpoint %s: %w", path, err)
	}
	if err := publish(tmp.Name(), path); err != nil {
		return fmt.Errorf("publish checkpoint %s: %w", path, err)
	}
	return nil
}
