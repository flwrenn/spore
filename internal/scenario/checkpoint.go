package scenario

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// WriteCheckpoint syncs a private file before publishing it with os.Link
// for a new checkpoint or os.Rename for a controller update. It then syncs the
// directory so that the published name survives a power cut. If that last sync
// fails, the new file is already in place. Windows cannot sync a directory.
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
	var dir *os.File
	if runtime.GOOS != "windows" {
		if dir, err = os.Open(filepath.Dir(path)); err != nil {
			return fmt.Errorf("save checkpoint %s: %w", path, err)
		}
		defer dir.Close()
	}
	if err := publish(tmp.Name(), path); err != nil {
		return fmt.Errorf("publish checkpoint %s: %w", path, err)
	}
	if dir != nil {
		if err := dir.Sync(); err != nil {
			return fmt.Errorf("sync the directory of published checkpoint %s: %w", path, err)
		}
	}
	return nil
}
