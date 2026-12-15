// Package scenario applies offline simulation events to the scheduler.
package scenario

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/flwrenn/spore/internal/config"
	"github.com/flwrenn/spore/internal/scheduler"
)

// Advance applies one event and dispatches any newly eligible jobs.
func Advance(s *scheduler.State, initial config.Config, event string) ([]scheduler.Job, error) {
	tokens := strings.Fields(event)
	if len(tokens) == 0 || !utf8.ValidString(event) {
		return nil, fmt.Errorf("expected a nonempty UTF-8 event")
	}
	if err := apply(s, initial, tokens); err != nil {
		return nil, err
	}
	return s.Dispatch(), nil
}

func apply(s *scheduler.State, initial config.Config, tokens []string) error {
	cmd, args := tokens[0], tokens[1:]
	switch {
	case cmd == "enqueue" && len(args) == 3:
		return s.Enqueue(scheduler.Job{ID: args[0], Owner: args[1], Repo: args[2]})
	case cmd == "capacity" && len(args) == 4:
		budget := &initial.Linux.Budget
		for i, target := range []*int{&initial.Linux.MaxJobs, &budget.VCPU, &budget.RAMGiB, &budget.WorkspaceGiB} {
			n, err := strconv.Atoi(args[i])
			if err != nil {
				return fmt.Errorf("capacity requires MAX_JOBS VCPU RAM_GIB WORKSPACE_GIB as whole numbers")
			}
			*target = n
		}
		if err := initial.Validate(); err != nil {
			return err
		}
		slots, _ := initial.Capacity()
		return s.SetSlots(slots)
	case (cmd == "online" || cmd == "offline") && len(args) == 1:
		return s.SetOnline(args[0], cmd == "online")
	case (cmd == "pause" || cmd == "resume") && len(args) == 0:
		s.SetPaused(cmd == "pause")
		return nil
	case cmd == "cancel" && len(args) == 1:
		return s.Cancel(args[0])
	case cmd == "fail" && len(args) == 1:
		return s.Fail(args[0])
	case cmd == "finish" && len(args) == 1:
		return s.Finish(args[0])
	case len(args) == 2 && (args[1] == "ok" || args[1] == "failed"):
		success := args[1] == "ok"
		switch cmd {
		case "boot":
			return s.Boot(args[0], success)
		case "export":
			return s.Export(args[0], success)
		case "cleanup":
			return s.Cleanup(args[0], success)
		}
	}
	return fmt.Errorf("invalid event %q (check its arguments)", strings.Join(tokens, " "))
}
