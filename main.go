// Command tcpprobe measures TCP connect latency across a list of targets.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "tcpprobe: %v\n", err)
		os.Exit(1)
	}
}

// run parses the command line, probes every target and renders the results.
func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tcpprobe", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workers := fs.Int("workers", 8, "concurrent probes in flight")
	timeout := fs.Duration("timeout", 2*time.Second, "per-dial timeout")
	repeats := fs.Int("repeats", 3, "dial attempts per target")
	asJSON := fs.Bool("json", false, "print results as JSON")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: tcpprobe [flags] targets.txt")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("expected exactly one target file")
	}
	if *workers < 1 {
		return fmt.Errorf("--workers must be at least 1")
	}
	if *repeats < 1 {
		return fmt.Errorf("--repeats must be at least 1")
	}
	if *timeout <= 0 {
		return fmt.Errorf("--timeout must be positive")
	}
	targets, err := LoadTargets(fs.Arg(0))
	if err != nil {
		return err
	}
	results := ProbeAll(targets, Options{Workers: *workers, Timeout: *timeout, Repeats: *repeats})
	if *asJSON {
		return WriteJSON(stdout, results)
	}
	WriteTable(stdout, results)
	return nil
}
