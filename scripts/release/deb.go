package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	arMagic          = "!<arch>\n"
	arMaxSize        = 9999999999
	debBinaryVersion = "2.0\n"
	debMaintainer    = "Cy130rg"
	debSection       = "utils"
	debPriority      = "optional"
	debHomepage      = "https://github.com/Cy130rg/sudoify"
	debDescription   = "your AI's list of commands, each with its reason, for you to run"
	debPackageName   = "sudoify"
	debFileMode      = 0o100644
	debDirPerm       = 0o755
	debRegPerm       = 0o644
	debExecPerm      = 0o755
)

type debTarEntry struct {
	name  string
	mode  int64
	isDir bool
	data  []byte
}

type debSpec struct {
	version            string
	arch               string
	binary             []byte
	readme             []byte
	license            []byte
	notice             []byte
	thirdPartyLicenses []byte
	docEntries         []archiveEntry
}

type arMember struct {
	name string
	data []byte
}

func validArName(name string) bool {
	if len(name) == 0 || len(name) > 16 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c <= ' ' || c >= 0x7f || c == '/' {
			return false
		}
	}
	return true
}

func validDebArch(arch string) bool {
	if len(arch) == 0 {
		return false
	}
	for i := 0; i < len(arch); i++ {
		c := arch[i]
		if c <= ' ' || c >= 0x7f || c == '/' {
			return false
		}
	}
	return true
}

func writeAr(w io.Writer, members []arMember) error {
	if _, err := io.WriteString(w, arMagic); err != nil {
		return fmt.Errorf("write ar magic: %w", err)
	}
	for _, m := range members {
		if !validArName(m.name) {
			return fmt.Errorf("invalid ar member name %q", m.name)
		}
		if int64(len(m.data)) > arMaxSize {
			return fmt.Errorf("ar member %q size %d exceeds 10-digit limit", m.name, len(m.data))
		}
		hdr := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n", m.name, 0, 0, 0, debFileMode, len(m.data))
		if _, err := io.WriteString(w, hdr); err != nil {
			return fmt.Errorf("write ar header %q: %w", m.name, err)
		}
		if _, err := w.Write(m.data); err != nil {
			return fmt.Errorf("write ar member %q: %w", m.name, err)
		}
		if len(m.data)%2 == 1 {
			if _, err := w.Write([]byte{'\n'}); err != nil {
				return fmt.Errorf("write ar padding for %q: %w", m.name, err)
			}
		}
	}
	return nil
}

func buildDebTarGz(entries []debTarEntry) ([]byte, error) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	gw.Name = ""
	gw.Comment = ""
	gw.Extra = nil
	gw.ModTime = time.Time{}
	gw.OS = 255

	tw := tar.NewWriter(gw)
	epoch := time.Unix(0, 0).UTC()
	for _, e := range entries {
		hdr := &tar.Header{
			Name:    e.name,
			Mode:    e.mode,
			ModTime: epoch,
			Uid:     0,
			Gid:     0,
			Uname:   "root",
			Gname:   "root",
			Format:  tar.FormatUSTAR,
		}
		if e.isDir {
			hdr.Typeflag = tar.TypeDir
			hdr.Size = 0
		} else {
			hdr.Typeflag = tar.TypeReg
			hdr.Size = int64(len(e.data))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return nil, fmt.Errorf("tar header %q: %w", e.name, err)
		}
		if !e.isDir {
			if _, err := tw.Write(e.data); err != nil {
				_ = tw.Close()
				_ = gw.Close()
				return nil, fmt.Errorf("tar write %q: %w", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		_ = gw.Close()
		return nil, fmt.Errorf("close tar: %w", err)
	}
	if err := gw.Close(); err != nil {
		return nil, fmt.Errorf("close gzip: %w", err)
	}
	return buf.Bytes(), nil
}

func addParentDirs(files []debTarEntry) []debTarEntry {
	seen := map[string]bool{
		"./": true,
	}
	out := make([]debTarEntry, 0, len(files)+8)
	out = append(out, debTarEntry{
		name:  "./",
		mode:  debDirPerm,
		isDir: true,
	})
	for _, f := range files {
		rel := strings.TrimPrefix(f.name, "./")
		parts := strings.Split(rel, "/")
		dir := "."
		for i := 0; i < len(parts)-1; i++ {
			dir += "/" + parts[i]
			dirEntry := dir + "/"
			if !seen[dirEntry] {
				seen[dirEntry] = true
				out = append(out, debTarEntry{
					name:  dirEntry,
					mode:  debDirPerm,
					isDir: true,
				})
			}
		}
		out = append(out, f)
	}
	return out
}

func debDataEntries(spec debSpec) []debTarEntry {
	files := make([]debTarEntry, 0, 5+len(spec.docEntries))
	files = append(files,
		debTarEntry{name: "./usr/bin/sudoify", mode: debExecPerm, data: spec.binary},
		debTarEntry{name: "./usr/share/sudoify/README.md", mode: debRegPerm, data: spec.readme},
	)
	for _, d := range spec.docEntries {
		files = append(files, debTarEntry{
			name: "./usr/share/sudoify/" + d.name,
			mode: debRegPerm,
			data: d.data,
		})
	}
	files = append(files,
		debTarEntry{name: "./usr/share/doc/sudoify/copyright", mode: debRegPerm, data: spec.license},
		debTarEntry{name: "./usr/share/doc/sudoify/NOTICE", mode: debRegPerm, data: spec.notice},
		debTarEntry{name: "./usr/share/doc/sudoify/THIRD_PARTY_LICENSES", mode: debRegPerm, data: spec.thirdPartyLicenses},
	)
	return addParentDirs(files)
}

func installedSizeKiB(entries []debTarEntry) int64 {
	var total int64
	for _, e := range entries {
		if e.isDir {
			total++
			continue
		}
		total += (int64(len(e.data)) + 1023) / 1024
	}
	return total
}

func debControlFile(version, arch string, installedSize int64) []byte {
	ver := strings.TrimPrefix(version, "v")
	var b strings.Builder
	fmt.Fprintf(&b, "Package: %s\n", debPackageName)
	fmt.Fprintf(&b, "Version: %s\n", ver)
	fmt.Fprintf(&b, "Architecture: %s\n", arch)
	fmt.Fprintf(&b, "Maintainer: %s\n", debMaintainer)
	fmt.Fprintf(&b, "Installed-Size: %d\n", installedSize)
	fmt.Fprintf(&b, "Section: %s\n", debSection)
	fmt.Fprintf(&b, "Priority: %s\n", debPriority)
	fmt.Fprintf(&b, "Homepage: %s\n", debHomepage)
	fmt.Fprintf(&b, "Description: %s\n", debDescription)
	return []byte(b.String())
}

func writeDeb(path string, spec debSpec) (string, error) {
	if !validVersion(spec.version) {
		return "", fmt.Errorf("invalid version %q (expected vX.Y.Z)", spec.version)
	}
	if !validDebArch(spec.arch) {
		return "", fmt.Errorf("invalid architecture %q", spec.arch)
	}
	if len(spec.binary) == 0 {
		return "", errors.New("empty binary for debian package")
	}

	dataEntries := debDataEntries(spec)
	controlBytes := debControlFile(spec.version, spec.arch, installedSizeKiB(dataEntries))
	controlTar, err := buildDebTarGz([]debTarEntry{
		{name: "./control", mode: debRegPerm, data: controlBytes},
	})
	if err != nil {
		return "", fmt.Errorf("build control.tar.gz: %w", err)
	}
	dataTar, err := buildDebTarGz(dataEntries)
	if err != nil {
		return "", fmt.Errorf("build data.tar.gz: %w", err)
	}

	members := []arMember{
		{name: "debian-binary", data: []byte(debBinaryVersion)},
		{name: "control.tar.gz", data: controlTar},
		{name: "data.tar.gz", data: dataTar},
	}

	hasher := sha256.New()
	err = writeAtomic(path, func(w io.Writer) error {
		hasher.Reset()
		mw := io.MultiWriter(w, hasher)
		return writeAr(mw, members)
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
