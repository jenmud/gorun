package store

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openSecrets(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSecretsAreEncryptedAndComeBack(t *testing.T) {
	t.Setenv(secretKeyEnv, "")
	ctx, dir := context.Background(), t.TempDir()
	s := openSecrets(t, filepath.Join(dir, "gorun.db"))

	if name, err := s.SetSecret(ctx, "db_password", "hunter2 hunter2\r\n", "mud"); err != nil || name != "DB_PASSWORD" {
		t.Fatalf("SetSecret = %q, %v", name, err)
	}
	if v, ok, err := s.Secret(ctx, "Db_Password"); v != "hunter2 hunter2" || !ok || err != nil {
		t.Errorf("Secret = %q, %v, %v", v, ok, err)
	}
	if _, ok, err := s.Secret(ctx, "OTHER"); ok || err != nil {
		t.Errorf("a secret nobody saved = %v, %v", ok, err)
	}
	var kept string
	if err := s.queryRow(ctx, `SELECT value FROM secrets`).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(kept)
	if err != nil || strings.Contains(string(raw), "hunter2") {
		t.Errorf("the value is kept in the clear: %q, %v", raw, err)
	}
	info, err := os.Stat(filepath.Join(dir, "gorun-secret.key"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key file = %v, %v; want one only its owner reads", info, err)
	}

	// a value moved to another name doesn't open
	if err := s.exec(ctx, `UPDATE secrets SET name = 'STOLEN'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Secret(ctx, "STOLEN"); err == nil {
		t.Error("a value opened under another name")
	}
	if ok, err := s.DeleteSecret(ctx, "stolen"); !ok || err != nil {
		t.Errorf("DeleteSecret = %v, %v", ok, err)
	}
	if ok, _ := s.DeleteSecret(ctx, "stolen"); ok {
		t.Error("deleted it twice")
	}
}

func TestSecretsRefuseBadNamesAndValues(t *testing.T) {
	t.Setenv(secretKeyEnv, "")
	s := openSecrets(t, filepath.Join(t.TempDir(), "gorun.db"))
	for name, value := range map[string]string{
		"": "long enough", "1ST": "long enough", "A-B": "long enough", "SHORT": "abc", "BLANK": "\n\n\n\n\n",
		"NUL": "abc\x00def", "CR": "abc\rdef", "BIG": strings.Repeat("x", maxSecret+1),
	} {
		if _, err := s.SetSecret(context.Background(), name, value, ""); err == nil {
			t.Errorf("saved %q", name)
		}
	}
}

// A lost or different key is said, never replaced: a new one would strand what is saved.
func TestSecretsWithoutTheirKey(t *testing.T) {
	t.Setenv(secretKeyEnv, "")
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "gorun.db")
	s := openSecrets(t, path)
	if _, err := s.SetSecret(ctx, "A", "value-a", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.SecretKeyPath()); err != nil {
		t.Fatal(err)
	}
	check := func(s *Store, want string) {
		t.Helper()
		if _, ok, err := s.Secret(ctx, "A"); ok || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Secret = %v, %v; want %q", ok, err, want)
		}
		if _, err := s.SetSecret(ctx, "B", "value-b", ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("SetSecret = %v; want %q", err, want)
		}
		if list, err := s.Secrets(ctx); err != nil || len(list) != 1 || list[0].Readable {
			t.Errorf("Secrets = %+v, %v; want A, unreadable", list, err)
		}
	}
	check(s, "is missing")
	if err := makeSecretKey(s.SecretKeyPath()); err != nil {
		t.Fatal(err)
	}
	check(s, "isn't the one")
	if _, err := s.DeleteSecret(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSecret(ctx, "B", "value-b", ""); err != nil {
		t.Errorf("after deleting what it can't read, SetSecret = %v", err)
	}
}

func TestSecretKeyFile(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	key := filepath.Join(dir, "keys", "k")
	t.Setenv(secretKeyEnv, key)
	s := openSecrets(t, filepath.Join(dir, "gorun.db"))
	if _, err := s.SetSecret(ctx, "A", "value-a", ""); err == nil || !strings.Contains(err.Error(), "openssl rand") {
		t.Errorf("a named key file that isn't there = %v, want how to make it", err)
	}
	_ = os.Mkdir(filepath.Dir(key), 0o700)
	_ = os.WriteFile(key, []byte("not a key\n"), 0o600)
	if _, err := s.SetSecret(ctx, "A", "value-a", ""); err == nil || !strings.Contains(err.Error(), "doesn't hold a key") {
		t.Errorf("a file with no key = %v", err)
	}
	_ = os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))+"\n"), 0o600)
	if _, err := s.SetSecret(ctx, "A", "value-a", ""); err != nil {
		t.Error(err)
	}
	if got := secretKeyPath("postgres://u@db/gorun"); got != key {
		t.Errorf("secretKeyPath = %q, want %q", got, key)
	}
	t.Setenv(secretKeyEnv, "")
	if got := secretKeyPath("postgres://u@db/gorun"); !strings.HasSuffix(got, filepath.Join(".gorun", "gorun-secret.key")) {
		t.Errorf("secretKeyPath of a URL = %q", got)
	}
}
