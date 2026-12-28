// Command release builds reproducible sudoify release archives, Debian packages, and SHA256SUMS.
//
// Purpose: compile ./cmd/sudoify for linux/amd64 and linux/arm64 with CGO
// disabled, -trimpath, -buildvcs=false, and link-time version injection; pack
// the binary, install.sh, README.md, LICENSE, NOTICE, THIRD_PARTY_LICENSES, and listed user docs in
// fixed order with fixed modes, zero timestamps, and zero owners into .tar.gz
// archives; write reproducible sudoify_amd64.deb and sudoify_arm64.deb ar
// packages (debian-binary, control.tar.gz with ./control only, and data.tar.gz
// with parent directories before their files) in pure Go from the same built
// binaries; and write SHA256SUMS atomically listing the archives and then the
// packages.
//
// Must never: embed, read, or use a signing key; follow symlinks when reading
// source files; write into the source directory; emit non-deterministic ar, tar,
// or gzip metadata; put maintainer scripts or install.sh in Debian packages;
// call dpkg-deb; or rely on the global flag.CommandLine.
//
// How to test: go test ./scripts/release builds from two differently named
// source copies, checks byte-for-byte reproducibility, archive headers, and
// Debian package layout and binary equality, verifies signatures with
// ssh-keygen, tests install.sh in a temporary HOME, and checks LICENSE, NOTICE,
// THIRD_PARTY_LICENSES, README structure (Install section first without
// hardcoded versions), absence of placeholders, relative doc links and heading
// anchors, the GUIDE line and table across README.md, docs/guide.md, and
// docs/for-your-ai.md, and docs/install.md sections.
package main
