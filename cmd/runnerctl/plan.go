package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/flwrenn/shared-runners/internal/config"
)

type preview struct {
	Current  *int     `json:"current_slots,omitempty"`
	Slots    int      `json:"slots"`
	Limiting []string `json:"limiting"`
	Reserved int      `json:"reserved"`
	CanStart int      `json:"can_start"`
	Drain    bool     `json:"drain_required"`
	Action   string   `json:"action"`
}

func plan(args []string, out, errOut io.Writer) error {
	f := flag.NewFlagSet("plan", flag.ContinueOnError)
	f.SetOutput(errOut)
	path := f.String("config", "capacity.example.json", "proposed JSON capacity file")
	current := f.String("current", "", "currently applied capacity file to compare")
	reserved := f.Int("reserved", 0, "slots still held, including startup, cleanup and quarantine")
	asJSON := f.Bool("json", false, "print machine-readable JSON")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q (use -config FILE)", f.Arg(0))
	}
	if *reserved < 0 {
		return fmt.Errorf("-reserved must be nonnegative")
	}
	proposed, err := config.Load(*path)
	if err != nil {
		return fmt.Errorf("proposed configuration: %w", err)
	}
	slots, limiting := proposed.Capacity()
	p := preview{Slots: slots, Limiting: limiting, Reserved: *reserved, CanStart: max(0, slots-*reserved)}
	if *current != "" {
		old, err := config.Load(*current)
		if err != nil {
			return fmt.Errorf("current configuration: %w", err)
		}
		n, _ := old.Capacity()
		p.Current = &n
		p.Drain = old.Linux.PerJob != proposed.Linux.PerJob
	}
	switch {
	case p.Drain:
		p.Action = "Worker size changed. Drain all slots and validate one worker before resuming."
		p.CanStart = 0
	case slots == 0:
		p.Action = "Pause new jobs. Let existing jobs finish."
	case *reserved > slots:
		p.Action = "Over the new limit. Let existing jobs finish and verify cleanup."
	case *reserved == slots:
		p.Action = "At capacity. Wait for a slot to be released."
	default:
		p.Action = "Within the configured budget. Verify live host resources before starting jobs."
	}
	if *asJSON {
		return json.NewEncoder(out).Encode(p)
	}
	prev := ""
	if p.Current != nil {
		prev = fmt.Sprintf(" (current %d)", *p.Current)
	}
	_, err = fmt.Fprintf(out, "Linux slots: %d%s\nLimited by: %s\nReserved: %d   Can start: %d\n%s\n", slots, prev, strings.Join(limiting, ", "), *reserved, p.CanStart, p.Action)
	return err
}
