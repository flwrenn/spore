package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/flwrenn/spore/internal/config"
	"github.com/flwrenn/spore/internal/scheduler"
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
		fmt.Fprintln(errOut, "Usage: spore simulate [options] FILE.events")
		f.PrintDefaults()
	}
	file := f.String("config", "", "initial JSON capacity file (default capacity.example.json)")
	save := f.String("save", "", "write a new checkpoint after the final event")
	resume := f.String("resume", "", "replay an existing checkpoint before reading new events")
	inventory := f.String("inventory", "", "JSON array of occupied job IDs, required with -resume")
	asJSON := f.Bool("json", false, "emit one JSON snapshot per event")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 {
		return fmt.Errorf("provide one scenario file, e.g. spore simulate examples/pilot.events")
	}
	var missing string
	f.Visit(func(option *flag.Flag) {
		if option.Value.String() == "" {
			missing = option.Name
		}
	})
	if missing != "" {
		return fmt.Errorf("-%s requires a filename", missing)
	}
	history, err := initialHistory(*file, *resume, *inventory)
	if err != nil {
		return err
	}
	slots, _ := history.Initial.Capacity()
	s := scheduler.New(slots)
	if *resume != "" {
		for i, event := range history.Events {
			if _, err := advance(s, history.Initial, event); err != nil {
				return fmt.Errorf("%s: saved event %d: %w", *resume, i+1, err)
			}
		}
		if err := verifyInventory(*inventory, s.Snapshot().Active); err != nil {
			return err
		}
	}
	input, err := os.Open(f.Arg(0))
	if err != nil {
		return err
	}
	defer input.Close()
	enc := json.NewEncoder(out)
	scanner := bufio.NewScanner(input)
	events := 0
	for line := 1; scanner.Scan(); line++ {
		event := strings.TrimSpace(scanner.Text())
		if event == "" || strings.HasPrefix(event, "#") {
			continue
		}
		started, err := advance(s, history.Initial, event)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", input.Name(), line, err)
		}
		if *save != "" {
			history.Events = append(history.Events, event)
		}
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
	if *save != "" {
		return history.save(*save)
	}
	return nil
}

func initialHistory(file, resume, inventory string) (checkpoint, error) {
	if (resume == "") != (inventory == "") {
		return checkpoint{}, fmt.Errorf("provide -resume and -inventory together")
	}
	if resume != "" {
		if file != "" {
			return checkpoint{}, fmt.Errorf("-resume uses the saved capacity, omit -config")
		}
		return loadCheckpoint(resume)
	}
	if file == "" {
		file = "capacity.example.json"
	}
	cfg, err := config.Load(file)
	return checkpoint{Initial: cfg}, err
}

func verifyInventory(path string, active []scheduler.Active) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}
	var observed []string
	if err := json.Unmarshal(data, &observed); err != nil || observed == nil || !utf8.Valid(data) {
		return fmt.Errorf("inventory %s: expected a JSON array of job IDs", path)
	}
	expected := make([]string, len(active))
	for i, job := range active {
		expected[i] = job.ID
	}
	slices.Sort(expected)
	slices.Sort(observed)
	if !slices.Equal(expected, observed) {
		return fmt.Errorf("inventory %s: expected occupied IDs %q, found %q", path, expected, observed)
	}
	return nil
}

func advance(s *scheduler.State, initial config.Config, event string) ([]scheduler.Job, error) {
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
