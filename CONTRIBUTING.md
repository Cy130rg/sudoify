# Contributing

This repository is a copy of the one we work in, so if you open a pull request, it gets brought over by hand. This is a one-person project. I read everything, but I can't answer everything.

`sudoify` is small on purpose, and it uses only the Go standard library.

## Rules

- **Use only the standard library.** Keep `go.mod` free of `require` entries, with no `toolchain` line, no `vendor/`, and no `go.sum`.
- **Fail closed.** Every list has to pass through `check.List` before anything else happens to it.
- **Quote whatever is refused.** Format untrusted flags, arguments, and keys with `%q`, and never print them raw.
- **Don't name people, houses, or individual machines** in code, comments, tests, or docs.
- **Write doc comments everywhere.** Every package has a `doc.go` that says what the package is for, what it must never do, and how to test it. Every exported symbol has a doc comment.
- **Don't keep mutable state at package level.** Pass dependencies explicitly (for example, `deps` in `cmd/sudoify`, and `flag.NewFlagSet` instead of `flag.CommandLine`).
- **Wrap errors with `%w`.**
- **Don't leave placeholders behind.** That means no `TODO`, skipped tests, panics, fake results, or commented-out code.

## Patterns and where to find them

| Pattern | Example file |
| --- | --- |
| Package `doc.go` (what it's for, what it must never do, how to test it) | `internal/core/doc.go` |
| Shared domain types | `internal/core/core.go` |
| Interface + compile-time satisfaction check (`var _ Iface = (*Type)(nil)`) | `internal/term/term.go` |
| In-memory fake implementation for tests | `internal/term/fake/fake.go`, `internal/run/fake/fake.go` |
| Idempotent `sync.Once` restore callback | `internal/term/term.go` |
| Single-read strict key decoding | `internal/term/term.go` (`ParseKey`, `TTY.Key`) |
| Safe subprocess argument passing (never interpolated into a script) | `internal/term/term.go` (`TTY.Edit`) |
| Strict JSON parsing that rejects unknown keys | `internal/settings/settings.go` |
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

On Windows, all of it would have to be done another way.

## Releasing (for maintainers)

Release builds never use a signing key that is stored in the repository, a worker, or CI. A person signs each release by hand with a hardware key.

1. A maintainer builds the archives, the Debian packages, and `SHA256SUMS` from the commit to be released, using the exact Go version in `go.mod`:

   ```sh
   go run ./scripts/release -version vX.Y.Z -out ./dist
   ```

2. A second, independent build somewhere else, from the same commit and Go version, must produce exactly the same `SHA256SUMS`, byte for byte.
3. One maintainer signs `SHA256SUMS` by hand with a hardware key:

   ```sh
   ssh-keygen -Y sign -n sudoify-release -f KEY SHA256SUMS
   ```

4. Put the release notes, `SHA256SUMS`, `SHA256SUMS.sig`, and `sudoify-signers` in the message of the tag `vX.Y.Z`. Push `main` first, and then push the tag on its own.
5. [release.yml](.github/workflows/release.yml) then checks the signature and builds everything again. It publishes the release only if every file matches the signed list. Nobody uploads a file by hand.

### When a signing key is lost

1. On the same day, remove the lost key from the GitHub account, both its push key and its sign-in, and from every other account that accepts it.
2. Sign the next releases with the other key and leave `sudoify-signers` as it is. People check releases with the file from their first download, and `release.yml` refuses a changed one. Signing with the lost key still takes its PIN and a touch.
3. If somebody else may know the PIN too, publish nothing until the key is out of `sudoify-signers`. In one commit, take out that key's line and change the check in `release.yml` by hand. Sign that release with the other key, so that people can check it with the file they already have. In the README and in the release text, say which key no longer counts and from which day, and that everyone must replace their saved `sudoify-signers`, because the old file still accepts the lost key.

A new key goes into `sudoify-signers` the same way: it is added by hand, in a release signed by a key that was already in the file.
