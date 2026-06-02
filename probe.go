// Package main implements tcpprobe, a small TCP connect latency probe.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

// DefaultPort is used when a target line carries no explicit port.
const DefaultPort = "443"

// Target is one host and port parsed from the target list.
type Target struct {
	Host string
	Port string
	Raw  string
}

// Address returns the dialable host:port form.
func (t Target) Address() string {
	return net.JoinHostPort(t.Host, t.Port)
}

// Options controls the worker pool and each dial attempt.
type Options struct {
	Workers int
	Timeout time.Duration
	Repeats int
}

// Result aggregates every attempt made against a single target.
type Result struct {
	Target   string  `json:"target"`
	OK       bool    `json:"ok"`
	Attempts int     `json:"attempts"`
	Failures int     `json:"failures"`
	MinMS    float64 `json:"min_ms"`
	MedianMS float64 `json:"median_ms"`
	P95MS    float64 `json:"p95_ms"`
	MaxMS    float64 `json:"max_ms"`
	Error    string  `json:"error,omitempty"`
}

// ParseTarget normalises one target line. Bare hosts fall back to DefaultPort,
// and a tcp:// prefix or trailing path is ignored.
func ParseTarget(line string) (Target, error) {
	raw := strings.TrimSpace(line)
	if raw == "" {
		return Target{}, fmt.Errorf("empty target")
	}
	value := strings.TrimPrefix(raw, "tcp://")
	if index := strings.IndexByte(value, '/'); index >= 0 {
		value = value[:index]
	}
	host, port, err := net.SplitHostPort(value)
	if err != nil {
		if strings.Count(value, ":") > 1 {
			return Target{}, fmt.Errorf("%q: wrap IPv6 hosts as [addr]:port", raw)
		}
		host, port = value, DefaultPort
	}
	if host == "" {
		return Target{}, fmt.Errorf("%q: missing host", raw)
	}
	if _, err := net.LookupPort("tcp", port); err != nil {
		return Target{}, fmt.Errorf("%q: unknown port %q", raw, port)
	}
	return Target{Host: host, Port: port, Raw: raw}, nil
}

// LoadTargets reads one target per line from path, or from stdin when path is
// "-". Blank lines and lines starting with "#" are skipped.
func LoadTargets(path string) ([]Target, error) {
	var reader io.Reader
	if path == "-" {
		reader = os.Stdin
	} else {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		reader = file
	}
	var targets []Target
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		target, err := ParseTarget(line)
		if err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("no targets found in %s", path)
	}
	return targets, nil
}

// ProbeTarget dials one target opts.Repeats times and summarises the samples.
func ProbeTarget(target Target, opts Options) Result {
	result := Result{Target: target.Address()}
	durations := make([]float64, 0, opts.Repeats)
	dialer := net.Dialer{Timeout: opts.Timeout}
	for attempt := 0; attempt < opts.Repeats; attempt++ {
		start := time.Now()
		conn, err := dialer.Dial("tcp", target.Address())
		elapsed := time.Since(start)
		result.Attempts++
		if err != nil {
			result.Failures++
			if result.Error == "" {
				result.Error = err.Error()
			}
			continue
		}
		conn.Close()
		durations = append(durations, float64(elapsed.Microseconds())/1000)
	}
	if len(durations) == 0 {
		return result
	}
	sort.Float64s(durations)
	result.OK = true
	result.MinMS = durations[0]
	result.MaxMS = durations[len(durations)-1]
	result.MedianMS = percentile(durations, 50)
	result.P95MS = percentile(durations, 95)
	return result
}

// percentile returns the nearest-rank percentile of an ascending sample.
func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(sorted) {
		rank = len(sorted) - 1
	}
	return sorted[rank]
}

// ProbeAll fans the targets out across opts.Workers goroutines and returns
// results in the same order as the input.
func ProbeAll(targets []Target, opts Options) []Result {
	workers := opts.Workers
	if workers < 1 {
		workers = 1
	}
	if workers > len(targets) {
		workers = len(targets)
	}
	results := make([]Result, len(targets))
	jobs := make(chan int)
	var group sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				results[index] = ProbeTarget(targets[index], opts)
			}
		}()
	}
	for index := range targets {
		jobs <- index
	}
	close(jobs)
	group.Wait()
	return results
}

// WriteTable renders results as an aligned plain-text table.
func WriteTable(w io.Writer, results []Result) {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "TARGET\tOK\tN\tMIN\tMEDIAN\tP95\tMAX")
	for _, result := range results {
		status := "fail"
		if result.OK {
			status = "ok"
		}
		fmt.Fprintf(table, "%s\t%s\t%d\t%.2f\t%.2f\t%.2f\t%.2f\n",
			result.Target, status, result.Attempts,
			result.MinMS, result.MedianMS, result.P95MS, result.MaxMS)
	}
	table.Flush()
}

// WriteJSON renders results as indented JSON.
func WriteJSON(w io.Writer, results []Result) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(results)
}
