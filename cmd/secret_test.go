package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jenmud/gorun/internal/store"
)

func TestSecretCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GORUN_DB_PATH", filepath.Join(dir, "gorun.db"))
	t.Setenv("GORUN_SECRET_KEY_FILE", "")
	ctx := context.Background()

	// from a file, as gorun secret set NAME < FILE
	path := filepath.Join(dir, "value")
	if err := os.WriteFile(path, []byte("line one\nline two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	value, err := readSecret("KEY", in, os.Stderr, false)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(getHistoryDBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var out bytes.Buffer
	if err := setSecret(ctx, &out, st, "deploy_key", value); err != nil {
		t.Fatal(err)
	}
	if err := listSecrets(ctx, &out, st); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, `envvars = { DEPLOY_KEY = "$DEPLOY_KEY" }`) || strings.Contains(got, "line one") || strings.Contains(got, "can't be read") {
		t.Errorf("output:\n%s", got)
	}
	if v, ok, err := savedSecret("DEPLOY_KEY"); v != "line one\nline two" || !ok || err != nil {
		t.Errorf("savedSecret = %q, %v, %v", v, ok, err)
	}

	if err := secretCommand(ctx, []string{"rm", "deploy_key"}); err != nil {
		t.Error(err)
	}
	for _, args := range [][]string{{"rm", "deploy_key"}, {"set"}, {"set", "A", "value"}, {"set", "a-b"}, {"rm"}, {"show"}, {"list", "x"}} {
		if err := secretCommand(ctx, args); err == nil {
			t.Errorf("gorun secret %v succeeded", args)
		}
	}
}

func TestSecretReset(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GORUN_SECRET_KEY_FILE", "")
	ctx := context.Background()
	st, err := store.Open(filepath.Join(dir, "gorun.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reset := func(answer string) string {
		t.Helper()
		var out bytes.Buffer
		if err := resetSecrets(ctx, strings.NewReader(answer), &out, st); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if _, err := st.SetSecret(ctx, "TOKEN", "value-1", ""); err != nil {
		t.Fatal(err)
	}
	if got := reset("yes\n"); !strings.Contains(got, "nothing to reset") {
		t.Errorf("with its key there: %s", got)
	}
	if err := os.Remove(st.SecretKeyPath()); err != nil {
		t.Fatal(err)
	}
	for _, no := range []string{"", "y\n", "no\n"} {
		if got := reset(no); !strings.Contains(got, "secret TOKEN") || !strings.Contains(got, "nothing deleted") {
			t.Errorf("answering %q: %s", no, got)
		}
	}
	reset("yes\n")
	if left, err := st.Secrets(ctx); err != nil || len(left) != 0 {
		t.Errorf("left after a reset: %+v, %v", left, err)
	}
}
