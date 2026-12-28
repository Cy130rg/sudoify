package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func readArMembers(t *testing.T, raw []byte) []arMember {
	t.Helper()
	const wantArMagic = "!<arch>\n"
	if !bytes.HasPrefix(raw, []byte(wantArMagic)) {
		t.Fatalf("ar file missing magic header %q", wantArMagic)
	}
	pos := len(wantArMagic)
	var members []arMember
	for pos < len(raw) {
		if pos+60 > len(raw) {
			t.Fatalf("truncated ar header at offset %d (total %d)", pos, len(raw))
		}
		hdr := raw[pos : pos+60]
		pos += 60

		if string(hdr[58:60]) != "`\n" {
			t.Fatalf("ar header trailer = %q, want \"`\\n\"", string(hdr[58:60]))
		}
		name := strings.TrimRight(string(hdr[0:16]), " ")
		mtime := strings.TrimRight(string(hdr[16:28]), " ")
		uid := strings.TrimRight(string(hdr[28:34]), " ")
		gid := strings.TrimRight(string(hdr[34:40]), " ")
		mode := strings.TrimRight(string(hdr[40:48]), " ")
		sizeStr := strings.TrimRight(string(hdr[48:58]), " ")

		if mtime != "0" {
			t.Fatalf("ar member %q mtime = %q, want \"0\"", name, mtime)
		}
		if uid != "0" || gid != "0" {
			t.Fatalf("ar member %q owner = (%q,%q), want (\"0\",\"0\")", name, uid, gid)
		}
		if mode != "100644" {
			t.Fatalf("ar member %q mode = %q, want \"100644\"", name, mode)
		}
		size, err := strconv.Atoi(sizeStr)
		if err != nil || size < 0 {
			t.Fatalf("ar member %q invalid size %q: %v", name, sizeStr, err)
		}
		if pos+size > len(raw) {
			t.Fatalf("ar member %q truncated body: need %d bytes at offset %d (total %d)", name, size, pos, len(raw))
		}
		data := append([]byte(nil), raw[pos:pos+size]...)
		pos += size
		if size%2 == 1 {
			if pos >= len(raw) {
				t.Fatalf("ar member %q missing odd-length padding byte", name)
			}
			if raw[pos] != '\n' {
				t.Fatalf("ar member %q padding byte = %q, want '\\n'", name, raw[pos])
			}
			pos++
		}
		members = append(members, arMember{name: name, data: data})
	}
	if pos != len(raw) {
		t.Fatalf("ar trailing bytes: pos=%d total=%d", pos, len(raw))
	}
	return members
}

func readDebTarEntries(t *testing.T, raw []byte, label string) []debTarEntry {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%s: gzip.NewReader: %v", label, err)
	}
	defer func() { _ = gr.Close() }()
	gzHdr := gr.Header
	if gzHdr.Name != "" || gzHdr.Comment != "" || len(gzHdr.Extra) != 0 || !gzHdr.ModTime.IsZero() || gzHdr.OS != 255 {
		t.Fatalf("%s: unexpected gzip header: %+v", label, gzHdr)
	}

	tr := tar.NewReader(gr)
	var entries []debTarEntry
	epoch := time.Unix(0, 0).UTC()
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("%s: tar Next: %v", label, err)
		}
		if !hdr.ModTime.Equal(epoch) {
			t.Fatalf("%s: entry %q ModTime = %v, want %v", label, hdr.Name, hdr.ModTime, epoch)
		}
		if hdr.Uid != 0 || hdr.Gid != 0 || hdr.Uname != "root" || hdr.Gname != "root" {
			t.Fatalf("%s: entry %q owner = (%d,%d,%q,%q), want (0,0,\"root\",\"root\")", label, hdr.Name, hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname)
		}
		if hdr.Format != tar.FormatUSTAR {
			t.Fatalf("%s: entry %q format = %v, want USTAR", label, hdr.Name, hdr.Format)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			entries = append(entries, debTarEntry{
				name:  hdr.Name,
				mode:  hdr.Mode,
				isDir: true,
			})
		case tar.TypeReg:
			data, err := io.ReadAll(tr)
			if err != nil {
				t.Fatalf("%s: tar ReadAll(%q): %v", label, hdr.Name, err)
			}
			entries = append(entries, debTarEntry{
				name: hdr.Name,
				mode: hdr.Mode,
				data: data,
			})
		default:
			t.Fatalf("%s: entry %q unexpected typeflag %d", label, hdr.Name, hdr.Typeflag)
		}
	}
	return entries
}

func parseControlFields(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	text := string(raw)
	if !strings.HasSuffix(text, "\n") {
		t.Fatalf("control file must end with newline: %q", text)
	}
	fields := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		key, val, ok := strings.Cut(line, ": ")
		if !ok {
			t.Fatalf("control line missing \": \" separator: %q", line)
		}
		if _, dup := fields[key]; dup {
			t.Fatalf("duplicate control field %q", key)
		}
		fields[key] = val
	}
	return fields
}

func TestDebPackages(t *testing.T) {
	const version = "v1.2.3"
	root := repoRoot(t)
	tmp := t.TempDir()
	outDir := filepath.Join(tmp, "dist")

	if _, err := buildRelease(context.Background(), root, version, outDir); err != nil {
		t.Fatalf("buildRelease: %v", err)
	}

	readmeBytes, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatalf("ReadFile README.md: %v", err)
	}
	licenseBytes, err := os.ReadFile(filepath.Join(root, "LICENSE"))
	if err != nil {
		t.Fatalf("ReadFile LICENSE: %v", err)
	}
	noticeBytes, err := os.ReadFile(filepath.Join(root, "NOTICE"))
	if err != nil {
		t.Fatalf("ReadFile NOTICE: %v", err)
	}
	thirdPartyBytes, err := os.ReadFile(filepath.Join(root, "THIRD_PARTY_LICENSES"))
	if err != nil {
		t.Fatalf("ReadFile THIRD_PARTY_LICENSES: %v", err)
	}
	docBytes := make(map[string][]byte, len(docPages))
	for _, page := range docPages {
		data, err := os.ReadFile(filepath.Join(root, page))
		if err != nil {
			t.Fatalf("ReadFile %s: %v", page, err)
		}
		docBytes[page] = data
	}

	bins := make(map[string][]byte, 2)
	for _, arch := range []string{"amd64", "arm64"} {
		archivePath := filepath.Join(outDir, fmt.Sprintf("sudoify-%s-linux-%s.tar.gz", version, arch))
		archEntries, _, _ := readArchiveEntries(t, archivePath)
		var archiveBin []byte
		for _, e := range archEntries {
			if e.name == "sudoify" {
				archiveBin = e.data
				break
			}
		}
		if len(archiveBin) == 0 {
			t.Fatalf("%s missing sudoify binary", archivePath)
		}

		debPath := filepath.Join(outDir, fmt.Sprintf("sudoify_%s.deb", arch))
		rawDeb, err := os.ReadFile(debPath)
		if err != nil {
			t.Fatalf("ReadFile(%q): %v", debPath, err)
		}

		members := readArMembers(t, rawDeb)
		wantMembers := []string{"debian-binary", "control.tar.gz", "data.tar.gz"}
		if len(members) != len(wantMembers) {
			t.Fatalf("%s: ar member count = %d, want %d", debPath, len(members), len(wantMembers))
		}
		for i, wantName := range wantMembers {
			if members[i].name != wantName {
				t.Fatalf("%s: ar member %d = %q, want %q", debPath, i, members[i].name, wantName)
			}
		}
		if string(members[0].data) != "2.0\n" {
			t.Fatalf("%s: debian-binary = %q, want %q", debPath, string(members[0].data), "2.0\n")
		}

		// Verify control.tar.gz holds only ./control with exact fields and no Depends.
		controlEntries := readDebTarEntries(t, members[1].data, debPath+":control.tar.gz")
		if len(controlEntries) != 1 {
			t.Fatalf("%s: control.tar.gz entry count = %d, want 1", debPath, len(controlEntries))
		}
		ctrl := controlEntries[0]
		if ctrl.isDir || ctrl.name != "./control" || ctrl.mode != 0o644 {
			t.Fatalf("%s: control.tar.gz entry = (name=%q, mode=%#o, isDir=%v), want (\"./control\", 0644, false)", debPath, ctrl.name, ctrl.mode, ctrl.isDir)
		}
		fields := parseControlFields(t, ctrl.data)

		// Verify data.tar.gz entries, ordering, parent dirs, modes, and contents.
		dataEntries := readDebTarEntries(t, members[2].data, debPath+":data.tar.gz")
		seenDirs := make(map[string]bool)
		gotFiles := make(map[string]debTarEntry)
		for _, e := range dataEntries {
			if e.isDir {
				if !strings.HasPrefix(e.name, "./") || !strings.HasSuffix(e.name, "/") {
					t.Fatalf("%s: dir entry %q must start with \"./\" and end with \"/\"", debPath, e.name)
				}
				if e.mode != 0o755 {
					t.Fatalf("%s: dir entry %q mode = %#o, want 0755", debPath, e.name, e.mode)
				}
				if seenDirs[e.name] {
					t.Fatalf("%s: duplicate dir entry %q", debPath, e.name)
				}
				if e.name != "./" {
					trimmed := strings.TrimSuffix(e.name, "/")
					idx := strings.LastIndex(trimmed, "/")
					parent := trimmed[:idx+1]
					if !seenDirs[parent] {
						t.Fatalf("%s: dir entry %q appeared before parent %q", debPath, e.name, parent)
					}
				}
				seenDirs[e.name] = true
				continue
			}
			if !strings.HasPrefix(e.name, "./") {
				t.Fatalf("%s: file entry %q must start with \"./\"", debPath, e.name)
			}
			idx := strings.LastIndex(e.name, "/")
			parent := e.name[:idx+1]
			if !seenDirs[parent] {
				t.Fatalf("%s: file entry %q appeared before parent dir %q", debPath, e.name, parent)
			}
			if _, dup := gotFiles[e.name]; dup {
				t.Fatalf("%s: duplicate file entry %q", debPath, e.name)
			}
			gotFiles[e.name] = e
		}

		wantFiles := map[string]struct {
			mode int64
			data []byte
		}{
			"./usr/bin/sudoify":                            {mode: 0o755, data: archiveBin},
			"./usr/share/sudoify/README.md":                {mode: 0o644, data: readmeBytes},
			"./usr/share/doc/sudoify/copyright":            {mode: 0o644, data: licenseBytes},
			"./usr/share/doc/sudoify/NOTICE":               {mode: 0o644, data: noticeBytes},
			"./usr/share/doc/sudoify/THIRD_PARTY_LICENSES": {mode: 0o644, data: thirdPartyBytes},
		}
		for _, page := range docPages {
			wantFiles["./usr/share/sudoify/"+page] = struct {
				mode int64
				data []byte
			}{mode: 0o644, data: docBytes[page]}
		}

		if len(gotFiles) != len(wantFiles) {
			gotNames := make([]string, 0, len(gotFiles))
			for k := range gotFiles {
				gotNames = append(gotNames, k)
			}
			slices.Sort(gotNames)
			t.Fatalf("%s: data file count = %d (%v), want %d", debPath, len(gotFiles), gotNames, len(wantFiles))
		}
		for name, want := range wantFiles {
			got, ok := gotFiles[name]
			if !ok {
				t.Fatalf("%s: missing data file %q", debPath, name)
			}
			if got.mode != want.mode {
				t.Fatalf("%s: %s mode = %#o, want %#o", debPath, name, got.mode, want.mode)
			}
			if !bytes.Equal(got.data, want.data) {
				t.Fatalf("%s: %s contents do not match expected bytes", debPath, name)
			}
		}

		wantDirs := []string{
			"./",
			"./usr/",
			"./usr/bin/",
			"./usr/share/",
			"./usr/share/sudoify/",
			"./usr/share/sudoify/docs/",
			"./usr/share/doc/",
			"./usr/share/doc/sudoify/",
		}
		gotDirs := make([]string, 0, len(seenDirs))
		for d := range seenDirs {
			gotDirs = append(gotDirs, d)
		}
		slices.Sort(wantDirs)
		slices.Sort(gotDirs)
		if !slices.Equal(gotDirs, wantDirs) {
			t.Fatalf("%s: dir entries = %v, want %v", debPath, gotDirs, wantDirs)
		}

		var wantInstalledSize int64
		for _, e := range dataEntries {
			if e.isDir {
				wantInstalledSize++
			} else {
				wantInstalledSize += (int64(len(e.data)) + 1023) / 1024
			}
		}
		if wantInstalledSize <= 0 {
			t.Fatalf("%s: computed Installed-Size = %d, want > 0", debPath, wantInstalledSize)
		}

		wantFields := map[string]string{
			"Package":        "sudoify",
			"Version":        "1.2.3",
			"Architecture":   arch,
			"Maintainer":     "Cy130rg",
			"Installed-Size": strconv.FormatInt(wantInstalledSize, 10),
			"Section":        "utils",
			"Priority":       "optional",
			"Homepage":       "https://github.com/Cy130rg/sudoify",
			"Description":    "your AI's list of commands, each with its reason, for you to run",
		}
		if _, hasDepends := fields["Depends"]; hasDepends {
			t.Fatalf("%s: control file must not contain Depends", debPath)
		}
		if len(fields) != len(wantFields) {
			t.Fatalf("%s: control field count = %d (%v), want %d", debPath, len(fields), fields, len(wantFields))
		}
		for k, wantVal := range wantFields {
			if gotVal, ok := fields[k]; !ok || gotVal != wantVal {
				t.Fatalf("%s: control field %q = (%q, present=%v), want %q", debPath, k, gotVal, ok, wantVal)
			}
		}

		bins[arch] = gotFiles["./usr/bin/sudoify"].data
	}

	if bytes.Equal(bins["amd64"], bins["arm64"]) {
		t.Fatal("amd64 and arm64 binaries inside .deb packages must differ")
	}
}

func TestWriteArOddAndEvenPadding(t *testing.T) {
	in := []arMember{
		{name: "odd", data: []byte("123")},
		{name: "even", data: []byte("1234")},
		{name: "single", data: []byte("x")},
	}
	var buf bytes.Buffer
	if err := writeAr(&buf, in); err != nil {
		t.Fatalf("writeAr: %v", err)
	}
	// Check exact expected length: 8 magic + (60+3+1) + (60+4) + (60+1+1) = 198 bytes.
	if buf.Len() != 198 {
		t.Fatalf("writeAr length = %d, want 198", buf.Len())
	}
	got := readArMembers(t, buf.Bytes())
	if len(got) != len(in) {
		t.Fatalf("readArMembers count = %d, want %d", len(got), len(in))
	}
	for i := range in {
		if got[i].name != in[i].name || !bytes.Equal(got[i].data, in[i].data) {
			t.Fatalf("member %d = (%q, %q), want (%q, %q)", i, got[i].name, got[i].data, in[i].name, in[i].data)
		}
	}

	t.Run("invalid member name rejected", func(t *testing.T) {
		badNames := []string{"", "has space", "has/slash", "name-longer-than-16-chars"}
		for _, name := range badNames {
			var b bytes.Buffer
			if err := writeAr(&b, []arMember{{name: name, data: []byte("ok")}}); err == nil {
				t.Fatalf("writeAr accepted invalid member name %q", name)
			}
		}
	})
}

func TestWriteDebValidation(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "test.deb")
	cases := []struct {
		name string
		spec debSpec
	}{
		{
			name: "missing v prefix in version",
			spec: debSpec{version: "1.2.3", arch: "amd64", binary: []byte("bin")},
		},
		{
			name: "empty arch",
			spec: debSpec{version: "v1.2.3", arch: "", binary: []byte("bin")},
		},
		{
			name: "arch with slash",
			spec: debSpec{version: "v1.2.3", arch: "linux/amd64", binary: []byte("bin")},
		},
		{
			name: "empty binary",
			spec: debSpec{version: "v1.2.3", arch: "amd64", binary: nil},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := writeDeb(outPath, tc.spec); err == nil {
				t.Fatalf("writeDeb(%s) succeeded, want error", tc.name)
			}
		})
	}
}

func TestInstalledSizeKiB(t *testing.T) {
	cases := []struct {
		name    string
		entries []debTarEntry
		want    int64
	}{
		{
			name:    "empty",
			entries: nil,
			want:    0,
		},
		{
			name:    "single directory",
			entries: []debTarEntry{{name: "./", isDir: true}},
			want:    1,
		},
		{
			name:    "0-byte file",
			entries: []debTarEntry{{name: "./empty", data: nil}},
			want:    0,
		},
		{
			name:    "1-byte file",
			entries: []debTarEntry{{name: "./one", data: make([]byte, 1)}},
			want:    1,
		},
		{
			name:    "1024-byte file",
			entries: []debTarEntry{{name: "./kib", data: make([]byte, 1024)}},
			want:    1,
		},
		{
			name:    "1025-byte file",
			entries: []debTarEntry{{name: "./kib-plus-one", data: make([]byte, 1025)}},
			want:    2,
		},
		{
			name:    "2048-byte file",
			entries: []debTarEntry{{name: "./two-kib", data: make([]byte, 2048)}},
			want:    2,
		},
		{
			name:    "2049-byte file",
			entries: []debTarEntry{{name: "./two-kib-plus-one", data: make([]byte, 2049)}},
			want:    3,
		},
		{
			name: "mixed entries",
			entries: []debTarEntry{
				{name: "./", isDir: true},
				{name: "./dir/", isDir: true},
				{name: "./empty", data: nil},
				{name: "./one", data: make([]byte, 1)},
				{name: "./kib", data: make([]byte, 1024)},
				{name: "./kib-plus-one", data: make([]byte, 1025)},
			},
			want: 6,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := installedSizeKiB(tc.entries); got != tc.want {
				t.Fatalf("installedSizeKiB(%s) = %d, want %d", tc.name, got, tc.want)
			}
		})
	}
}
