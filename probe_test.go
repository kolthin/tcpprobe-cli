package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseTargetForms(t *testing.T) {
	cases := []struct {
		line string
		host string
		port string
	}{
		{"db.internal:5432", "db.internal", "5432"},
		{"cache.internal", "cache.internal", DefaultPort},
		{"tcp://api.internal:9000/health", "api.internal", "9000"},
		{"[::1]:80", "::1", "80"},
	}
	for _, tc := range cases {
		target, err := ParseTarget(tc.line)
		if err != nil {
			t.Fatalf("ParseTarget(%q): %v", tc.line, err)
		}
		if target.Host != tc.host || target.Port != tc.port {
			t.Fatalf("ParseTarget(%q) = %s:%s, want %s:%s", tc.line, target.Host, target.Port, tc.host, tc.port)
		}
	}
}

func TestParseTargetRejectsBadInput(t *testing.T) {
	for _, line := range []string{"", "   ", "host:not-a-port", "::1"} {
		if _, err := ParseTarget(line); err == nil {
			t.Fatalf("ParseTarget(%q) accepted invalid input", line)
		}
	}
}

func TestLoadTargetsSkipsComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "targets.txt")
	body := "# primary\n\ndb.internal:5432\ncache.internal\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	targets, err := LoadTargets(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("got %d targets, want 2", len(targets))
	}
	if targets[0].Address() != "db.internal:5432" {
		t.Fatalf("first target = %q", targets[0].Address())
	}
	if targets[1].Port != DefaultPort {
		t.Fatalf("second target port = %q", targets[1].Port)
	}
}

func TestLoadTargetsEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(path, []byte("# nothing here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTargets(path); err == nil {
		t.Fatal("expected an error for a file with no targets")
	}
}

func TestPercentileNearestRank(t *testing.T) {
	sorted := []float64{1, 2, 3, 4}
	if got := percentile(sorted, 50); got != 2 {
		t.Fatalf("median = %v, want 2", got)
	}
	if got := percentile(sorted, 95); got != 4 {
		t.Fatalf("p95 = %v, want 4", got)
	}
	if got := percentile(nil, 50); got != 0 {
		t.Fatalf("empty sample = %v, want 0", got)
	}
}

func startListener(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	return listener
}

func TestProbeTargetAgainstListener(t *testing.T) {
	listener := startListener(t)
	target, err := ParseTarget(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	result := ProbeTarget(target, Options{Workers: 1, Timeout: time.Second, Repeats: 3})
	if !result.OK || result.Failures != 0 {
		t.Fatalf("probe failed: %+v", result)
	}
	if result.Attempts != 3 {
		t.Fatalf("attempts = %d, want 3", result.Attempts)
	}
	if result.MinMS > result.MaxMS {
		t.Fatalf("min %v exceeds max %v", result.MinMS, result.MaxMS)
	}
}

func TestProbeAllKeepsOrder(t *testing.T) {
	listener := startListener(t)
	address := listener.Addr().String()
	targets := make([]Target, 0, 3)
	for i := 0; i < 3; i++ {
		target, err := ParseTarget(address)
		if err != nil {
			t.Fatal(err)
		}
		targets = append(targets, target)
	}
	results := ProbeAll(targets, Options{Workers: 2, Timeout: time.Second, Repeats: 1})
	if len(results) != len(targets) {
		t.Fatalf("got %d results, want %d", len(results), len(targets))
	}
	for _, result := range results {
		if result.Target != address || !result.OK {
			t.Fatalf("unexpected result %+v", result)
		}
	}
}

func TestWriteJSONShape(t *testing.T) {
	results := []Result{{Target: "db.internal:5432", OK: true, Attempts: 2, MinMS: 1.5, MedianMS: 1.5, P95MS: 1.5, MaxMS: 1.5}}
	var buffer bytes.Buffer
	if err := WriteJSON(&buffer, results); err != nil {
		t.Fatal(err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(buffer.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 1 || decoded[0]["target"] != "db.internal:5432" {
		t.Fatalf("unexpected payload %s", buffer.String())
	}
	if _, ok := decoded[0]["max_ms"]; !ok {
		t.Fatalf("missing max_ms in %s", buffer.String())
	}
}

func TestWriteTableHasHeader(t *testing.T) {
	var buffer bytes.Buffer
	WriteTable(&buffer, []Result{{Target: "db.internal:5432", OK: true, Attempts: 3}})
	text := buffer.String()
	if !strings.Contains(text, "TARGET") || !strings.Contains(text, "db.internal:5432") {
		t.Fatalf("unexpected table %q", text)
	}
}

func TestRunRejectsInvalidFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "targets.txt")
	if err := os.WriteFile(path, []byte("127.0.0.1:1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"--workers", "0", path}, &out, &errOut); err == nil {
		t.Fatal("expected an error for zero workers")
	}
	if err := run([]string{"--repeats", "0", path}, &out, &errOut); err == nil {
		t.Fatal("expected an error for zero repeats")
	}
	if err := run(nil, &out, &errOut); err == nil {
		t.Fatal("expected an error without a target file")
	}
}
