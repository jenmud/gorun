package store

import (
	"bytes"
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	plainURL    = "https://hooks.slack.com/services/T0/B0/plain-url-token"
	plainSecret = "plain-signing-secret"
	plainAPI    = `{"kind":"claude","api_key":"sk-ant-plain-api-key"}`
)

// plainStore holds what v0.73.0 wrote in the clear.
func plainStore(t *testing.T, s *Store) (sessionKey string) {
	t.Helper()
	ctx := context.Background()
	sessionKey = strings.Repeat("ab", 32)
	for _, q := range [][]any{
		{`INSERT INTO webhooks (id, name, url, format, events, secret, base_url, created_by, created_at, last_at, last_status, last_error) VALUES (?, 'ops', ?, 'slack', '["failed"]', ?, '', '', '', '', 0, ?)`,
			"h1", plainURL, plainSecret, `Post "` + plainURL + `": no such host`},
		{`INSERT INTO settings (name, value) VALUES ('assistant_provider', ?)`, plainAPI},
		{`INSERT INTO settings (name, value) VALUES ('session_key', ?)`, sessionKey},
		{`INSERT INTO runs (id, includes) VALUES ('r1', ?)`, `[{"source":"https://me:plain-git-token@github.com/me/tasks.git","ref":"v1","commit":"abc"}]`},
	} {
		if err := s.exec(ctx, q[0].(string), q[1:]...); err != nil {
			t.Fatal(err)
		}
	}
	return sessionKey
}

// checkSealed reads everything plainStore wrote back, and that none of it is in the clear.
func checkSealed(t *testing.T, s *Store, sessionKey string) {
	t.Helper()
	ctx := context.Background()
	hooks, err := s.Webhooks(ctx)
	if err != nil || len(hooks) != 1 || hooks[0].URL != plainURL || hooks[0].Secret != plainSecret || hooks[0].Unreadable != nil || hooks[0].LastError != "" {
		t.Errorf("Webhooks = %+v, %v", hooks, err)
	}
	if v, ok, err := s.SecretSetting(ctx, "assistant_provider"); v != plainAPI || !ok || err != nil {
		t.Errorf("provider = %q, %v, %v", v, ok, err)
	}
	if k, err := s.SessionKey(ctx); hex.EncodeToString(k) != sessionKey || err != nil {
		t.Errorf("SessionKey = %x, %v; want the old one, so nobody is signed out", k, err)
	}
	var url, secret, includes string
	if err := s.queryRow(ctx, `SELECT url, secret FROM webhooks`).Scan(&url, &secret); err != nil || !isSealed(url) || !isSealed(secret) {
		t.Errorf("kept as %q, %q, %v", url, secret, err)
	}
	if err := s.queryRow(ctx, `SELECT includes FROM runs WHERE id = 'r1'`).Scan(&includes); err != nil || strings.Contains(includes, "token") || !strings.Contains(includes, "https://github.com/me/tasks.git") {
		t.Errorf("includes = %s, %v", includes, err)
	}
}

func TestEncryptStoredLeavesNothingInTheFiles(t *testing.T) {
	t.Setenv(secretKeyEnv, "")
	ctx, dir := context.Background(), t.TempDir()
	s := openSecrets(t, filepath.Join(dir, "gorun.db"))
	session := plainStore(t, s)
	if n, err := s.EncryptStored(ctx); n != 3 || err != nil {
		t.Fatalf("EncryptStored = %d, %v", n, err)
	}
	checkSealed(t, s, session)
	if n, err := s.EncryptStored(ctx); n != 0 || err != nil {
		t.Errorf("again = %d, %v", n, err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "gorun.db*"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, plain := range []string{"plain-", session} {
			if bytes.Contains(data, []byte(plain)) {
				t.Errorf("%s still holds %q", filepath.Base(f), plain)
			}
		}
	}
	// one row's value doesn't open in another
	if err := s.exec(ctx, `UPDATE webhooks SET id = 'h2'`); err != nil {
		t.Fatal(err)
	}
	if hooks, err := s.Webhooks(ctx); err != nil || hooks[0].Unreadable == nil || hooks[0].URL != "" {
		t.Errorf("a moved value opened: %+v, %v", hooks, err)
	}
}

// Without a key it can make, the old values stay and keep working, and new ones are refused.
func TestEncryptStoredWithoutAKey(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	t.Setenv(secretKeyEnv, filepath.Join(dir, "not-mounted"))
	s := openSecrets(t, filepath.Join(dir, "gorun.db"))
	plainStore(t, s)
	if n, err := s.EncryptStored(ctx); n != 0 || err == nil || !strings.Contains(err.Error(), "openssl rand") {
		t.Errorf("EncryptStored = %d, %v", n, err)
	}
	if hooks, err := s.Webhooks(ctx); err != nil || hooks[0].URL != plainURL {
		t.Errorf("Webhooks = %+v, %v", hooks, err)
	}
	if _, err := s.AddWebhook(ctx, Webhook{Name: "new", URL: plainURL}); err == nil {
		t.Error("saved a webhook in the clear")
	}
	if err := s.SetSecretSetting(ctx, "assistant_provider", plainAPI); err == nil {
		t.Error("saved an API key in the clear")
	}
}

// With the key lost, nothing is replaced until it is reset, and signing in still works.
func TestLostKeyAndReset(t *testing.T) {
	t.Setenv(secretKeyEnv, "")
	ctx := context.Background()
	s := openSecrets(t, filepath.Join(t.TempDir(), "gorun.db"))
	plainStore(t, s)
	if _, err := s.EncryptStored(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.SecretKeyPath()); err != nil {
		t.Fatal(err)
	}
	if names, err := s.Unreadable(ctx); err != nil || len(names) != 2 {
		t.Errorf("Unreadable = %v, %v", names, err)
	}
	if hooks, err := s.Webhooks(ctx); err != nil || len(hooks) != 1 || hooks[0].Unreadable == nil {
		t.Errorf("Webhooks = %+v, %v", hooks, err)
	}
	if k, err := s.SessionKey(ctx); len(k) != 32 || err == nil {
		t.Errorf("SessionKey = %d bytes, %v; want one for now, and why", len(k), err)
	}
	if _, err := s.SetSecret(ctx, "A", "value-a", ""); err == nil || !strings.Contains(err.Error(), "gorun secret reset") {
		t.Errorf("SetSecret = %v", err)
	}
	if err := s.ForgetUnreadable(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSecret(ctx, "A", "value-a", ""); err != nil {
		t.Error(err)
	}
	k, err := s.SessionKey(ctx)
	if again, _ := s.SessionKey(ctx); err != nil || !bytes.Equal(k, again) {
		t.Errorf("SessionKey after a reset = %v", err)
	}
	if err := s.ForgetUnreadable(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _, err := s.Secret(ctx, "A"); v != "value-a" || err != nil {
		t.Errorf("a reset deleted what can be read: %q, %v", v, err)
	}

	// the session key alone never needs a reset
	if _, err := s.DeleteSecret(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(s.SecretKeyPath())
	if fresh, err := s.SessionKey(ctx); err != nil || bytes.Equal(k, fresh) {
		t.Errorf("SessionKey with its key lost = %v", err)
	}
}

func testSealedDialect(t *testing.T, s *Store) {
	ctx := context.Background()
	secret := strings.Repeat("s", 255) // all that the form's old column held
	id, err := s.AddWebhook(ctx, Webhook{Name: "long", URL: plainURL, Secret: secret, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if hooks, err := s.Webhooks(ctx); err != nil || len(hooks) != 1 || hooks[0].Secret != secret {
		t.Errorf("Webhooks = %+v, %v", hooks, err)
	}
	if err := s.DeleteWebhook(ctx, id); err != nil {
		t.Fatal(err)
	}
	for _, name := range secretSettings {
		if err := s.exec(ctx, `DELETE FROM settings WHERE name = ?`, name); err != nil {
			t.Fatal(err)
		}
	}
	session := plainStore(t, s)
	if s.dialect != dialectSQLite {
		// it asks for a key rather than make one that a container could lose
		good := s.keyPath
		s.keyPath = filepath.Join(t.TempDir(), "none")
		if n, err := s.EncryptStored(ctx); n != 0 || err == nil || !strings.Contains(err.Error(), "make one with openssl") {
			t.Errorf("EncryptStored with no key = %d, %v", n, err)
		}
		s.keyPath = good
	}
	if n, err := s.EncryptStored(ctx); n != 3 || err != nil {
		t.Errorf("EncryptStored = %d, %v", n, err)
	}
	checkSealed(t, s, session)
	if err := s.DeleteWebhook(ctx, "h1"); err != nil {
		t.Fatal(err)
	}
	if err := s.exec(ctx, `DELETE FROM runs WHERE id = 'r1'`); err != nil {
		t.Fatal(err)
	}
}
