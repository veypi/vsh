# vsh capability benchmarks

This nested module exercises the public vsh embedding API without adding
benchmark dependencies or packages to the root module. It is an in-tree
development tool, not a released module.

The suite contains 116 leaf cases: 100 P0+P1 capability cases and 16
execution-stack comparisons. In addition to the 70 pure CPU cases, it covers
stdout/ANSI/interactive/server output, injected and loopback networking,
runtime/session concurrency, and host-backed/overlay/readwrite filesystem
matrices. Root public-API benchmarks and duplicate FS
cases have been migrated here; package benchmarks with private implementation
access or different workloads remain in place. Optional contrib cases are P2;
a formal baseline is still a release-time maintainer action.

## Run

```sh
cd bench
GOWORK=off go test ./...
GOWORK=off go vet ./...

# Standard go test entrypoint.
GOWORK=off go test -bench . -run '^$' -benchmem -count 5

# Machine-readable samples plus a human summary.
GOWORK=off go run ./cmd/vsh-bench -count 5 -out reports
GOWORK=off go run ./cmd/vsh-bench -group fs -count 5 -out reports
GOWORK=off go run ./cmd/vsh-bench -group stack -count 5 -out reports
GOWORK=off go run ./cmd/vsh-bench -case command/find_memory -count 5 -out reports

# Smoke run without waiting for the default one-second calibration per case.
GOWORK=off go run ./cmd/vsh-bench -count 1 -benchtime 10x -out reports

# Compare any two reports. Regressions are hints, not a failing exit status.
GOWORK=off go run ./cmd/vsh-bench compare reports/previous.json reports/latest.json
```

Each run writes timestamped `.json` and `.md` files and refreshes `latest.json`
and `latest.md`. `reports/` is ignored. JSON retains every sample; Markdown is a
summary.

The `stack` group runs four read-only pipelines (`find|wc`, recursive
`grep|wc`, `sort|uniq|wc`, and `cat|wc`) through Bash+physical commands,
vsh+physical commands, vsh+virtual commands, and vsh+mixed commands. Every
variant uses the same script and deterministic physical-directory fixture.
Physical commands are explicit benchmark-local adapters; vsh gains no host
command fallback. The mixed stack uses physical commands except for virtual
`wc`. JSON and Markdown include the same-run latency ratio to the Bash+physical
reference; this is separate from historical-report comparison.

A regression delta is emitted only when schema, case ID, workload version,
canonical workload parameters, Go/OS/CPU, NumCPU, GOMAXPROCS, and build settings
match. Different environments still show absolute values but no delta. A formal
`baseline.json` is created only by the maintainer during release from a clean
commit in the fixed reference environment.
