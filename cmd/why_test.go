package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/history"
	"github.com/jenmud/gorun/internal/store"
)

// -why names the failed task, what it printed, a likely fix, what it held up, and how to rerun it.
func TestWhyExplainsTheLastFailedRun(t *testing.T) {
	t.Setenv("GORUN_SKIP_NATS", "1")
	dir := t.TempDir()
	db := filepath.Join(dir, "h.db")
	path := filepath.Join(dir, "Gorunfile")
	if err := os.WriteFile(path, []byte(`title = "Shop"

[tasks.install]
local = true
cmd = "no-such-program-gorun --install"

[tasks.deploy]
local = true
cmd = "echo deployed"
depends_on = ["install"]

[servers]
tasks = ["install", "deploy"]

[servers.hosts.a]
[servers.hosts.b]
`), 0o644); err != nil {
		t.Fatal(err)
	}
	var cfg gorun.Config
	if err := cfg.LoadFile(path); err != nil {
		t.Fatal(err)
	}
	h, err := history.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Recorder = h
	if err := cfg.Run(context.Background()); !errors.Is(err, gorun.ErrTasksFailed) {
		t.Fatalf("Run = %v, want ErrTasksFailed", err)
	}
	_ = h.Close()

	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var out bytes.Buffer
	if err := runWhy(context.Background(), &out, st, "Shop", "Gorunfile"); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		`"Shop"`, "2 of 4 tasks failed",
		"a, b: install failed with exit code 127", // one entry for both servers
		"    sh: ", // what it printed
		"likely fix: The program isn't installed",
		"skipped there because of it: deploy",
		"run it again: gorun Gorunfile -r -server a -server b -task install",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}

	out.Reset()
	if err := runWhy(context.Background(), &out, st, "Other", ""); err != nil || !strings.Contains(out.String(), `No failed runs of "Other"`) {
		t.Errorf("another title: %v\n%s", err, out.String())
	}
}
