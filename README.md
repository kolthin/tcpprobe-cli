# tcpprobe-cli

tcpprobe dials every host:port in a target list from a bounded worker pool and
reports connect latency as nearest-rank min, median, p95 and max. It is a
measurement tool: a failed dial is recorded per target, not fatal.

```
go run . targets.txt --workers 16 --timeout 2s --repeats 3
```

Target files accept `host:port`, bare hosts (port 443), comments and blank lines.

Source: https://github.com/kolthin/tcpprobe-cli
