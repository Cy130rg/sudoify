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

`sudoify` runs on Linux and on Macs with Apple silicon. It has not been tried anywhere else.

Windows would need another way to do all of it.

## Releasing (for maintainers)

Release builds never use a signing key stored in the repository, a worker, or CI. A person signs each release by hand with a hardware key.

1. A maintainer builds the archives, the Debian packages, and `SHA256SUMS` from the commit to be released, with the exact Go version in `go.mod`:

   ```sh
   go run ./scripts/release -version vX.Y.Z -out ./dist
   ```

2. A second independent build elsewhere from the same commit and Go version must produce the exact same `SHA256SUMS` bytes.
3. One maintainer signs `SHA256SUMS` by hand with a hardware key:

   ```sh
   ssh-keygen -Y sign -n sudoify-release -f KEY SHA256SUMS
   ```

4. The message of the tag `vX.Y.Z` holds the release notes, `SHA256SUMS`, `SHA256SUMS.sig`, and `sudoify-signers`. Push `main` first, then the tag in a push of its own.
5. [release.yml](.github/workflows/release.yml) then checks the signature, builds everything again, and publishes the release only if every file matches the signed list. Nobody uploads a file by hand.

### When a signing key is lost

1. The same day, remove the lost key from the GitHub account, both its push key and its sign-in, and from every other account that accepts it.
2. Sign the next releases with the other key and leave `sudoify-signers` as it is. People check with the file from their first download, and `release.yml` refuses a changed one. The lost key signs only with its PIN and a touch.
3. If somebody else may know the PIN too, publish nothing until the key is out of `sudoify-signers`. Take out that one line and change the check in `release.yml` by hand, in one commit. Sign that release with the other key, so that people can check it with the file they already have. Say in the README and in the release text which key no longer counts, from which day, and that everyone must replace their saved `sudoify-signers`: the old file still accepts the lost key.

A new key goes into `sudoify-signers` the same way: by hand, in a release signed by a key that was already in the file.
