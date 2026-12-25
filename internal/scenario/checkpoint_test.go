package scenario_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/flwrenn/spore/internal/scenario"
)

func TestCheckpointStagesBesideRelativeTarget(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	path := filepath.VolumeName(dir) + "state"
	err := scenario.WriteCheckpoint(path, []byte("pause"), func(tmp, target string) error {
		staged, err := os.Stat(filepath.Dir(tmp))
		if err != nil {
			return err
		}
		want, err := os.Stat(".")
		if err != nil {
			return err
		}
		if !os.SameFile(staged, want) {
			t.Fatalf("staged %q outside %q for %q", tmp, dir, target)
		}
		return os.Rename(tmp, target)
	})
	if err != nil {
		t.Fatal(err)
	}
}
