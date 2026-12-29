package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type target struct {
	goos   string
	goarch string
}

type archiveEntry struct {
	name string
	mode int64
	data []byte
}

type sumRecord struct {
	sumHex string
	name   string
}

var (
	releaseTargets = []target{
		{goos: "linux", goarch: "amd64"},
		{goos: "linux", goarch: "arm64"},
		{goos: "darwin", goarch: "arm64"},
	}
	// docPages is the single list of user documentation pages shipped in each
	// release archive under mode 0644. Any missing or non-regular page stops
	// the build.
	docPages = []string{
		"docs/install.md",
		"docs/for-your-ai.md",
		"docs/guide.md",
	}
	versionPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
)

func main() {
	srcDir, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "release: get working directory: %v\n", err)
		os.Exit(1)
	}
	os.Exit(run(context.Background(), srcDir, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, srcDir string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("release", flag.ContinueOnError)
	fs.SetOutput(stderr)
	version := fs.String("version", "", "release version in vX.Y.Z format")
	outDir := fs.String("out", "", "output directory for archives, packages, and SHA256SUMS")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "release: unexpected arguments")
		return 2
	}
	if !validVersion(*version) {
		_, _ = fmt.Fprintf(stderr, "release: invalid version %q (expected vX.Y.Z)\n", *version)
		return 2
	}
	if *outDir == "" {
		_, _ = fmt.Fprintln(stderr, "release: -out is required")
		return 2
	}

	records, err := buildRelease(ctx, srcDir, *version, *outDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "release: %v\n", err)
		return 1
	}
	for _, r := range records {
		_, _ = fmt.Fprintf(stdout, "%s  %s\n", r.sumHex, r.name)
	}
	return 0
}

func validVersion(v string) bool {
	return versionPattern.MatchString(v)
}

func buildRelease(ctx context.Context, srcDir, version, outDir string) ([]sumRecord, error) {
	if !validVersion(version) {
		return nil, fmt.Errorf("invalid version %q (expected vX.Y.Z)", version)
	}
	if err := checkGoVersion(ctx, srcDir); err != nil {
		return nil, err
	}
	if err := ensureOutDir(outDir); err != nil {
		return nil, err
	}

	installScript, err := readRegularFile(srcDir, "scripts/release/install.sh")
	if err != nil {
		return nil, fmt.Errorf("read install.sh: %w", err)
	}
	readme, err := readRegularFile(srcDir, "README.md")
	if err != nil {
		return nil, fmt.Errorf("read README.md: %w", err)
	}
	license, err := readRegularFile(srcDir, "LICENSE")
	if err != nil {
		return nil, fmt.Errorf("read LICENSE: %w", err)
	}
	notice, err := readRegularFile(srcDir, "NOTICE")
	if err != nil {
		return nil, fmt.Errorf("read NOTICE: %w", err)
	}
	thirdPartyLicenses, err := readRegularFile(srcDir, "THIRD_PARTY_LICENSES")
	if err != nil {
		return nil, fmt.Errorf("read THIRD_PARTY_LICENSES: %w", err)
	}
	docEntries := make([]archiveEntry, 0, len(docPages))
	for _, page := range docPages {
		data, err := readRegularFile(srcDir, page)
		if err != nil {
			return nil, fmt.Errorf("read doc page %q: %w", page, err)
		}
		docEntries = append(docEntries, archiveEntry{
			name: page,
			mode: 0o644,
			data: data,
		})
	}

	tmpDir, err := makeTempDir()
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	archiveRecords := make([]sumRecord, 0, len(releaseTargets))
	debRecords := make([]sumRecord, 0, len(releaseTargets))
	for _, tgt := range releaseTargets {
		binName := "sudoify-" + tgt.goarch
		binPath := filepath.Join(tmpDir, binName)
		if err := buildBinary(ctx, srcDir, tgt, version, binPath); err != nil {
			return nil, err
		}
		binBytes, err := readRegularFile(tmpDir, binName)
		if err != nil {
			return nil, fmt.Errorf("read built binary %s: %w", binName, err)
		}

		entries := make([]archiveEntry, 0, 6+len(docEntries))
		entries = append(entries,
			archiveEntry{name: "sudoify", mode: 0o755, data: binBytes},
			archiveEntry{name: "install.sh", mode: 0o755, data: installScript},
			archiveEntry{name: "README.md", mode: 0o644, data: readme},
			archiveEntry{name: "LICENSE", mode: 0o644, data: license},
			archiveEntry{name: "NOTICE", mode: 0o644, data: notice},
			archiveEntry{name: "THIRD_PARTY_LICENSES", mode: 0o644, data: thirdPartyLicenses},
		)
		entries = append(entries, docEntries...)

		archiveName := fmt.Sprintf("sudoify-%s-%s-%s.tar.gz", version, tgt.goos, tgt.goarch)
		archivePath := filepath.Join(outDir, archiveName)
		sumHex, err := writeArchive(archivePath, entries)
		if err != nil {
			return nil, fmt.Errorf("write archive %s: %w", archiveName, err)
		}
		archiveRecords = append(archiveRecords, sumRecord{sumHex: sumHex, name: archiveName})

		if tgt.goos != "linux" {
			continue
		}

		debName := fmt.Sprintf("sudoify_%s.deb", tgt.goarch)
		debPath := filepath.Join(outDir, debName)
		debSum, err := writeDeb(debPath, debSpec{
			version:            version,
			arch:               tgt.goarch,
			binary:             binBytes,
			readme:             readme,
			license:            license,
			notice:             notice,
			thirdPartyLicenses: thirdPartyLicenses,
			docEntries:         docEntries,
		})
		if err != nil {
			return nil, fmt.Errorf("write package %s: %w", debName, err)
		}
		debRecords = append(debRecords, sumRecord{sumHex: debSum, name: debName})
	}

	records := make([]sumRecord, 0, len(archiveRecords)+len(debRecords))
	records = append(records, archiveRecords...)
	records = append(records, debRecords...)

	sumsPath := filepath.Join(outDir, "SHA256SUMS")
	err = writeAtomic(sumsPath, func(w io.Writer) error {
		for _, r := range records {
			if _, writeErr := fmt.Fprintf(w, "%s  %s\n", r.sumHex, r.name); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("write SHA256SUMS: %w", err)
	}
	return records, nil
}

func baseGoEnv() map[string]string {
	return map[string]string{
		"GOTOOLCHAIN":  "local",
		"GOENV":        "off",
		"GOWORK":       "off",
		"GOFLAGS":      "",
		"GOEXPERIMENT": "",
		"GOFIPS140":    "off",
		"GOAMD64":      "v1",
		"GOARM64":      "v8.0",
	}
}

func checkGoVersion(ctx context.Context, srcDir string) error {
	modBytes, err := readRegularFile(srcDir, "go.mod")
	if err != nil {
		return fmt.Errorf("read go.mod: %w", err)
	}
	wantVer, err := parseGoModVersion(modBytes)
	if err != nil {
		return fmt.Errorf("parse go.mod: %w", err)
	}

	cmd := exec.CommandContext(ctx, "go", "env", "GOVERSION")
	cmd.Dir = srcDir
	cmd.Env = replaceEnv(os.Environ(), baseGoEnv())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("query go version: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	gotVer := strings.TrimSpace(string(out))
	wantGoVer := "go" + wantVer
	if gotVer != wantGoVer {
		return fmt.Errorf("go version mismatch: go.mod requires %s, toolchain is %s", wantGoVer, gotVer)
	}
	return nil
}

func parseGoModVersion(data []byte) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := sc.Text()
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" {
			return fields[1], nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", errors.New("missing go version directive")
}

func ensureOutDir(outDir string) error {
	fi, err := os.Lstat(outDir)
	if errors.Is(err, os.ErrNotExist) {
		return mkdirPrivate(outDir)
	}
	if err != nil {
		return fmt.Errorf("stat output dir %q: %w", outDir, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("output path %q must not be a symlink", outDir)
	}
	if !fi.IsDir() {
		return fmt.Errorf("output path %q is not a directory", outDir)
	}
	return nil
}

func mkdirPrivate(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create dir %q: %w", dir, err)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("stat dir %q: %w", dir, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return fmt.Errorf("path %q is not a regular directory", dir)
	}
	return nil
}

func makeTempDir() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	dir := filepath.Join(os.TempDir(), "sudoify-release-"+hex.EncodeToString(buf[:]))
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", fmt.Errorf("mkdir %q: %w", dir, err)
	}
	return dir, nil
}

func openRegular(root, rel string) (*os.File, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return nil, fmt.Errorf("invalid relative path %q", rel)
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, fmt.Errorf("invalid relative path %q", rel)
		}
	}

	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open root %q: %w", root, err)
	}
	defer func() { _ = r.Close() }()

	prefix := ""
	for _, part := range parts {
		if prefix == "" {
			prefix = part
		} else {
			prefix = filepath.Join(prefix, part)
		}
		fi, err := r.Lstat(prefix)
		if err != nil {
			return nil, fmt.Errorf("stat %q: %w", prefix, err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%q must not be a symlink", prefix)
		}
	}

	f, err := r.Open(prefix)
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", prefix, err)
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat opened %q: %w", prefix, err)
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("%q is not a regular file", prefix)
	}
	return f, nil
}

func readRegularFile(root, rel string) ([]byte, error) {
	f, err := openRegular(root, rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

func writeAtomic(path string, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file in %q: %w", dir, err)
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := write(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync %q: %w", tmpPath, err)
	}
	if err := f.Chmod(0o644); err != nil {
		_ = f.Close()
		return fmt.Errorf("chmod %q: %w", tmpPath, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %q: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename %q to %q: %w", tmpPath, path, err)
	}
	cleanup = false
	return nil
}

func buildBinary(ctx context.Context, srcDir string, tgt target, version, outPath string) error {
	ldflags := "-s -w -buildid= -X main.version=" + version
	cmd := exec.CommandContext(ctx, "go", "build",
		"-trimpath",
		"-buildvcs=false",
		"-ldflags", ldflags,
		"-o", outPath,
		"./cmd/sudoify",
	)
	cmd.Dir = srcDir
	env := baseGoEnv()
	env["CGO_ENABLED"] = "0"
	env["GOOS"] = tgt.goos
	env["GOARCH"] = tgt.goarch
	cmd.Env = replaceEnv(os.Environ(), env)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build %s/%s: %w: %s", tgt.goos, tgt.goarch, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func replaceEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		if _, drop := overrides[key]; drop {
			continue
		}
		out = append(out, entry)
	}
	keys := make([]string, 0, len(overrides))
	for key := range overrides {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		out = append(out, key+"="+overrides[key])
	}
	return out
}

func writeArchive(path string, entries []archiveEntry) (string, error) {
	hasher := sha256.New()
	err := writeAtomic(path, func(w io.Writer) error {
		hasher.Reset()
		mw := io.MultiWriter(w, hasher)

		gw := gzip.NewWriter(mw)
		gw.Name = ""
		gw.Comment = ""
		gw.Extra = nil
		gw.ModTime = time.Time{}
		gw.OS = 255

		tw := tar.NewWriter(gw)
		epoch := time.Unix(0, 0).UTC()
		for _, e := range entries {
			hdr := &tar.Header{
				Typeflag: tar.TypeReg,
				Name:     e.name,
				Size:     int64(len(e.data)),
				Mode:     e.mode,
				ModTime:  epoch,
				Uid:      0,
				Gid:      0,
				Uname:    "",
				Gname:    "",
				Format:   tar.FormatUSTAR,
			}
			if err := tw.WriteHeader(hdr); err != nil {
				_ = tw.Close()
				_ = gw.Close()
				return fmt.Errorf("tar header %q: %w", e.name, err)
			}
			if _, err := tw.Write(e.data); err != nil {
				_ = tw.Close()
				_ = gw.Close()
				return fmt.Errorf("tar write %q: %w", e.name, err)
			}
		}
		if err := tw.Close(); err != nil {
			_ = gw.Close()
			return fmt.Errorf("close tar: %w", err)
		}
		if err := gw.Close(); err != nil {
			return fmt.Errorf("close gzip: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
