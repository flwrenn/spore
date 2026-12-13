package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/flwrenn/shared-runners/internal/config"
	"github.com/flwrenn/shared-runners/internal/scheduler"
)

type frame struct {
	Line    int                `json:"line"`
	Event   string             `json:"event"`
	Started []scheduler.Job    `json:"started"`
	State   scheduler.Snapshot `json:"state"`
}

func simulate(args []string, out, errOut io.Writer) error {
	f := flag.NewFlagSet("simulate", flag.ContinueOnError)
	f.SetOutput(errOut)
	f.Usage = func() {
		fmt.Fprintln(errOut, "Usage: runnerctl simulate [options] FILE.events")
		f.PrintDefaults()
	}
	file := f.String("config", "capacity.example.json", "initial JSON capacity file")
	asJSON := f.Bool("json", false, "emit one JSON snapshot per event")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 {
		return fmt.Errorf("provide one scenario file, e.g. runnerctl simulate examples/pilot.events")
	}
	cfg, err := config.Load(*file)
	if err != nil {
		return err
	}
	input, err := os.Open(f.Arg(0))
	if err != nil {
		return err
	}
	defer input.Close()
	slots, _ := cfg.Capacity()
	s := scheduler.New(slots)
	enc := json.NewEncoder(out)
	scanner := bufio.NewScanner(input)
	events := 0
	for line := 1; scanner.Scan(); line++ {
		event := strings.TrimSpace(scanner.Text())
		if event == "" || strings.HasPrefix(event, "#") {
			continue
		}
		if err := apply(s, cfg, strings.Fields(event)); err != nil {
			return fmt.Errorf("%s:%d: %w", input.Name(), line, err)
		}
		started := s.Dispatch()
		step := frame{Line: line, Event: event, Started: started, State: s.Snapshot()}
		if *asJSON {
			err = enc.Encode(step)
		} else {
			err = step.print(out)
		}
		if err != nil {
			return err
		}
		events++
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("%s: %w", input.Name(), err)
	}
	if events == 0 {
		return fmt.Errorf("%s: no events", input.Name())
	}
	return nil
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
	case cmd == "finish" && len(args) == 1:
		return s.Finish(args[0])
	case cmd == "cleanup" && len(args) == 2 && (args[1] == "ok" || args[1] == "failed"):
		return s.Cleanup(args[0], args[1] == "ok")
	default:
		return fmt.Errorf("invalid event %q (check its arguments)", strings.Join(tokens, " "))
	}
}

func (f frame) print(out io.Writer) error {
	var active []string
	for _, j := range f.State.Active {
		active = append(active, j.ID+"("+j.Phase+")")
	}
	var started []string
	for _, j := range f.Started {
		started = append(started, j.ID)
	}
	_, err := fmt.Fprintf(out, "%3d  %-27s held=%d/%d  waiting=%d  started=%v  active=%v\n", f.Line, f.Event, len(active), f.State.Slots, len(f.State.Waiting), started, active)
	return err
}
