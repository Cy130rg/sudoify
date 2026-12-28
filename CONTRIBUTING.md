# Contributing

This repository is a copy of the one we work in, so a pull request is brought over by hand. This is a one-person project: I read everything, but I can't answer everything.

`sudoify` is intentionally small and uses the Go standard library only.

## Rules

- **Standard library only.** Keep `go.mod` free of `require` entries, with no `toolchain` line, no `vendor/`, and no `go.sum`.
- **Fail closed.** Every list passes through `check.List` before anything else happens to it.
- **What is refused is quoted.** Format untrusted flags, arguments, and keys with `%q`, never raw.
- **No names of people, houses, or single machines** in code, comments, tests, or docs.
- **Doc comments everywhere.** Every package has a `doc.go` stating its purpose, what it must never do, and how to test it. Every exported symbol has a doc comment.
- **No mutable package-level state.** Pass dependencies explicitly (for example, `deps` in `cmd/sudoify`, `flag.NewFlagSet` instead of `flag.CommandLine`).
- **Wrap errors with `%w`.**
- **No placeholder markers.** Do not leave `TODO`, skipped tests, panics, fake results, or commented-out code.

## Patterns and where to find them

| Pattern | Example file |
| --- | --- |
| Package `doc.go` (purpose, never-dos, how to test) | `internal/core/doc.go` |
| Shared domain types | `internal/core/core.go` |
| Interface + compile-time satisfaction check (`var _ Iface = (*Type)(nil)`) | `internal/term/term.go` |
| In-memory fake implementation for tests | `internal/term/fake/fake.go`, `internal/run/fake/fake.go` |
| Idempotent `sync.Once` restore callback | `internal/term/term.go` |
| Single-read strict key decoding | `internal/term/term.go` (`ParseKey`, `TTY.Key`) |
| Safe subprocess argument passing (never interpolated into a script) | `internal/term/term.go` (`TTY.Edit`) |
| Strict JSON parsing rejecting unknown keys | `internal/settings/settings.go` |
| Clean child environment allowlist (pure function) | `internal/settings/settings.go` (`WindowEnv`) |
| Ordered CLI flags with `flag.NewFlagSet` and `%q`-quoted errors | `cmd/sudoify/main.go` (`parseArgs`) |
| Dependency-injected `run` entry point tested end-to-end | `cmd/sudoify/main.go`, `cmd/sudoify/main_test.go` |

## Checks

Run these before you send a change:

```sh
go build -o /dev/null ./...
go vet ./...
test -z "$(gofmt -l .)"
go test -race -count=1 ./...
for t in linux/amd64 linux/arm64 darwin/arm64; do
  CGO_ENABLED=0 GOOS="${t%/*}" GOARCH="${t#*/}" go build -o /dev/null ./... || exit 1
done
```

## Porting it to another system

`sudoify` runs on Linux. It has not been tried anywhere else.

On a Mac it may be a small job. You can give an AI a request like:

> Port `sudoify` to macOS. `stty` flags and the default `bash` version differ from Linux, so check `internal/term` and `internal/run` first and keep all tests passing without running `sudo` or `ssh`.

Windows would need another way to do all of it.
