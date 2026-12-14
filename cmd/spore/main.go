package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

const usage = `spore | offline CI capacity and scheduling
Usage:
  spore plan [-config FILE] [-current FILE] [-reserved N] [-json]
  spore simulate [-config FILE] [-lifecycle] [-save FILE] [-json] FILE.events
  spore simulate -resume FILE -inventory FILE [-save FILE] [-json] FILE.events

Run a command with -help for its options. No network or infrastructure changes.
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "spore:", err)
		os.Exit(1)
	}
}

func run(args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, err := io.WriteString(out, usage)
		return err
	case "plan":
		return plan(args[1:], out, errOut)
	case "simulate":
		return simulate(args[1:], out, errOut)
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}
