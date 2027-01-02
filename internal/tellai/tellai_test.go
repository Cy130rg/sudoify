package tellai

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
}

func mustWriteFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	mustMkdirAll(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

func TestFilesDiscovery(t *testing.T) {
	if got := Files(""); got != nil {
		t.Fatalf("Files(\"\") = %v, want nil", got)
	}

	emptyHome := t.TempDir()
	if got := Files(emptyHome); got != nil {
		t.Fatalf("Files(emptyHome) = %v, want nil", got)
	}

	home := t.TempDir()
	// .gemini alone without antigravity-cli must not be detected.
	mustMkdirAll(t, filepath.Join(home, ".gemini"))
	// A regular file named .claude must not be detected as a directory.
	mustWriteFile(t, filepath.Join(home, ".claude"), "not a dir", 0o600)
	if got := Files(home); got != nil {
		t.Fatalf("Files(no valid dirs) = %v, want nil", got)
	}

	home2 := t.TempDir()
	mustMkdirAll(t, filepath.Join(home2, ".claude"))
	mustMkdirAll(t, filepath.Join(home2, ".gemini", "antigravity-cli"))
	mustMkdirAll(t, filepath.Join(home2, ".grok"))

	wantAll := []string{
		filepath.Join(home2, ".claude", "CLAUDE.md"),
		filepath.Join(home2, ".gemini", "GEMINI.md"),
		filepath.Join(home2, ".grok", "AGENTS.md"),
	}
	if got := Files(home2); !reflect.DeepEqual(got, wantAll) {
		t.Fatalf("Files(all missing) = %v, want %v", got, wantAll)
	}

	// Mentioning sudoify (any case) excludes the file.
	mustWriteFile(t, wantAll[0], "uses sudoify already\n", 0o600)
	mustWriteFile(t, wantAll[1], "uses Sudoify already\n", 0o600)
	mustWriteFile(t, wantAll[2], "other instructions", 0o600)
	if got := Files(home2); !reflect.DeepEqual(got, wantAll[2:]) {
		t.Fatalf("Files(two already told) = %v, want %v", got, wantAll[2:])
	}

	// A directory in place of CLAUDE.md is still returned so Append can report it.
	if err := os.Remove(wantAll[0]); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	mustMkdirAll(t, wantAll[0])
	wantWithDir := []string{wantAll[0], wantAll[2]}
	if got := Files(home2); !reflect.DeepEqual(got, wantWithDir) {
		t.Fatalf("Files(dir in place) = %v, want %v", got, wantWithDir)
	}
}

func TestGuideAndProgramPath(t *testing.T) {
	t.Run("local lib layout", func(t *testing.T) {
		home := t.TempDir()
		libDir := filepath.Join(home, ".local", "lib", "sudoify")
		verDir := filepath.Join(libDir, "v0.5.0")
		exe := filepath.Join(verDir, "sudoify")
		verGuide := filepath.Join(verDir, "docs", "for-your-ai.md")
		mustWriteFile(t, exe, "#!/bin/sh\n", 0o755)
		mustWriteFile(t, verGuide, "guide", 0o644)

		if err := os.Symlink("v0.5.0", filepath.Join(libDir, "current")); err != nil {
			t.Fatalf("Symlink current: %v", err)
		}
		if err := os.Symlink("current/docs", filepath.Join(libDir, "docs")); err != nil {
			t.Fatalf("Symlink docs: %v", err)
		}
		binLink := filepath.Join(home, ".local", "bin", "sudoify")
		mustMkdirAll(t, filepath.Dir(binLink))
		if err := os.Symlink("../lib/sudoify/current/sudoify", binLink); err != nil {
			t.Fatalf("Symlink bin: %v", err)
		}

		want := filepath.Join(libDir, "docs", "for-your-ai.md")
		prog := ProgramPath("sudoify", filepath.Dir(binLink))
		if prog != binLink {
			t.Fatalf("ProgramPath = %q, want %q", prog, binLink)
		}
		uncleanedPath := filepath.Dir(binLink) + string(os.PathSeparator) + "."
		if got := ProgramPath("sudoify", uncleanedPath); got != binLink {
			t.Fatalf("ProgramPath(uncleaned) = %q, want %q", got, binLink)
		}
		if got := Guide(home, prog); got != want {
			t.Fatalf("Guide = %q, want %q", got, want)
		}
		gotText := Text(want)
		if !strings.Contains(gotText, "How to use it well: `"+want+"`.") {
			t.Fatalf("Text missing guide sentence: %q", gotText)
		}
	})

	t.Run("homebrew layout preserves link", func(t *testing.T) {
		home := t.TempDir()
		brew := t.TempDir()
		cellarExe := filepath.Join(brew, "Cellar", "sudoify", "0.5.0", "bin", "sudoify")
		cellarGuide := filepath.Join(brew, "Cellar", "sudoify", "0.5.0", "share", "sudoify", "docs", "for-your-ai.md")
		mustWriteFile(t, cellarExe, "#!/bin/sh\n", 0o755)
		mustWriteFile(t, cellarGuide, "guide", 0o644)

		binLink := filepath.Join(brew, "bin", "sudoify")
		shareLink := filepath.Join(brew, "share", "sudoify")
		mustMkdirAll(t, filepath.Dir(binLink))
		mustMkdirAll(t, filepath.Dir(shareLink))
		if err := os.Symlink("../Cellar/sudoify/0.5.0/bin/sudoify", binLink); err != nil {
			t.Fatalf("Symlink bin: %v", err)
		}
		if err := os.Symlink("../Cellar/sudoify/0.5.0/share/sudoify", shareLink); err != nil {
			t.Fatalf("Symlink share: %v", err)
		}

		want := filepath.Join(brew, "share", "sudoify", "docs", "for-your-ai.md")
		prog := ProgramPath("sudoify", filepath.Dir(binLink))
		if prog != binLink {
			t.Fatalf("ProgramPath = %q, want %q", prog, binLink)
		}
		if got := Guide(home, prog); got != want {
			t.Fatalf("Guide = %q, want %q", got, want)
		}
	})

	t.Run("neither layout", func(t *testing.T) {
		home := t.TempDir()
		exe := filepath.Join(t.TempDir(), "bin", "sudoify")
		mustWriteFile(t, exe, "#!/bin/sh\n", 0o755)

		if got := Guide(home, exe); got != "" {
			t.Fatalf("Guide = %q, want empty", got)
		}
		if got := Guide(home, ""); got != "" {
			t.Fatalf("Guide empty progPath = %q, want empty", got)
		}
		if strings.Contains(Text(""), "How to use it well:") {
			t.Fatalf("Text(\"\") must omit last sentence: %q", Text(""))
		}
	})

	t.Run("version folder fallback without local lib link", func(t *testing.T) {
		home := t.TempDir()
		standalone := filepath.Join(t.TempDir(), "sudoify-v0.5.0")
		exe := filepath.Join(standalone, "sudoify")
		guide := filepath.Join(standalone, "docs", "for-your-ai.md")
		mustWriteFile(t, exe, "#!/bin/sh\n", 0o755)
		mustWriteFile(t, guide, "guide", 0o644)

		prog := ProgramPath("sudoify", standalone)
		if prog != exe {
			t.Fatalf("ProgramPath = %q, want %q", prog, exe)
		}
		if got := Guide(home, prog); got != guide {
			t.Fatalf("Guide(home) = %q, want %q", got, guide)
		}
		if got := Guide("", prog); got != guide {
			t.Fatalf("Guide(empty home) = %q, want %q", got, guide)
		}
	})

	t.Run("ProgramPath skips directory, non-executable, and missing entries", func(t *testing.T) {
		dirWithSubdir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dirWithSubdir, "sudoify"), 0o755); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		dirWithNonExec := t.TempDir()
		mustWriteFile(t, filepath.Join(dirWithNonExec, "sudoify"), "not executable", 0o644)
		missingDir := filepath.Join(t.TempDir(), "missing")
		dirWithExec := t.TempDir()
		want := filepath.Join(dirWithExec, "sudoify")
		mustWriteFile(t, want, "#!/bin/sh\n", 0o755)

		sep := string(os.PathListSeparator)
		pathEnv := strings.Join([]string{dirWithSubdir, dirWithNonExec, missingDir, dirWithExec}, sep)
		if got := ProgramPath("sudoify", pathEnv); got != want {
			t.Fatalf("ProgramPath = %q, want %q", got, want)
		}
		if got := ProgramPath("", dirWithExec); got != "" {
			t.Fatalf("ProgramPath(empty argv0) = %q, want empty", got)
		}
		onlyBad := strings.Join([]string{dirWithSubdir, dirWithNonExec, missingDir}, sep)
		if got := ProgramPath("sudoify", onlyBad); got != "" {
			t.Fatalf("ProgramPath(only bad entries) = %q, want empty", got)
		}
	})

	t.Run("ProgramPath with path separator in argv0", func(t *testing.T) {
		home := t.TempDir()
		brew := t.TempDir()
		cellarExe := filepath.Join(brew, "Cellar", "sudoify", "0.5.0", "bin", "sudoify")
		cellarGuide := filepath.Join(brew, "Cellar", "sudoify", "0.5.0", "share", "sudoify", "docs", "for-your-ai.md")
		mustWriteFile(t, cellarExe, "#!/bin/sh\n", 0o755)
		mustWriteFile(t, cellarGuide, "guide", 0o644)

		binLink := filepath.Join(brew, "bin", "sudoify")
		shareLink := filepath.Join(brew, "share", "sudoify")
		mustMkdirAll(t, filepath.Dir(binLink))
		mustMkdirAll(t, filepath.Dir(shareLink))
		if err := os.Symlink("../Cellar/sudoify/0.5.0/bin/sudoify", binLink); err != nil {
			t.Fatalf("Symlink bin: %v", err)
		}
		if err := os.Symlink("../Cellar/sudoify/0.5.0/share/sudoify", shareLink); err != nil {
			t.Fatalf("Symlink share: %v", err)
		}

		uncleanedArgv0 := filepath.Join(brew, "bin") + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "bin" + string(os.PathSeparator) + "sudoify"
		progAbs := ProgramPath(uncleanedArgv0, "")
		if progAbs != binLink {
			t.Fatalf("ProgramPath(%q) = %q, want %q", uncleanedArgv0, progAbs, binLink)
		}
		wantGuide := filepath.Join(brew, "share", "sudoify", "docs", "for-your-ai.md")
		if got := Guide(home, progAbs); got != wantGuide {
			t.Fatalf("Guide(%q) = %q, want %q", progAbs, got, wantGuide)
		}

		orig, err := os.Getwd()
		if err != nil {
			t.Fatalf("Getwd: %v", err)
		}
		t.Cleanup(func() { _ = os.Chdir(orig) })

		root := t.TempDir()
		mustWriteFile(t, filepath.Join(root, "sudoify"), "#!/bin/sh\n", 0o755)
		mustWriteFile(t, filepath.Join(root, "docs", "for-your-ai.md"), "guide", 0o644)
		mustWriteFile(t, filepath.Join(root, "relbin", "sudoify"), "#!/bin/sh\n", 0o755)
		mustWriteFile(t, filepath.Join(root, "share", "sudoify", "docs", "for-your-ai.md"), "guide", 0o644)
		if err := os.Chdir(root); err != nil {
			t.Fatalf("Chdir: %v", err)
		}

		for _, relArgv0 := range []string{
			"." + string(os.PathSeparator) + "sudoify",
			filepath.Join("relbin", "sudoify"),
		} {
			got := ProgramPath(relArgv0, filepath.Dir(binLink))
			if filepath.IsAbs(got) || got != relArgv0 {
				t.Fatalf("ProgramPath(%q) = %q, want relative %q", relArgv0, got, relArgv0)
			}
			if g := Guide(home, got); g != "" {
				t.Fatalf("Guide(%q) = %q, want empty", got, g)
			}
		}
	})

	t.Run("relative PATH entry returns relative path and empty guide", func(t *testing.T) {
		orig, err := os.Getwd()
		if err != nil {
			t.Fatalf("Getwd: %v", err)
		}
		t.Cleanup(func() { _ = os.Chdir(orig) })

		root := t.TempDir()
		mustWriteFile(t, filepath.Join(root, "relbin", "sudoify"), "#!/bin/sh\n", 0o755)
		mustWriteFile(t, filepath.Join(root, "share", "sudoify", "docs", "for-your-ai.md"), "guide", 0o644)

		absDir := filepath.Join(t.TempDir(), "bin")
		mustWriteFile(t, filepath.Join(absDir, "sudoify"), "#!/bin/sh\n", 0o755)
		mustWriteFile(t, filepath.Join(filepath.Dir(absDir), "share", "sudoify", "docs", "for-your-ai.md"), "guide", 0o644)

		if err := os.Chdir(root); err != nil {
			t.Fatalf("Chdir: %v", err)
		}

		prog := ProgramPath("sudoify", "relbin"+string(os.PathListSeparator)+absDir)
		if filepath.IsAbs(prog) || prog != filepath.Join("relbin", "sudoify") {
			t.Fatalf("ProgramPath(relbin) = %q, want relative relbin/sudoify", prog)
		}
		if got := Guide(root, prog); got != "" {
			t.Fatalf("Guide(relative progPath) = %q, want empty", got)
		}

		// Empty PATH segment means current directory (relative).
		mustWriteFile(t, filepath.Join(root, "sudoify"), "#!/bin/sh\n", 0o755)
		mustWriteFile(t, filepath.Join(root, "docs", "for-your-ai.md"), "guide", 0o644)
		progDot := ProgramPath("sudoify", string(os.PathListSeparator)+absDir)
		if filepath.IsAbs(progDot) || progDot != "sudoify" {
			t.Fatalf("ProgramPath(empty entry) = %q, want relative sudoify", progDot)
		}
		if got := Guide(root, progDot); got != "" {
			t.Fatalf("Guide(empty entry) = %q, want empty", got)
		}
	})
}

func TestAppend(t *testing.T) {
	line := Text("")

	t.Run("creates missing file with mode 0600", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "AGENTS.md")
		if err := Append(path, line); err != nil {
			t.Fatalf("Append: %v", err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Fatalf("mode = %04o, want 0600", got)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(got) != line+"\n" {
			t.Fatalf("content = %q, want %q", string(got), line+"\n")
		}
	})

	t.Run("preserves bytes with trailing newline", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "CLAUDE.md")
		before := "# Rules\r\nkeep bytes\x00exact\n"
		mustWriteFile(t, path, before, 0o644)
		if err := Append(path, line); err != nil {
			t.Fatalf("Append: %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		want := before + line + "\n"
		if string(got) != want {
			t.Fatalf("content = %q, want %q", string(got), want)
		}
	})

	t.Run("preserves bytes without trailing newline", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "GEMINI.md")
		before := "# Rules\r\nno final newline"
		mustWriteFile(t, path, before, 0o644)
		if err := Append(path, line); err != nil {
			t.Fatalf("Append: %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		want := before + "\n" + line + "\n"
		if string(got) != want {
			t.Fatalf("content = %q, want %q", string(got), want)
		}
	})

	t.Run("follows symlink and keeps it a symlink", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "repo-CLAUDE.md")
		link := filepath.Join(dir, "CLAUDE.md")
		before := "original"
		mustWriteFile(t, target, before, 0o600)
		if err := os.Symlink(target, link); err != nil {
			t.Fatalf("Symlink: %v", err)
		}
		if err := Append(link, line); err != nil {
			t.Fatalf("Append: %v", err)
		}
		lfi, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("Lstat: %v", err)
		}
		if lfi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("link was replaced by non-symlink: %v", lfi.Mode())
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(got) != before+"\n"+line+"\n" {
			t.Fatalf("target content = %q, want %q", string(got), before+"\n"+line+"\n")
		}
	})

	t.Run("refuses directory and read-only file", func(t *testing.T) {
		dirPath := filepath.Join(t.TempDir(), "CLAUDE.md")
		mustMkdirAll(t, dirPath)
		if err := Append(dirPath, line); err == nil {
			t.Fatal("Append(dir) = nil, want error")
		}

		roPath := filepath.Join(t.TempDir(), "GEMINI.md")
		mustWriteFile(t, roPath, "unchanged", 0o444)
		t.Cleanup(func() { _ = os.Chmod(roPath, 0o600) })
		if err := Append(roPath, line); err == nil {
			t.Fatal("Append(read-only) = nil, want error")
		}
		got, err := os.ReadFile(roPath)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(got) != "unchanged" {
			t.Fatalf("read-only file changed: %q", string(got))
		}
	})
}

func TestOfferResponsesAndFailures(t *testing.T) {
	acceptedInputs := []string{"\n", "\r\n", "y\n", "Y\n", "yes\n", "YES\n", "Yes\n"}
	for _, input := range acceptedInputs {
		home := t.TempDir()
		file := filepath.Join(home, ".claude", "CLAUDE.md")
		mustMkdirAll(t, filepath.Dir(file))

		var out, errOut bytes.Buffer
		ok := Offer(home, "", strings.NewReader(input), &out, &errOut)
		if !ok || errOut.Len() != 0 {
			t.Fatalf("input %q: ok=%v errOut=%q", input, ok, errOut.String())
		}
		if !strings.Contains(out.String(), `Added to "`+file+`".`) {
			t.Fatalf("input %q: out=%q missing Added line", input, out.String())
		}
		if !strings.Contains(out.String(), addedMsg) {
			t.Fatalf("input %q: out=%q missing session notice", input, out.String())
		}
	}

	declinedInputs := []string{"n\n", "N\n", "no\n", "other\n", "", "   "}
	for _, input := range declinedInputs {
		home := t.TempDir()
		file := filepath.Join(home, ".claude", "CLAUDE.md")
		mustMkdirAll(t, filepath.Dir(file))

		var out, errOut bytes.Buffer
		ok := Offer(home, "", strings.NewReader(input), &out, &errOut)
		if !ok || errOut.Len() != 0 {
			t.Fatalf("input %q: ok=%v errOut=%q", input, ok, errOut.String())
		}
		if !strings.Contains(out.String(), "Nothing was added.") {
			t.Fatalf("input %q: out=%q missing Nothing was added.", input, out.String())
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("input %q: file should not exist, err=%v", input, err)
		}
	}

	t.Run("partial failure reports error and continues", func(t *testing.T) {
		home := t.TempDir()
		badFile := filepath.Join(home, ".claude", "CLAUDE.md")
		goodFile := filepath.Join(home, ".grok", "AGENTS.md")
		secret := "TOP_SECRET_LINE"
		mustWriteFile(t, badFile, secret, 0o444)
		t.Cleanup(func() { _ = os.Chmod(badFile, 0o600) })
		mustMkdirAll(t, filepath.Dir(goodFile))

		var out, errOut bytes.Buffer
		ok := Offer(home, "", strings.NewReader("\n"), &out, &errOut)
		if ok {
			t.Fatal("Offer returned true on partial failure, want false")
		}
		if strings.Contains(out.String(), secret) || strings.Contains(errOut.String(), secret) {
			t.Fatalf("file contents leaked: out=%q errOut=%q", out.String(), errOut.String())
		}
		if !strings.Contains(errOut.String(), `Couldn't add to "`+badFile+`": `) || !strings.Contains(errOut.String(), "Put the text there yourself.") {
			t.Fatalf("unexpected errOut: %q", errOut.String())
		}
		if !strings.Contains(out.String(), `Added to "`+goodFile+`".`) || !strings.Contains(out.String(), addedMsg) {
			t.Fatalf("unexpected out: %q", out.String())
		}
	})

	t.Run("total failure omits session notice", func(t *testing.T) {
		home := t.TempDir()
		badFile := filepath.Join(home, ".claude", "CLAUDE.md")
		mustMkdirAll(t, badFile)

		var out, errOut bytes.Buffer
		ok := Offer(home, "", strings.NewReader("y\n"), &out, &errOut)
		if ok {
			t.Fatal("Offer returned true on total failure, want false")
		}
		if strings.Contains(out.String(), addedMsg) {
			t.Fatalf("session notice printed despite no file added: %q", out.String())
		}
		if !strings.Contains(errOut.String(), `Couldn't add to "`+badFile+`": is a directory. Put the text there yourself.`) {
			t.Fatalf("unexpected errOut: %q", errOut.String())
		}
	})
}

func TestOfferNonTerminalDoesNotWaitOrDiscard(t *testing.T) {
	t.Cleanup(func() { afterDiscard = nil })
	afterDiscard = func() {
		t.Fatal("afterDiscard must not run for non-terminal input")
	}

	t.Run("strings reader", func(t *testing.T) {
		home := t.TempDir()
		file := filepath.Join(home, ".claude", "CLAUDE.md")
		mustMkdirAll(t, filepath.Dir(file))

		var out, errOut bytes.Buffer
		start := time.Now()
		ok := Offer(home, "", strings.NewReader("\n"), &out, &errOut)
		if elapsed := time.Since(start); elapsed >= 400*time.Millisecond {
			t.Fatalf("non-terminal Offer waited %v", elapsed)
		}
		if !ok || errOut.Len() != 0 {
			t.Fatalf("ok=%v errOut=%q", ok, errOut.String())
		}
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("expected file to be created: %v", err)
		}
	})

	t.Run("pipe", func(t *testing.T) {
		home := t.TempDir()
		file := filepath.Join(home, ".claude", "CLAUDE.md")
		mustMkdirAll(t, filepath.Dir(file))

		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		defer r.Close()
		if _, err := w.WriteString("\n"); err != nil {
			_ = w.Close()
			t.Fatalf("WriteString: %v", err)
		}
		_ = w.Close()

		var out, errOut bytes.Buffer
		start := time.Now()
		ok := Offer(home, "", r, &out, &errOut)
		if elapsed := time.Since(start); elapsed >= 400*time.Millisecond {
			t.Fatalf("pipe Offer waited %v", elapsed)
		}
		if !ok || errOut.Len() != 0 {
			t.Fatalf("ok=%v errOut=%q", ok, errOut.String())
		}
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("expected file to be created: %v", err)
		}
	})

	t.Run("regular file", func(t *testing.T) {
		home := t.TempDir()
		file := filepath.Join(home, ".claude", "CLAUDE.md")
		mustMkdirAll(t, filepath.Dir(file))

		in, err := os.CreateTemp(t.TempDir(), "in-*")
		if err != nil {
			t.Fatalf("CreateTemp: %v", err)
		}
		defer in.Close()
		if _, err := in.WriteString("\n"); err != nil {
			t.Fatalf("WriteString: %v", err)
		}
		if _, err := in.Seek(0, 0); err != nil {
			t.Fatalf("Seek: %v", err)
		}

		var out, errOut bytes.Buffer
		start := time.Now()
		ok := Offer(home, "", in, &out, &errOut)
		if elapsed := time.Since(start); elapsed >= 400*time.Millisecond {
			t.Fatalf("file Offer waited %v", elapsed)
		}
		if !ok || errOut.Len() != 0 {
			t.Fatalf("ok=%v errOut=%q", ok, errOut.String())
		}
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("expected file to be created: %v", err)
		}
	})
}

func TestFlushInputErrorDoesNotBlockRead(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer r.Close()
	if _, err := w.WriteString("y\n"); err != nil {
		_ = w.Close()
		t.Fatalf("WriteString: %v", err)
	}
	_ = w.Close()

	if err := flushInput(r); err == nil {
		t.Fatal("flushInput(pipe) = nil, want error")
	}
	if !accepted(r) {
		t.Fatal("accepted(r) = false after failed flushInput, want true")
	}
}
