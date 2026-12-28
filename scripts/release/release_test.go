package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

const (
	wantLicenseSHA256        = "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"
	thirdPartyIntro          = "The sudoify program has the Go standard library built in, and no other library. These are its licences, copied word for word from the version used.\n"
	wantReadmeThirdPartyLine = "sudoify uses no libraries besides Go's own: [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES)."
	wantGuideNote            = "`GUIDE` is the place of this page on your computer; the README lists it for each way to install."
	wantQuotedAISuffix       = "How to use it well: `GUIDE`."
	wantReadmeInstallBlock   = "For Linux.\n\nHomebrew:\n\n```sh\nbrew install cy130rg/tap/sudoify\n```\n\nDebian and Ubuntu:\n\n```sh\ncurl -fLO https://github.com/Cy130rg/sudoify/releases/latest/download/sudoify_amd64.deb\nsudo apt install ./sudoify_amd64.deb\n```\n\n[Without root, arm64, checking the signature, updates, removing](docs/install.md)"
	wantReadmeGuideTable     = "For `GUIDE` write the place of the page:\n\n| Installed with | `GUIDE` |\n| --- | --- |\n| Homebrew | `/home/linuxbrew/.linuxbrew/share/sudoify/docs/for-your-ai.md` |\n| Debian and Ubuntu | `/usr/share/sudoify/docs/for-your-ai.md` |\n| `install.sh` | `~/.local/lib/sudoify/docs/for-your-ai.md` |"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repo root %q missing go.mod: %v", root, err)
	}
	return root
}

func copyRepoTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git"+string(os.PathSeparator)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if info.Mode().Perm()&0o111 != 0 {
			perm = 0o755
		}
		return os.WriteFile(target, data, perm)
	})
	if err != nil {
		t.Fatalf("copy repo tree from %q to %q: %v", src, dst, err)
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readArchiveEntries(t *testing.T, archivePath string) ([]archiveEntry, *tar.Header, gzip.Header) {
	t.Helper()
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", archivePath, err)
	}
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip.NewReader(%q): %v", archivePath, err)
	}
	defer func() { _ = gr.Close() }()
	gzHdr := gr.Header

	tr := tar.NewReader(gr)
	var entries []archiveEntry
	var firstHdr *tar.Header
	epoch := time.Unix(0, 0).UTC()
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("tar Next(%q): %v", archivePath, err)
		}
		if hdr.Typeflag != tar.TypeReg {
			t.Fatalf("%s: entry %q typeflag = %d, want TypeReg", archivePath, hdr.Name, hdr.Typeflag)
		}
		if !hdr.ModTime.Equal(epoch) {
			t.Fatalf("%s: entry %q ModTime = %v, want %v", archivePath, hdr.Name, hdr.ModTime, epoch)
		}
		if hdr.Uid != 0 || hdr.Gid != 0 || hdr.Uname != "" || hdr.Gname != "" {
			t.Fatalf("%s: entry %q owner = (%d,%d,%q,%q), want zero/empty", archivePath, hdr.Name, hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname)
		}
		if hdr.Format != tar.FormatUSTAR {
			t.Fatalf("%s: entry %q format = %v, want USTAR", archivePath, hdr.Name, hdr.Format)
		}
		if firstHdr == nil {
			cp := *hdr
			firstHdr = &cp
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("tar ReadAll(%q): %v", hdr.Name, err)
		}
		entries = append(entries, archiveEntry{
			name: hdr.Name,
			mode: hdr.Mode,
			data: data,
		})
	}
	return entries, firstHdr, gzHdr
}

func TestReproducibleReleaseBuild(t *testing.T) {
	const version = "v1.2.3"
	root := repoRoot(t)
	tmp := t.TempDir()

	srcA := filepath.Join(tmp, "alpha")
	srcB := filepath.Join(tmp, "beta-with-a-longer-name")
	copyRepoTree(t, root, srcA)
	copyRepoTree(t, root, srcB)

	outA := filepath.Join(tmp, "out-a")
	outB := filepath.Join(tmp, "out-b")

	ctx := context.Background()
	if _, err := buildRelease(ctx, srcA, version, outA); err != nil {
		t.Fatalf("buildRelease A: %v", err)
	}
	if _, err := buildRelease(ctx, srcB, version, outB); err != nil {
		t.Fatalf("buildRelease B: %v", err)
	}

	wantFiles := []string{
		"SHA256SUMS",
		"sudoify-v1.2.3-linux-amd64.tar.gz",
		"sudoify-v1.2.3-linux-arm64.tar.gz",
		"sudoify_amd64.deb",
		"sudoify_arm64.deb",
	}
	for _, outDir := range []string{outA, outB} {
		dirEntries, err := os.ReadDir(outDir)
		if err != nil {
			t.Fatalf("ReadDir(%q): %v", outDir, err)
		}
		got := make([]string, 0, len(dirEntries))
		for _, e := range dirEntries {
			got = append(got, e.Name())
		}
		slices.Sort(got)
		if !slices.Equal(got, wantFiles) {
			t.Fatalf("%s files = %v, want %v", outDir, got, wantFiles)
		}
	}

	for _, name := range wantFiles {
		a, err := os.ReadFile(filepath.Join(outA, name))
		if err != nil {
			t.Fatalf("ReadFile A %s: %v", name, err)
		}
		b, err := os.ReadFile(filepath.Join(outB, name))
		if err != nil {
			t.Fatalf("ReadFile B %s: %v", name, err)
		}
		if !bytes.Equal(a, b) {
			t.Fatalf("file %s differs between builds from different directories", name)
		}
	}

	amdBytes, _ := os.ReadFile(filepath.Join(outA, "sudoify-v1.2.3-linux-amd64.tar.gz"))
	armBytes, _ := os.ReadFile(filepath.Join(outA, "sudoify-v1.2.3-linux-arm64.tar.gz"))
	amdDebBytes, _ := os.ReadFile(filepath.Join(outA, "sudoify_amd64.deb"))
	armDebBytes, _ := os.ReadFile(filepath.Join(outA, "sudoify_arm64.deb"))
	wantSums := fmt.Sprintf("%s  sudoify-v1.2.3-linux-amd64.tar.gz\n%s  sudoify-v1.2.3-linux-arm64.tar.gz\n%s  sudoify_amd64.deb\n%s  sudoify_arm64.deb\n",
		sha256Hex(amdBytes), sha256Hex(armBytes), sha256Hex(amdDebBytes), sha256Hex(armDebBytes))
	gotSums, _ := os.ReadFile(filepath.Join(outA, "SHA256SUMS"))
	if string(gotSums) != wantSums {
		t.Fatalf("SHA256SUMS =\n%s\nwant:\n%s", gotSums, wantSums)
	}

	type wantEntry struct {
		name string
		mode int64
	}
	wantEntries := []wantEntry{
		{name: "sudoify", mode: 0o755},
		{name: "install.sh", mode: 0o755},
		{name: "README.md", mode: 0o644},
		{name: "LICENSE", mode: 0o644},
		{name: "NOTICE", mode: 0o644},
		{name: "THIRD_PARTY_LICENSES", mode: 0o644},
		{name: "docs/install.md", mode: 0o644},
		{name: "docs/for-your-ai.md", mode: 0o644},
		{name: "docs/guide.md", mode: 0o644},
	}

	wantThirdPartyBytes, err := os.ReadFile(filepath.Join(root, "THIRD_PARTY_LICENSES"))
	if err != nil {
		t.Fatalf("ReadFile THIRD_PARTY_LICENSES: %v", err)
	}
	wantGuideBytes, err := os.ReadFile(filepath.Join(root, "docs", "guide.md"))
	if err != nil {
		t.Fatalf("ReadFile docs/guide.md: %v", err)
	}

	for _, arch := range []string{"amd64", "arm64"} {
		archivePath := filepath.Join(outA, fmt.Sprintf("sudoify-%s-linux-%s.tar.gz", version, arch))
		entries, _, gzHdr := readArchiveEntries(t, archivePath)
		if gzHdr.Name != "" || gzHdr.Comment != "" || len(gzHdr.Extra) != 0 || !gzHdr.ModTime.IsZero() || gzHdr.OS != 255 {
			t.Fatalf("%s: unexpected gzip header: %+v", archivePath, gzHdr)
		}
		if len(entries) != len(wantEntries) {
			t.Fatalf("%s: entry count = %d, want %d", archivePath, len(entries), len(wantEntries))
		}
		for i, want := range wantEntries {
			if entries[i].name != want.name || entries[i].mode != want.mode {
				t.Fatalf("%s: entry %d = (%q, %#o), want (%q, %#o)", archivePath, i, entries[i].name, entries[i].mode, want.name, want.mode)
			}
			if want.name == "THIRD_PARTY_LICENSES" && !bytes.Equal(entries[i].data, wantThirdPartyBytes) {
				t.Fatalf("%s: THIRD_PARTY_LICENSES bytes do not match repository file", archivePath)
			}
			if want.name == "docs/guide.md" && !bytes.Equal(entries[i].data, wantGuideBytes) {
				t.Fatalf("%s: docs/guide.md bytes do not match repository file", archivePath)
			}
		}

		if runtime.GOOS == "linux" && runtime.GOARCH == arch {
			binPath := filepath.Join(tmp, "sudoify-host")
			if err := os.WriteFile(binPath, entries[0].data, 0o755); err != nil {
				t.Fatalf("WriteFile host binary: %v", err)
			}
			out, err := exec.Command(binPath, "--version").Output()
			if err != nil {
				t.Fatalf("run built sudoify --version: %v", err)
			}
			if string(out) != "sudoify "+version+"\n" {
				t.Fatalf("sudoify --version = %q, want %q", string(out), "sudoify "+version+"\n")
			}
		}
	}

	t.Run("missing doc page fails build", func(t *testing.T) {
		badSrc := filepath.Join(tmp, "missing-doc")
		copyRepoTree(t, root, badSrc)
		if err := os.Remove(filepath.Join(badSrc, "docs", "for-your-ai.md")); err != nil {
			t.Fatalf("Remove doc: %v", err)
		}
		if _, err := buildRelease(ctx, badSrc, version, filepath.Join(tmp, "out-missing")); err == nil {
			t.Fatal("buildRelease succeeded with missing docs/for-your-ai.md")
		}
	})

	t.Run("symlink doc page fails build", func(t *testing.T) {
		badSrc := filepath.Join(tmp, "symlink-doc")
		copyRepoTree(t, root, badSrc)
		docPath := filepath.Join(badSrc, "docs", "for-your-ai.md")
		if err := os.Remove(docPath); err != nil {
			t.Fatalf("Remove doc: %v", err)
		}
		if err := os.Symlink(filepath.Join(badSrc, "README.md"), docPath); err != nil {
			t.Fatalf("Symlink doc: %v", err)
		}
		if _, err := buildRelease(ctx, badSrc, version, filepath.Join(tmp, "out-symlink")); err == nil {
			t.Fatal("buildRelease succeeded with symlink docs/for-your-ai.md")
		}
	})

	t.Run("missing THIRD_PARTY_LICENSES fails build", func(t *testing.T) {
		badSrc := filepath.Join(tmp, "missing-third-party")
		copyRepoTree(t, root, badSrc)
		if err := os.Remove(filepath.Join(badSrc, "THIRD_PARTY_LICENSES")); err != nil {
			t.Fatalf("Remove THIRD_PARTY_LICENSES: %v", err)
		}
		if _, err := buildRelease(ctx, badSrc, version, filepath.Join(tmp, "out-missing-tp")); err == nil {
			t.Fatal("buildRelease succeeded with missing THIRD_PARTY_LICENSES")
		}
	})

	t.Run("symlink THIRD_PARTY_LICENSES fails build", func(t *testing.T) {
		badSrc := filepath.Join(tmp, "symlink-third-party")
		copyRepoTree(t, root, badSrc)
		tpPath := filepath.Join(badSrc, "THIRD_PARTY_LICENSES")
		if err := os.Remove(tpPath); err != nil {
			t.Fatalf("Remove THIRD_PARTY_LICENSES: %v", err)
		}
		if err := os.Symlink(filepath.Join(badSrc, "LICENSE"), tpPath); err != nil {
			t.Fatalf("Symlink THIRD_PARTY_LICENSES: %v", err)
		}
		if _, err := buildRelease(ctx, badSrc, version, filepath.Join(tmp, "out-symlink-tp")); err == nil {
			t.Fatal("buildRelease succeeded with symlink THIRD_PARTY_LICENSES")
		}
	})
}

func TestSigningVerificationFromInstallDoc(t *testing.T) {
	sshKeygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Fatalf("ssh-keygen is required and missing: %v", err)
	}
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Fatalf("sha256sum is required and missing: %v", err)
	}

	const version = "v1.2.3"
	root := repoRoot(t)
	tmp := t.TempDir()
	dist := filepath.Join(tmp, "dist")
	if _, err := buildRelease(context.Background(), root, version, dist); err != nil {
		t.Fatalf("buildRelease: %v", err)
	}

	installDocBytes, err := os.ReadFile(filepath.Join(root, "docs", "install.md"))
	if err != nil {
		t.Fatalf("ReadFile docs/install.md: %v", err)
	}
	verifyCmd := ""
	for _, line := range strings.Split(string(installDocBytes), "\n") {
		if strings.HasPrefix(line, "ssh-keygen -Y verify ") {
			verifyCmd = line
			break
		}
	}
	if verifyCmd == "" {
		t.Fatal("docs/install.md missing ssh-keygen -Y verify command")
	}
	verifyCmd = strings.ReplaceAll(verifyCmd, "vX.Y.Z", version)
	verifyCmd = strings.ReplaceAll(verifyCmd, "ARCH", "amd64")

	keyPath := filepath.Join(tmp, "release_key")
	gen := exec.Command(sshKeygen, "-q", "-t", "ed25519", "-N", "", "-C", "test-release", "-f", keyPath)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen generate: %v: %s", err, out)
	}
	pubBytes, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		t.Fatalf("ReadFile pubkey: %v", err)
	}
	signersLine := fmt.Sprintf(`sudoify namespaces="sudoify-release" %s`, strings.TrimSpace(string(pubBytes))) + "\n"
	if err := os.WriteFile(filepath.Join(dist, "sudoify-signers"), []byte(signersLine), 0o644); err != nil {
		t.Fatalf("WriteFile sudoify-signers: %v", err)
	}

	signFile := func(namespace string) {
		t.Helper()
		sigPath := filepath.Join(dist, "SHA256SUMS.sig")
		_ = os.Remove(sigPath)
		cmd := exec.Command(sshKeygen, "-q", "-Y", "sign", "-n", namespace, "-f", keyPath, filepath.Join(dist, "SHA256SUMS"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen sign (%s): %v: %s", namespace, err, out)
		}
	}

	runVerify := func() (string, error) {
		cmd := exec.Command("sh", "-c", verifyCmd)
		cmd.Dir = dist
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	signFile("sudoify-release")
	out, err := runVerify()
	if err != nil {
		t.Fatalf("valid signature verify failed: %v\noutput: %s\ncmd: %s", err, out, verifyCmd)
	}
	if !strings.Contains(out, "sudoify-v1.2.3-linux-amd64.tar.gz: OK") {
		t.Fatalf("verify output missing OK line: %q", out)
	}

	archivePath := filepath.Join(dist, "sudoify-v1.2.3-linux-amd64.tar.gz")
	origArchive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("ReadFile archive: %v", err)
	}
	flippedArchive := append([]byte(nil), origArchive...)
	flippedArchive[len(flippedArchive)/2] ^= 0xff
	if err := os.WriteFile(archivePath, flippedArchive, 0o644); err != nil {
		t.Fatalf("WriteFile flipped archive: %v", err)
	}
	if out, err := runVerify(); err == nil {
		t.Fatalf("verify succeeded with flipped archive byte: %s", out)
	}
	if err := os.WriteFile(archivePath, origArchive, 0o644); err != nil {
		t.Fatalf("restore archive: %v", err)
	}

	sumsPath := filepath.Join(dist, "SHA256SUMS")
	origSums, err := os.ReadFile(sumsPath)
	if err != nil {
		t.Fatalf("ReadFile SHA256SUMS: %v", err)
	}
	flippedSums := append([]byte(nil), origSums...)
	if flippedSums[0] == '0' {
		flippedSums[0] = '1'
	} else {
		flippedSums[0] = '0'
	}
	if err := os.WriteFile(sumsPath, flippedSums, 0o644); err != nil {
		t.Fatalf("WriteFile flipped SHA256SUMS: %v", err)
	}
	if out, err := runVerify(); err == nil {
		t.Fatalf("verify succeeded with flipped SHA256SUMS byte: %s", out)
	}
	if err := os.WriteFile(sumsPath, origSums, 0o644); err != nil {
		t.Fatalf("restore SHA256SUMS: %v", err)
	}

	signFile("xs-release")
	if out, err := runVerify(); err == nil {
		t.Fatalf("verify succeeded with xs-release signature: %s", out)
	}
}

func makeFakeReleaseDir(t *testing.T, base, version string, withDocs bool, docText string) string {
	t.Helper()
	installSrc, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "release", "install.sh"))
	if err != nil {
		t.Fatalf("ReadFile install.sh: %v", err)
	}
	dir := filepath.Join(base, "pkg-"+version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
	bin := fmt.Sprintf("#!/bin/sh\nif [ \"${1:-}\" = \"--version\" ]; then\n  printf 'sudoify %s\\n'\n  exit 0\nfi\nexit 1\n", version)
	if err := os.WriteFile(filepath.Join(dir, "sudoify"), []byte(bin), 0o755); err != nil {
		t.Fatalf("WriteFile sudoify: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "install.sh"), installSrc, 0o755); err != nil {
		t.Fatalf("WriteFile install.sh: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("readme "+version+"\n"), 0o644); err != nil {
		t.Fatalf("WriteFile README.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("license\n"), 0o644); err != nil {
		t.Fatalf("WriteFile LICENSE: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "NOTICE"), []byte("sudoify\nCopyright 2026 Carson Day\n"), 0o644); err != nil {
		t.Fatalf("WriteFile NOTICE: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "THIRD_PARTY_LICENSES"), []byte("third party licenses "+version+"\n"), 0o644); err != nil {
		t.Fatalf("WriteFile THIRD_PARTY_LICENSES: %v", err)
	}
	if withDocs {
		docsDir := filepath.Join(dir, "docs")
		if err := os.MkdirAll(filepath.Join(docsDir, "nested"), 0o755); err != nil {
			t.Fatalf("MkdirAll docs: %v", err)
		}
		if err := os.WriteFile(filepath.Join(docsDir, "install.md"), []byte(docText), 0o644); err != nil {
			t.Fatalf("WriteFile docs/install.md: %v", err)
		}
		if err := os.WriteFile(filepath.Join(docsDir, "nested", "skip.md"), []byte("skip\n"), 0o644); err != nil {
			t.Fatalf("WriteFile nested/skip.md: %v", err)
		}
		if err := os.Symlink(filepath.Join(dir, "README.md"), filepath.Join(docsDir, "linked.md")); err != nil {
			t.Fatalf("Symlink linked.md: %v", err)
		}
	}
	return dir
}

func runInstall(home, pathEnv, script string, args ...string) (string, error) {
	cmdArgs := append([]string{script}, args...)
	cmd := exec.Command("sh", cmdArgs...)
	env := []string{
		"HOME=" + home,
		"PATH=" + pathEnv,
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallScript(t *testing.T) {
	sysPath := "/usr/bin:/bin"
	tmp := t.TempDir()
	pkg09 := makeFakeReleaseDir(t, tmp, "v0.9.0", false, "")
	pkg10 := makeFakeReleaseDir(t, tmp, "v1.0.0", true, "install doc v1.0.0\n")
	pkg11 := makeFakeReleaseDir(t, tmp, "v1.1.0", true, "install doc v1.1.0\n")

	t.Run("install update rollback and docs link", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatalf("MkdirAll home: %v", err)
		}
		binLink := filepath.Join(home, ".local", "bin", "sudoify")
		docsLink := filepath.Join(home, ".local", "lib", "sudoify", "docs")
		currentLink := filepath.Join(home, ".local", "lib", "sudoify", "current")

		checkVersion := func(want string) {
			t.Helper()
			out, err := exec.Command(binLink, "--version").Output()
			if err != nil {
				t.Fatalf("%s --version: %v", binLink, err)
			}
			if string(out) != "sudoify "+want+"\n" {
				t.Fatalf("version = %q, want %q", string(out), "sudoify "+want+"\n")
			}
			target, err := os.Readlink(currentLink)
			if err != nil || target != want {
				t.Fatalf("current link = (%q, %v), want %q", target, err, want)
			}
		}

		checkThirdParty := func(wantVer, wantContent string) {
			t.Helper()
			verDir := filepath.Join(home, ".local", "lib", "sudoify", wantVer)
			for _, dir := range []string{verDir, currentLink} {
				licPath := filepath.Join(dir, "LICENSE")
				if fi, err := os.Lstat(licPath); err != nil || !fi.Mode().IsRegular() {
					t.Fatalf("%s missing regular LICENSE beside THIRD_PARTY_LICENSES: (%v, %v)", dir, fi, err)
				}
				tpPath := filepath.Join(dir, "THIRD_PARTY_LICENSES")
				fi, err := os.Lstat(tpPath)
				if err != nil {
					t.Fatalf("Lstat %s: %v", tpPath, err)
				}
				if !fi.Mode().IsRegular() {
					t.Fatalf("%s is not a regular file: mode=%v", tpPath, fi.Mode())
				}
				if fi.Mode().Perm() != 0o644 {
					t.Fatalf("%s perm = %#o, want 0644", tpPath, fi.Mode().Perm())
				}
				got, err := os.ReadFile(tpPath)
				if err != nil {
					t.Fatalf("ReadFile %s: %v", tpPath, err)
				}
				if string(got) != wantContent {
					t.Fatalf("%s = %q, want %q", tpPath, string(got), wantContent)
				}
			}
		}

		checkDoc := func(want string) {
			t.Helper()
			target, err := os.Readlink(docsLink)
			if err != nil || target != "current/docs" {
				t.Fatalf("docs link = (%q, %v), want current/docs", target, err)
			}
			got, err := os.ReadFile(filepath.Join(docsLink, "install.md"))
			if err != nil {
				t.Fatalf("ReadFile docs/install.md: %v", err)
			}
			if string(got) != want {
				t.Fatalf("docs/install.md = %q, want %q", string(got), want)
			}
			if _, err := os.Lstat(filepath.Join(docsLink, "linked.md")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("symlink inside docs was copied: err=%v", err)
			}
			if _, err := os.Lstat(filepath.Join(docsLink, "nested")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("subdir inside docs was copied: err=%v", err)
			}
		}

		if out, err := runInstall(home, sysPath, filepath.Join(pkg10, "install.sh")); err != nil {
			t.Fatalf("install v1.0.0: %v\n%s", err, out)
		}
		checkVersion("v1.0.0")
		checkThirdParty("v1.0.0", "third party licenses v1.0.0\n")
		checkDoc("install doc v1.0.0\n")

		if out, err := runInstall(home, sysPath, filepath.Join(pkg11, "install.sh")); err != nil {
			t.Fatalf("install v1.1.0: %v\n%s", err, out)
		}
		checkVersion("v1.1.0")
		checkThirdParty("v1.1.0", "third party licenses v1.1.0\n")
		checkDoc("install doc v1.1.0\n")

		if out, err := runInstall(home, sysPath, filepath.Join(currentLink, "install.sh"), "--use", "v1.0.0"); err != nil {
			t.Fatalf("rollback to v1.0.0: %v\n%s", err, out)
		}
		checkVersion("v1.0.0")
		checkThirdParty("v1.0.0", "third party licenses v1.0.0\n")
		checkDoc("install doc v1.0.0\n")

		if out, err := runInstall(home, sysPath, filepath.Join(pkg09, "install.sh")); err != nil {
			t.Fatalf("install v0.9.0 without docs: %v\n%s", err, out)
		}
		checkVersion("v0.9.0")
		checkThirdParty("v0.9.0", "third party licenses v0.9.0\n")
		if _, err := os.Lstat(docsLink); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("docs link must be absent for version without docs, got err=%v", err)
		}

		if out, err := runInstall(home, sysPath, filepath.Join(currentLink, "install.sh"), "--use", "v1.0.0"); err != nil {
			t.Fatalf("switch to v1.0.0: %v\n%s", err, out)
		}
		checkThirdParty("v1.0.0", "third party licenses v1.0.0\n")
		checkDoc("install doc v1.0.0\n")

		if out, err := runInstall(home, sysPath, filepath.Join(currentLink, "install.sh"), "--use", "v0.9.0"); err != nil {
			t.Fatalf("switch back to v0.9.0: %v\n%s", err, out)
		}
		checkThirdParty("v0.9.0", "third party licenses v0.9.0\n")
		if _, err := os.Lstat(docsLink); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("docs link must be removed on --use version without docs, got err=%v", err)
		}
	})

	t.Run("reinstall updates THIRD_PARTY_LICENSES beside LICENSE", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatalf("MkdirAll home: %v", err)
		}
		if out, err := runInstall(home, sysPath, filepath.Join(pkg10, "install.sh")); err != nil {
			t.Fatalf("initial install v1.0.0: %v\n%s", err, out)
		}

		updatedPkg := makeFakeReleaseDir(t, t.TempDir(), "v1.0.0", true, "install doc v1.0.0\n")
		const updatedText = "third party licenses v1.0.0 updated\n"
		if err := os.WriteFile(filepath.Join(updatedPkg, "THIRD_PARTY_LICENSES"), []byte(updatedText), 0o644); err != nil {
			t.Fatalf("WriteFile updated THIRD_PARTY_LICENSES: %v", err)
		}
		if out, err := runInstall(home, sysPath, filepath.Join(updatedPkg, "install.sh")); err != nil {
			t.Fatalf("reinstall v1.0.0: %v\n%s", err, out)
		}

		verDir := filepath.Join(home, ".local", "lib", "sudoify", "v1.0.0")
		if fi, err := os.Lstat(filepath.Join(verDir, "LICENSE")); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("missing regular LICENSE beside THIRD_PARTY_LICENSES: (%v, %v)", fi, err)
		}
		tpPath := filepath.Join(verDir, "THIRD_PARTY_LICENSES")
		fi, err := os.Lstat(tpPath)
		if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o644 {
			t.Fatalf("unexpected THIRD_PARTY_LICENSES stat: (%v, %v)", fi, err)
		}
		got, err := os.ReadFile(tpPath)
		if err != nil {
			t.Fatalf("ReadFile %s: %v", tpPath, err)
		}
		if string(got) != updatedText {
			t.Fatalf("THIRD_PARTY_LICENSES = %q, want %q", string(got), updatedText)
		}
	})

	t.Run("foreign bin refuses and leaves untouched", func(t *testing.T) {
		for _, kind := range []string{"file", "symlink"} {
			t.Run(kind, func(t *testing.T) {
				home := filepath.Join(t.TempDir(), "home")
				binDir := filepath.Join(home, ".local", "bin")
				if err := os.MkdirAll(binDir, 0o755); err != nil {
					t.Fatalf("MkdirAll: %v", err)
				}
				binPath := filepath.Join(binDir, "sudoify")
				if kind == "file" {
					if err := os.WriteFile(binPath, []byte("foreign\n"), 0o755); err != nil {
						t.Fatalf("WriteFile: %v", err)
					}
				} else {
					if err := os.Symlink("/nonexistent/other", binPath); err != nil {
						t.Fatalf("Symlink: %v", err)
					}
				}

				if _, err := runInstall(home, sysPath, filepath.Join(pkg10, "install.sh")); err == nil {
					t.Fatal("install.sh succeeded with foreign ~/.local/bin/sudoify")
				}
				if kind == "file" {
					got, err := os.ReadFile(binPath)
					if err != nil || string(got) != "foreign\n" {
						t.Fatalf("foreign file changed: (%q, %v)", string(got), err)
					}
				} else {
					got, err := os.Readlink(binPath)
					if err != nil || got != "/nonexistent/other" {
						t.Fatalf("foreign symlink changed: (%q, %v)", got, err)
					}
				}
				if _, err := os.Lstat(filepath.Join(home, ".local", "lib", "sudoify")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("lib dir should not have been created, err=%v", err)
				}
			})
		}
	})

	t.Run("foreign docs refuses before changing anything", func(t *testing.T) {
		for _, kind := range []string{"file", "dir", "symlink"} {
			t.Run(kind, func(t *testing.T) {
				home := filepath.Join(t.TempDir(), "home")
				libDir := filepath.Join(home, ".local", "lib", "sudoify")
				if err := os.MkdirAll(libDir, 0o755); err != nil {
					t.Fatalf("MkdirAll: %v", err)
				}
				docsPath := filepath.Join(libDir, "docs")
				switch kind {
				case "file":
					if err := os.WriteFile(docsPath, []byte("foreign doc\n"), 0o644); err != nil {
						t.Fatalf("WriteFile: %v", err)
					}
				case "dir":
					if err := os.Mkdir(docsPath, 0o755); err != nil {
						t.Fatalf("Mkdir: %v", err)
					}
				case "symlink":
					if err := os.Symlink("/nonexistent/docs", docsPath); err != nil {
						t.Fatalf("Symlink: %v", err)
					}
				}

				if _, err := runInstall(home, sysPath, filepath.Join(pkg10, "install.sh")); err == nil {
					t.Fatalf("install.sh succeeded with foreign docs %s", kind)
				}
				switch kind {
				case "file":
					got, err := os.ReadFile(docsPath)
					if err != nil || string(got) != "foreign doc\n" {
						t.Fatalf("foreign docs file changed: (%q, %v)", string(got), err)
					}
				case "dir":
					fi, err := os.Lstat(docsPath)
					if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
						t.Fatalf("foreign docs dir changed: (%v, %v)", fi, err)
					}
				case "symlink":
					got, err := os.Readlink(docsPath)
					if err != nil || got != "/nonexistent/docs" {
						t.Fatalf("foreign docs symlink changed: (%q, %v)", got, err)
					}
				}
				if _, err := os.Lstat(filepath.Join(libDir, "v1.0.0")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("version dir should not be created when docs is foreign: err=%v", err)
				}
				if _, err := os.Lstat(filepath.Join(libDir, "current")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("current link should not be created when docs is foreign: err=%v", err)
				}
				if _, err := os.Lstat(filepath.Join(home, ".local", "bin", "sudoify")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("bin link should not be created when docs is foreign: err=%v", err)
				}

				// Also verify --use refuses before changing current link.
				homeUse := filepath.Join(t.TempDir(), "home-use")
				if out, err := runInstall(homeUse, sysPath, filepath.Join(pkg10, "install.sh")); err != nil {
					t.Fatalf("setup install v1.0.0: %v\n%s", err, out)
				}
				if out, err := runInstall(homeUse, sysPath, filepath.Join(pkg11, "install.sh")); err != nil {
					t.Fatalf("setup install v1.1.0: %v\n%s", err, out)
				}
				useDocs := filepath.Join(homeUse, ".local", "lib", "sudoify", "docs")
				if err := os.Remove(useDocs); err != nil {
					t.Fatalf("Remove docs link: %v", err)
				}
				switch kind {
				case "file":
					if err := os.WriteFile(useDocs, []byte("keep\n"), 0o644); err != nil {
						t.Fatalf("WriteFile: %v", err)
					}
				case "dir":
					if err := os.Mkdir(useDocs, 0o755); err != nil {
						t.Fatalf("Mkdir: %v", err)
					}
				case "symlink":
					if err := os.Symlink("/nonexistent/other-docs", useDocs); err != nil {
						t.Fatalf("Symlink: %v", err)
					}
				}
				if _, err := runInstall(homeUse, sysPath, filepath.Join(homeUse, ".local", "lib", "sudoify", "current", "install.sh"), "--use", "v1.0.0"); err == nil {
					t.Fatalf("--use succeeded with foreign docs %s", kind)
				}
				gotCur, err := os.Readlink(filepath.Join(homeUse, ".local", "lib", "sudoify", "current"))
				if err != nil || gotCur != "v1.1.0" {
					t.Fatalf("current changed despite foreign docs: (%q, %v), want v1.1.0", gotCur, err)
				}
			})
		}
	})

	t.Run("refuses root via fake id", func(t *testing.T) {
		fakeBin := filepath.Join(t.TempDir(), "fakebin")
		if err := os.MkdirAll(fakeBin, 0o755); err != nil {
			t.Fatalf("MkdirAll fakeBin: %v", err)
		}
		if err := os.WriteFile(filepath.Join(fakeBin, "id"), []byte("#!/bin/sh\necho 0\n"), 0o755); err != nil {
			t.Fatalf("WriteFile fake id: %v", err)
		}
		home := filepath.Join(t.TempDir(), "home")
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatalf("MkdirAll home: %v", err)
		}
		if _, err := runInstall(home, fakeBin+":"+sysPath, filepath.Join(pkg10, "install.sh")); err == nil {
			t.Fatal("install.sh succeeded when id -u returned 0")
		}
		entries, err := os.ReadDir(home)
		if err != nil {
			t.Fatalf("ReadDir home: %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected empty home after root refusal, found %v", entries)
		}
	})
}

var (
	forbiddenPlaceholders = []string{
		"ISSUES_ADDRESS",
		"CONTACT_ADDRESS",
		"DOWNLOAD_ADDRESS",
	}
	atxHeadingRe = regexp.MustCompile(`^(#{1,6})[ \t]+(.+)$`)
	mdLinkRe     = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	versionToken = regexp.MustCompile(`\bv(?:[0-9]+|X)\.(?:[0-9]+|Y)\.(?:[0-9]+|Z)\b`)
)

func fenceMarker(line string) (rune, int, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := rune(trimmed[0])
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && rune(trimmed[n]) == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

func updateFenceState(line string, inFence bool, fenceCh rune, fenceLen int) (bool, rune, int, bool) {
	ch, n, ok := fenceMarker(line)
	if !ok {
		return inFence, fenceCh, fenceLen, false
	}
	if !inFence {
		return true, ch, n, true
	}
	trimmed := strings.TrimLeft(line, " \t")
	if ch == fenceCh && n >= fenceLen && strings.Trim(trimmed[n:], " \t") == "" {
		return false, 0, 0, true
	}
	return inFence, fenceCh, fenceLen, false
}

func trimATXHeading(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	trimmed := strings.TrimRight(s, "#")
	if len(trimmed) < len(s) && (trimmed == "" || trimmed[len(trimmed)-1] == ' ' || trimmed[len(trimmed)-1] == '\t') {
		s = strings.TrimSpace(trimmed)
	}
	return s
}

func headingSlug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r), r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}

func headingSlugs(markdown string) map[string]bool {
	slugs := make(map[string]bool)
	counts := make(map[string]int)
	inFence := false
	var fenceCh rune
	fenceLen := 0
	for _, line := range strings.Split(markdown, "\n") {
		line = strings.TrimSuffix(line, "\r")
		var toggled bool
		inFence, fenceCh, fenceLen, toggled = updateFenceState(line, inFence, fenceCh, fenceLen)
		if toggled || inFence {
			continue
		}
		m := atxHeadingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		base := headingSlug(trimATXHeading(m[2]))
		slug := base
		if counts[base] > 0 {
			for n := counts[base]; ; n++ {
				cand := fmt.Sprintf("%s-%d", base, n)
				if !slugs[cand] {
					slug = cand
					counts[base] = n + 1
					break
				}
			}
		} else {
			counts[base] = 1
		}
		slugs[slug] = true
	}
	return slugs
}

func checkNoPlaceholders(page, content string) error {
	for _, ph := range forbiddenPlaceholders {
		if strings.Contains(content, ph) {
			return fmt.Errorf("%s contains forbidden placeholder %s", page, ph)
		}
	}
	return nil
}

func checkReadmeInstallSection(readme string) error {
	lines := strings.Split(readme, "\n")
	inFence := false
	var fenceCh rune
	fenceLen := 0
	installStart := -1
	installEnd := len(lines)

	for i, rawLine := range lines {
		line := strings.TrimSuffix(rawLine, "\r")
		var toggled bool
		inFence, fenceCh, fenceLen, toggled = updateFenceState(line, inFence, fenceCh, fenceLen)
		if toggled || inFence {
			continue
		}
		m := atxHeadingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		level := len(m[1])
		title := trimATXHeading(m[2])
		if installStart == -1 {
			if level == 1 {
				continue
			}
			if level != 2 || title != "Install" {
				return fmt.Errorf("README.md first section heading is %q (level %d), want %q (level 2)", title, level, "Install")
			}
			installStart = i + 1
			continue
		}
		if level <= 2 {
			installEnd = i
			break
		}
	}

	if installStart == -1 {
		return errors.New("README.md missing ## Install section")
	}

	section := strings.Join(lines[installStart:installEnd], "\n")
	if matches := versionToken.FindAllString(section, -1); len(matches) != 0 {
		return fmt.Errorf("README.md ## Install section must not contain hardcoded versions, found %v", matches)
	}
	if !strings.Contains(section, wantReadmeInstallBlock) {
		return errors.New("README.md ## Install section missing required Homebrew/Debian install block")
	}
	if !strings.Contains(section, wantReadmeGuideTable) {
		return errors.New("README.md ## Install section missing required GUIDE table")
	}
	return nil
}

func checkInstallDoc(content string) error {
	lines := strings.Split(content, "\n")
	firstSentence := ""
	for i, line := range lines {
		if strings.HasPrefix(line, "# ") {
			var para []string
			for _, next := range lines[i+1:] {
				trimmed := strings.TrimSpace(next)
				if trimmed == "" {
					if len(para) > 0 {
						break
					}
					continue
				}
				para = append(para, trimmed)
			}
			joined := strings.Join(para, " ")
			inQuote := false
			firstSentence = joined
			for j := 0; j < len(joined); j++ {
				if joined[j] == '"' {
					inQuote = !inQuote
					continue
				}
				if !inQuote && joined[j] == '.' && (j+1 == len(joined) || joined[j+1] == ' ') {
					firstSentence = joined[:j]
					break
				}
			}
			break
		}
	}
	if !strings.Contains(firstSentence, "without root") || !strings.Contains(firstSentence, `"1. Download"`) {
		return fmt.Errorf("docs/install.md first sentence must say the way without root begins at \"1. Download\", got %q", firstSentence)
	}

	brewIdx := strings.Index(content, "## Homebrew")
	debIdx := strings.Index(content, "## Debian and Ubuntu")
	dlIdx := strings.Index(content, "## 1. Download")
	if brewIdx < 0 || debIdx < 0 || dlIdx < 0 || !(brewIdx < debIdx && debIdx < dlIdx) {
		return errors.New("docs/install.md must place ## Homebrew and ## Debian and Ubuntu before ## 1. Download")
	}
	brewSection := content[brewIdx:debIdx]
	for _, want := range []string{
		"brew install cy130rg/tap/sudoify",
		"brew upgrade sudoify",
		"brew uninstall sudoify",
	} {
		if !strings.Contains(brewSection, want) {
			return fmt.Errorf("docs/install.md ## Homebrew missing %q", want)
		}
	}
	debSection := content[debIdx:dlIdx]
	for _, want := range []string{
		"https://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/sudoify_ARCH.deb",
		"sudo apt install ./sudoify_ARCH.deb",
		"An update is the same two lines with the new version.",
		"sudo apt remove sudoify",
		"Choose one way: with two, the copy that comes first in your `PATH` runs.",
	} {
		if !strings.Contains(debSection, want) {
			return fmt.Errorf("docs/install.md ## Debian and Ubuntu missing %q", want)
		}
	}

	relIdx := strings.Index(content, "## Releasing")
	if relIdx < 0 {
		return errors.New("docs/install.md missing ## Releasing section")
	}
	step4Idx := strings.Index(content[relIdx:], "4. Publish")
	if step4Idx < 0 {
		return errors.New("docs/install.md missing Releasing step 4")
	}
	step4 := content[relIdx+step4Idx:]
	if end := strings.Index(step4, "\n\n"); end >= 0 {
		step4 = step4[:end]
	}
	for _, pkg := range []string{"sudoify_amd64.deb", "sudoify_arm64.deb"} {
		if !strings.Contains(step4, pkg) {
			return fmt.Errorf("docs/install.md Releasing step 4 missing %q", pkg)
		}
	}
	return nil
}

func checkMarkdownLinks(root, page, content string, inArchive map[string]bool) error {
	inFence := false
	var fenceCh rune
	fenceLen := 0
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		var toggled bool
		inFence, fenceCh, fenceLen, toggled = updateFenceState(line, inFence, fenceCh, fenceLen)
		if toggled || inFence {
			continue
		}
		for _, m := range mdLinkRe.FindAllStringSubmatch(line, -1) {
			dest := m[1]
			if strings.Contains(dest, "://") || strings.HasPrefix(dest, "mailto:") {
				continue
			}
			pathPart, fragment, hasFragment := strings.Cut(dest, "#")
			var resolved string
			if pathPart == "" {
				if !hasFragment || fragment == "" {
					return fmt.Errorf("%s: empty anchor link %q", page, dest)
				}
				resolved = page
			} else {
				if strings.HasPrefix(pathPart, "/") {
					return fmt.Errorf("%s: absolute relative link %q is not allowed", page, dest)
				}
				resolved = filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(page), pathPart)))
				if resolved == ".." || strings.HasPrefix(resolved, "../") {
					return fmt.Errorf("%s: link %q escapes repository root", page, dest)
				}
				if strings.HasPrefix(page, "docs/") {
					if !inArchive[resolved] {
						return fmt.Errorf("%s: relative link %q resolves to %q, which is not in the archive", page, dest, resolved)
					}
				} else {
					f, err := openRegular(root, resolved)
					if err != nil {
						return fmt.Errorf("%s: relative link %q resolves to %q, which is not a regular file in the repository: %w", page, dest, resolved, err)
					}
					_ = f.Close()
				}
			}
			if hasFragment {
				if fragment == "" {
					return fmt.Errorf("%s: link %q has empty heading fragment", page, dest)
				}
				targetBytes, err := readRegularFile(root, resolved)
				if err != nil {
					return fmt.Errorf("%s: read link target %q for %q: %w", page, resolved, dest, err)
				}
				if !headingSlugs(string(targetBytes))[fragment] {
					return fmt.Errorf("%s: link %q references missing heading %q in %s", page, dest, fragment, resolved)
				}
			}
		}
	}
	return nil
}

func checkThirdPartyLicenses(content, modVer string, goLicense, goPatents []byte) error {
	rest, ok := strings.CutPrefix(content, thirdPartyIntro)
	if !ok {
		return errors.New("THIRD_PARTY_LICENSES missing required opening sentence")
	}
	licHeading := "\n=== Go " + modVer + " LICENSE ===\n\n"
	rest, ok = strings.CutPrefix(rest, licHeading)
	if !ok {
		return fmt.Errorf("THIRD_PARTY_LICENSES missing heading %q", strings.TrimSpace(licHeading))
	}
	rest, ok = strings.CutPrefix(rest, string(goLicense))
	if !ok {
		return errors.New("THIRD_PARTY_LICENSES LICENSE text does not match GOROOT/LICENSE word for word")
	}
	patHeading := "\n=== Go " + modVer + " PATENTS ===\n\n"
	rest, ok = strings.CutPrefix(rest, patHeading)
	if !ok {
		return fmt.Errorf("THIRD_PARTY_LICENSES missing heading %q", strings.TrimSpace(patHeading))
	}
	rest, ok = strings.CutPrefix(rest, string(goPatents))
	if !ok {
		return errors.New("THIRD_PARTY_LICENSES PATENTS text does not match GOROOT/PATENTS word for word")
	}
	if rest != "" {
		return fmt.Errorf("THIRD_PARTY_LICENSES has unexpected trailing content (%d bytes)", len(rest))
	}
	return nil
}

func checkReadmeThirdPartyLine(readme string) error {
	trimmed := strings.TrimSuffix(readme, "\n")
	lines := strings.Split(trimmed, "\n")
	last := lines[len(lines)-1]
	if last != wantReadmeThirdPartyLine {
		return fmt.Errorf("README.md last line = %q, want %q", last, wantReadmeThirdPartyLine)
	}
	return nil
}

func TestThirdPartyLicenses(t *testing.T) {
	root := repoRoot(t)

	tpBytes, err := os.ReadFile(filepath.Join(root, "THIRD_PARTY_LICENSES"))
	if err != nil {
		t.Fatalf("ReadFile THIRD_PARTY_LICENSES: %v", err)
	}
	modBytes, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("ReadFile go.mod: %v", err)
	}
	modVer, err := parseGoModVersion(modBytes)
	if err != nil {
		t.Fatalf("parseGoModVersion: %v", err)
	}

	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Dir = root
	cmd.Env = replaceEnv(os.Environ(), baseGoEnv())
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	goroot := strings.TrimSpace(string(out))
	if goroot == "" {
		t.Fatal("go env GOROOT returned empty path")
	}

	goLicense, err := os.ReadFile(filepath.Join(goroot, "LICENSE"))
	if err != nil {
		t.Fatalf("ReadFile GOROOT/LICENSE: %v", err)
	}
	goPatents, err := os.ReadFile(filepath.Join(goroot, "PATENTS"))
	if err != nil {
		t.Fatalf("ReadFile GOROOT/PATENTS: %v", err)
	}

	if err := checkThirdPartyLicenses(string(tpBytes), modVer, goLicense, goPatents); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveDocsLinksAndLicenseNotice(t *testing.T) {
	root := repoRoot(t)

	licenseBytes, err := os.ReadFile(filepath.Join(root, "LICENSE"))
	if err != nil {
		t.Fatalf("ReadFile LICENSE: %v", err)
	}
	if got := sha256Hex(licenseBytes); got != wantLicenseSHA256 {
		t.Fatalf("LICENSE sha256 = %s, want %s", got, wantLicenseSHA256)
	}

	noticeBytes, err := os.ReadFile(filepath.Join(root, "NOTICE"))
	if err != nil {
		t.Fatalf("ReadFile NOTICE: %v", err)
	}
	wantNotice := "sudoify\nCopyright 2026 Carson Day\n"
	if string(noticeBytes) != wantNotice {
		t.Fatalf("NOTICE = %q, want %q", string(noticeBytes), wantNotice)
	}

	inArchive := map[string]bool{
		"sudoify":              true,
		"install.sh":           true,
		"README.md":            true,
		"LICENSE":              true,
		"NOTICE":               true,
		"THIRD_PARTY_LICENSES": true,
	}
	for _, p := range docPages {
		inArchive[p] = true
	}

	pages := append([]string{"README.md"}, docPages...)
	for _, page := range pages {
		data, err := os.ReadFile(filepath.Join(root, page))
		if err != nil {
			t.Fatalf("ReadFile %s: %v", page, err)
		}
		content := string(data)
		if err := checkNoPlaceholders(page, content); err != nil {
			t.Fatal(err)
		}
		if err := checkMarkdownLinks(root, page, content, inArchive); err != nil {
			t.Fatal(err)
		}
	}

	readmeBytes, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatalf("ReadFile README.md: %v", err)
	}
	if err := checkReadmeInstallSection(string(readmeBytes)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(readmeBytes), "v0.1.0") {
		t.Fatal("README.md must not contain v0.1.0")
	}
	if err := checkReadmeThirdPartyLine(string(readmeBytes)); err != nil {
		t.Fatal(err)
	}

	installDocBytes, err := os.ReadFile(filepath.Join(root, "docs", "install.md"))
	if err != nil {
		t.Fatalf("ReadFile docs/install.md: %v", err)
	}
	if err := checkInstallDoc(string(installDocBytes)); err != nil {
		t.Fatal(err)
	}

	archBytes, err := os.ReadFile(filepath.Join(root, "docs", "ARCHITECTURE.md"))
	if err != nil {
		t.Fatalf("ReadFile docs/ARCHITECTURE.md: %v", err)
	}
	if !strings.Contains(string(archBytes), "`THIRD_PARTY_LICENSES`") {
		t.Fatal("docs/ARCHITECTURE.md missing THIRD_PARTY_LICENSES in archive listing")
	}
	for _, pkg := range []string{"sudoify_amd64.deb", "sudoify_arm64.deb"} {
		if !strings.Contains(string(archBytes), pkg) {
			t.Fatalf("docs/ARCHITECTURE.md missing %s in scripts/release row", pkg)
		}
	}
	docGoBytes, err := os.ReadFile(filepath.Join(root, "scripts", "release", "doc.go"))
	if err != nil {
		t.Fatalf("ReadFile scripts/release/doc.go: %v", err)
	}
	if !strings.Contains(string(docGoBytes), "THIRD_PARTY_LICENSES") {
		t.Fatal("scripts/release/doc.go missing THIRD_PARTY_LICENSES in archive listing")
	}
	for _, pkg := range []string{"sudoify_amd64.deb", "sudoify_arm64.deb"} {
		if !strings.Contains(string(docGoBytes), pkg) {
			t.Fatalf("scripts/release/doc.go missing %s", pkg)
		}
	}

	guideBytes, err := os.ReadFile(filepath.Join(root, "docs", "guide.md"))
	if err != nil {
		t.Fatalf("ReadFile docs/guide.md: %v", err)
	}
	aiDocBytes, err := os.ReadFile(filepath.Join(root, "docs", "for-your-ai.md"))
	if err != nil {
		t.Fatalf("ReadFile docs/for-your-ai.md: %v", err)
	}

	quotedLine := ""
	for _, line := range strings.Split(string(aiDocBytes), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "> When a step needs ") {
			quotedLine = strings.TrimSpace(line)
			break
		}
	}
	if quotedLine == "" {
		t.Fatal("docs/for-your-ai.md missing quoted instruction line")
	}
	if !strings.HasSuffix(quotedLine, wantQuotedAISuffix) {
		t.Fatalf("quoted instruction line = %q, want suffix %q", quotedLine, wantQuotedAISuffix)
	}
	if !strings.Contains(string(readmeBytes), quotedLine) {
		t.Fatalf("README.md missing exact quoted line from docs/for-your-ai.md:\n%s", quotedLine)
	}
	if !strings.Contains(string(guideBytes), quotedLine) {
		t.Fatalf("docs/guide.md missing exact quoted line from docs/for-your-ai.md:\n%s", quotedLine)
	}
	if !strings.Contains(string(guideBytes), wantGuideNote) {
		t.Fatalf("docs/guide.md missing GUIDE note:\n%s", wantGuideNote)
	}
	if !strings.Contains(string(aiDocBytes), wantGuideNote) {
		t.Fatalf("docs/for-your-ai.md missing GUIDE note:\n%s", wantGuideNote)
	}
}

func TestDocChecksCatchFailures(t *testing.T) {
	t.Run("placeholders", func(t *testing.T) {
		for _, ph := range forbiddenPlaceholders {
			if err := checkNoPlaceholders("README.md", "see "+ph); err == nil {
				t.Fatalf("expected error for placeholder %s", ph)
			}
		}
	})

	t.Run("readme install section", func(t *testing.T) {
		valid := "# sudoify\n\n## Install\n\n" + wantReadmeInstallBlock + "\n\n" + wantReadmeGuideTable + "\n\n## Use\n\nv0.2.0\n"
		cases := []struct {
			name    string
			content string
			wantErr bool
		}{
			{
				name:    "valid without hardcoded version",
				content: valid,
				wantErr: false,
			},
			{
				name:    "use before install",
				content: "# sudoify\n\n## Use\n\n## Install\n\n" + wantReadmeInstallBlock + "\n\n" + wantReadmeGuideTable + "\n",
				wantErr: true,
			},
			{
				name:    "missing install section",
				content: "# sudoify\n\nText only.\n",
				wantErr: true,
			},
			{
				name:    "hardcoded version in install section",
				content: "# sudoify\n\n## Install\n\n" + wantReadmeInstallBlock + "\nv0.1.0\n\n" + wantReadmeGuideTable + "\n",
				wantErr: true,
			},
			{
				name:    "placeholder version in install section",
				content: "# sudoify\n\n## Install\n\n" + wantReadmeInstallBlock + "\nvX.Y.Z\n\n" + wantReadmeGuideTable + "\n",
				wantErr: true,
			},
			{
				name:    "missing install block",
				content: "# sudoify\n\n## Install\n\n" + wantReadmeGuideTable + "\n",
				wantErr: true,
			},
			{
				name:    "missing GUIDE table",
				content: "# sudoify\n\n## Install\n\n" + wantReadmeInstallBlock + "\n",
				wantErr: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := checkReadmeInstallSection(tc.content)
				if (err != nil) != tc.wantErr {
					t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
				}
			})
		}
	})

	t.Run("install doc", func(t *testing.T) {
		validInstallDoc := "# Installing sudoify\n\nInstall without root begins at \"1. Download\".\n\n## Homebrew\n\nbrew install cy130rg/tap/sudoify\nbrew upgrade sudoify\nbrew uninstall sudoify\n\n## Debian and Ubuntu\n\nhttps://github.com/Cy130rg/sudoify/releases/download/vX.Y.Z/sudoify_ARCH.deb\nsudo apt install ./sudoify_ARCH.deb\nAn update is the same two lines with the new version.\nsudo apt remove sudoify\n\nChoose one way: with two, the copy that comes first in your `PATH` runs.\n\n## 1. Download\n\n## Releasing\n\n4. Publish the archives, `sudoify_amd64.deb`, `sudoify_arm64.deb`.\n"
		cases := []struct {
			name    string
			content string
			wantErr bool
		}{
			{
				name:    "valid install doc",
				content: validInstallDoc,
				wantErr: false,
			},
			{
				name:    "missing 1. Download in first sentence",
				content: strings.Replace(validInstallDoc, "\"1. Download\"", "later", 1),
				wantErr: true,
			},
			{
				name:    "missing choose one way sentence",
				content: strings.Replace(validInstallDoc, "Choose one way: with two, the copy that comes first in your `PATH` runs.", "", 1),
				wantErr: true,
			},
			{
				name:    "missing arm64 deb in releasing step 4",
				content: strings.Replace(validInstallDoc, "`sudoify_arm64.deb`", "", 1),
				wantErr: true,
			},
			{
				name: "homebrew command moved into debian section",
				content: strings.Replace(
					strings.Replace(validInstallDoc, "brew upgrade sudoify\n", "", 1),
					"sudo apt remove sudoify\n",
					"sudo apt remove sudoify\nbrew upgrade sudoify\n",
					1,
				),
				wantErr: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := checkInstallDoc(tc.content)
				if (err != nil) != tc.wantErr {
					t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
				}
			})
		}
	})

	t.Run("markdown links and anchors", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "OTHER.md"), []byte("# Other\n\n## Real\n\n```sh\n## Fake\n```\n"), 0o644); err != nil {
			t.Fatalf("WriteFile OTHER.md: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("# Guide\n\n## Real\n"), 0o644); err != nil {
			t.Fatalf("WriteFile docs/guide.md: %v", err)
		}
		inArchive := map[string]bool{
			"README.md":     true,
			"docs/guide.md": true,
		}

		cases := []struct {
			name    string
			page    string
			content string
			wantErr bool
		}{
			{
				name:    "doc link to non-archive repo file fails",
				page:    "docs/guide.md",
				content: "[other](../OTHER.md)\n",
				wantErr: true,
			},
			{
				name:    "readme link to missing file fails",
				page:    "README.md",
				content: "[missing](docs/missing.md)\n",
				wantErr: true,
			},
			{
				name:    "readme link to repo file with valid heading passes",
				page:    "README.md",
				content: "[other](OTHER.md#real)\n",
				wantErr: false,
			},
			{
				name:    "bad heading anchor in another file fails",
				page:    "README.md",
				content: "[bad](docs/guide.md#missing)\n",
				wantErr: true,
			},
			{
				name:    "bad heading anchor in same file fails",
				page:    "docs/guide.md",
				content: "# Guide\n\n[self](#missing)\n",
				wantErr: true,
			},
			{
				name:    "empty fragment fails",
				page:    "README.md",
				content: "[empty](OTHER.md#)\n",
				wantErr: true,
			},
			{
				name:    "heading inside fenced code block ignored",
				page:    "README.md",
				content: "[fake](OTHER.md#fake)\n",
				wantErr: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := checkMarkdownLinks(dir, tc.page, tc.content, inArchive)
				if (err != nil) != tc.wantErr {
					t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
				}
			})
		}
	})

	t.Run("third party licenses", func(t *testing.T) {
		lic := []byte("license text\n")
		pat := []byte("patents text\n")
		valid := thirdPartyIntro + "\n=== Go 1.27.5 LICENSE ===\n\n" + string(lic) + "\n=== Go 1.27.5 PATENTS ===\n\n" + string(pat)

		cases := []struct {
			name    string
			content string
			modVer  string
			wantErr bool
		}{
			{
				name:    "valid file",
				content: valid,
				modVer:  "1.27.5",
				wantErr: false,
			},
			{
				name:    "wrong intro line",
				content: "Wrong intro.\n\n=== Go 1.27.5 LICENSE ===\n\n" + string(lic) + "\n=== Go 1.27.5 PATENTS ===\n\n" + string(pat),
				modVer:  "1.27.5",
				wantErr: true,
			},
			{
				name:    "mismatched Go version",
				content: valid,
				modVer:  "1.99.0",
				wantErr: true,
			},
			{
				name:    "partial Go version prefix",
				content: valid,
				modVer:  "1.27",
				wantErr: true,
			},
			{
				name:    "altered LICENSE text",
				content: thirdPartyIntro + "\n=== Go 1.27.5 LICENSE ===\n\naltered text\n\n=== Go 1.27.5 PATENTS ===\n\n" + string(pat),
				modVer:  "1.27.5",
				wantErr: true,
			},
			{
				name:    "altered PATENTS text",
				content: thirdPartyIntro + "\n=== Go 1.27.5 LICENSE ===\n\n" + string(lic) + "\n=== Go 1.27.5 PATENTS ===\n\naltered patents\n",
				modVer:  "1.27.5",
				wantErr: true,
			},
			{
				name:    "trailing extra text",
				content: valid + "\nextra\n",
				modVer:  "1.27.5",
				wantErr: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := checkThirdPartyLicenses(tc.content, tc.modVer, lic, pat)
				if (err != nil) != tc.wantErr {
					t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
				}
			})
		}
	})

	t.Run("readme third party line", func(t *testing.T) {
		cases := []struct {
			name    string
			content string
			wantErr bool
		}{
			{
				name:    "valid last line",
				content: "header\n\n" + wantReadmeThirdPartyLine + "\n",
				wantErr: false,
			},
			{
				name:    "missing line",
				content: "header\n",
				wantErr: true,
			},
			{
				name:    "line not last",
				content: wantReadmeThirdPartyLine + "\n\ntrailing\n",
				wantErr: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := checkReadmeThirdPartyLine(tc.content)
				if (err != nil) != tc.wantErr {
					t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
				}
			})
		}
	})
}
