package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// After an install into a folder that isn't on the PATH, the script must print a line that makes
// the shell find gorun, both now and in the next terminal.
func TestInstallScriptPathHint(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the install script is for Linux and macOS")
	}
	script, err := os.ReadFile("../scripts/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	hint := regexp.MustCompile(`(?ms)^path_hint\(\) \{.*?^\}`).Find(script)
	if hint == nil {
		t.Fatal("path_hint not found in install.sh")
	}
	for _, c := range []struct{ shell, os, rc string }{
		{"/bin/bash", "linux", ".bashrc"},
		{"/bin/bash", "darwin", ".bash_profile"},
		{"/bin/zsh", "darwin", ".zshrc"},
		{"", "linux", ".profile"},
	} {
		home := t.TempDir()
		bin := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, "gorun"), []byte("#!/bin/sh\necho found\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		sh := func(path, src string) string {
			cmd := exec.Command("sh", "-c", src)
			cmd.Env = []string{"HOME=" + home, "PATH=" + path, "SHELL=" + c.shell, "OS=" + c.os, "INSTALL_DIR=" + bin}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s on %s: %v\n%s", c.shell, c.os, err, out)
			}
			return string(out)
		}
		out := sh("/usr/bin:/bin", string(hint)+"\npath_hint")
		var fix string
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "  ") {
				fix = strings.TrimSpace(l)
			}
		}
		if got := sh("/usr/bin:/bin", fix+"\ngorun"); got != "found\n" {
			t.Errorf("%s on %s: pasting %q doesn't make gorun work: %s", c.shell, c.os, fix, got)
		}
		if got := sh("/usr/bin:/bin", ". ~/"+c.rc+"\ngorun"); got != "found\n" {
			t.Errorf("%s on %s: a new terminal doesn't find gorun: %s", c.shell, c.os, got)
		}
		if out := sh("/usr/bin:/bin:"+bin, string(hint)+"\npath_hint"); strings.Contains(out, "export") {
			t.Errorf("%s on %s: a hint where none is needed:\n%s", c.shell, c.os, out)
		}
	}
}
