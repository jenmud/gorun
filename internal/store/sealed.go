package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/jenmud/gorun/internal/envvars"
)

// Everything secret that gorun itself keeps in the database is sealed with the key the saved
// secrets use: webhook URLs and signing secrets, the assistant's API key and the key that signs
// sessions. A sealed value says so, and which key it needs: sealed:v1:<key id>:<base64>. A value
// without that is from before v0.74.0, and EncryptStored seals it.

const sealedPrefix = "sealed:v1:"

// sessionSetting is the settings row with the key that signs web sessions.
const sessionSetting = "session_key"

// secretSettings are the settings that hold a secret, which are only ever written sealed.
var secretSettings = []string{"assistant_provider", sessionSetting}

func isSealed(v string) bool { return strings.HasPrefix(v, sealedPrefix) }

// sealedWith is the id of the key a sealed value needs.
func sealedWith(v string) string {
	id, _, _ := strings.Cut(strings.TrimPrefix(v, sealedPrefix), ":")
	return id
}

// encrypt returns value encrypted, in base64. aad says what the value is, so that one row's
// value can't be passed off as another's.
func (k secretKey) encrypt(value, aad string) string {
	nonce := make([]byte, k.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(k.aead.Seal(nonce, nonce, []byte(value), []byte(aad)))
}

// decrypt is the inverse of encrypt.
func (k secretKey) decrypt(text, aad string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(text)
	if n := k.aead.NonceSize(); err == nil && len(raw) > n {
		if plain, err := k.aead.Open(nil, raw[:n], raw[n:], []byte(aad)); err == nil {
			return string(plain), nil
		}
	}
	return "", errors.New("its saved value is damaged: save it again")
}

// seal encrypts a value for the column what names. An empty one stays empty.
func (k secretKey) seal(value, what string) string {
	if value == "" {
		return ""
	}
	return sealedPrefix + k.id + ":" + k.encrypt(value, "gorun sealed|"+what)
}

// open reads a column seal wrote, or one from before values were sealed.
func (s *Store) open(v, what string) (string, error) {
	if !isSealed(v) {
		return v, nil
	}
	key, err := s.keyFor(sealedWith(v))
	if err != nil {
		return "", err
	}
	return key.decrypt(v[len(sealedPrefix)+len(key.id)+1:], "gorun sealed|"+what)
}

// keyFor reads the key file, for a value encrypted with the key called id.
func (s *Store) keyFor(id string) (secretKey, error) {
	key, err := readSecretKey(s.keyPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return secretKey{}, s.missingKey()
	case err != nil:
		return secretKey{}, fmt.Errorf("the key to the secrets: %w", err)
	case key.id != id:
		return secretKey{}, s.wrongKey()
	}
	return key, nil
}

// kept is something saved encrypted that only its owner could give again, and the key it needs.
type kept struct{ what, keyID string }

// allKept lists everything encrypted, apart from the session key, which gorun can make again.
func (s *Store) allKept(ctx context.Context) ([]kept, error) {
	out, err := list(ctx, s, func(row scanner) (kept, error) {
		var name, id string
		err := row.Scan(&name, &id)
		return kept{"secret " + name, id}, err
	}, `SELECT name, key_id FROM secrets ORDER BY name`)
	if err != nil {
		return nil, err
	}
	hooks, err := list(ctx, s, func(row scanner) (kept, error) {
		var name, u string
		err := row.Scan(&name, &u)
		if !isSealed(u) {
			return kept{}, err
		}
		return kept{"webhook " + name, sealedWith(u)}, err
	}, `SELECT name, url FROM webhooks ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	for _, h := range hooks {
		if h.what != "" {
			out = append(out, h)
		}
	}
	v, _, err := s.Setting(ctx, "assistant_provider")
	if isSealed(v) {
		out = append(out, kept{"the assistant's API key and model", sealedWith(v)})
	}
	return out, err
}

// sealingKey is the key to encrypt a new value with. It is made when nothing is encrypted yet,
// and never while something is: that would strand it.
func (s *Store) sealingKey(ctx context.Context) (secretKey, error) {
	all, err := s.allKept(ctx)
	if err != nil {
		return secretKey{}, err
	}
	key, err := readSecretKey(s.keyPath)
	switch {
	case errors.Is(err, fs.ErrNotExist) && len(all) > 0:
		return secretKey{}, s.missingKey()
	case errors.Is(err, fs.ErrNotExist) && envvars.Get(secretKeyEnv) != "":
		// one made here could be gone with the container, when a mount was forgotten
		return secretKey{}, fmt.Errorf("%s names %s, which doesn't exist: make it with openssl rand -base64 32 > %s", secretKeyEnv, s.keyPath, s.keyPath)
	case errors.Is(err, fs.ErrNotExist):
		if err := makeSecretKey(s.keyPath); err != nil {
			return secretKey{}, fmt.Errorf("make the key to the secrets: %w", err)
		}
		key, err = readSecretKey(s.keyPath)
	}
	if err != nil {
		return secretKey{}, fmt.Errorf("the key to the secrets: %w", err)
	}
	// one key for all, so that a gorun with the wrong one is noticed now and not in a run
	for _, k := range all {
		if k.keyID != key.id {
			return secretKey{}, s.wrongKey()
		}
	}
	return key, nil
}

// Unreadable names what is saved encrypted with another key than this gorun has.
func (s *Store) Unreadable(ctx context.Context) ([]string, error) {
	all, err := s.allKept(ctx)
	key, _ := readSecretKey(s.keyPath) // without one, none is readable
	var out []string
	for _, k := range all {
		if k.keyID != key.id {
			out = append(out, k.what)
		}
	}
	return out, err
}

// ForgetUnreadable deletes what Unreadable names, for when its key is lost for good.
func (s *Store) ForgetUnreadable(ctx context.Context) error {
	key, _ := readSecretKey(s.keyPath)
	if err := s.exec(ctx, `DELETE FROM secrets WHERE key_id <> ?`, key.id); err != nil {
		return err
	}
	mine := sealedPrefix + key.id + ":%"
	if err := s.exec(ctx, `DELETE FROM webhooks WHERE url LIKE ? AND url NOT LIKE ?`, sealedPrefix+"%", mine); err != nil {
		return err
	}
	for _, name := range secretSettings {
		if err := s.exec(ctx, `DELETE FROM settings WHERE name = ? AND value LIKE ? AND value NOT LIKE ?`, name, sealedPrefix+"%", mine); err != nil {
			return err
		}
	}
	return nil
}

// SecretSetting is Setting for one that SetSecretSetting saved.
func (s *Store) SecretSetting(ctx context.Context, name string) (string, bool, error) {
	v, ok, err := s.Setting(ctx, name)
	if err != nil || !ok {
		return "", false, err
	}
	v, err = s.open(v, "setting|"+name)
	return v, err == nil, err
}

// SetSecretSetting stores a setting that holds a secret, encrypted. An empty value forgets it.
func (s *Store) SetSecretSetting(ctx context.Context, name, value string) error {
	if value == "" {
		return s.SetSetting(ctx, name, "")
	}
	key, err := s.sealingKey(ctx)
	if err != nil {
		return err
	}
	return s.SetSetting(ctx, name, key.seal(value, "setting|"+name))
}

// SessionKey is the key that signs the web UI's sessions. It is made the first time it is asked
// for and kept, so every gorun on this database accepts the same sessions, after a restart too.
// When it can't be read or kept, the error says why and the key returned lasts until gorun stops.
func (s *Store) SessionKey(ctx context.Context) ([]byte, error) {
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, err
	}
	v, ok, err := s.SecretSetting(ctx, sessionSetting)
	if err != nil {
		// one whose key is lost is only worth keeping while something else needs that key
		if all, aerr := s.allKept(ctx); aerr != nil || len(all) > 0 {
			return fresh, err
		}
		if err := s.exec(ctx, `DELETE FROM settings WHERE name = ?`, sessionSetting); err != nil {
			return fresh, err
		}
	}
	if !ok {
		key, err := s.sealingKey(ctx)
		if err != nil {
			return fresh, err
		}
		// whichever gorun saves one first wins; the rest read it
		if err := s.exec(ctx, s.dialect.upsert("settings", []string{"name", "value"}, []string{"name"}, nil),
			sessionSetting, key.seal(hex.EncodeToString(fresh), "setting|"+sessionSetting)); err != nil {
			return fresh, err
		}
		if v, _, err = s.SecretSetting(ctx, sessionSetting); err != nil {
			return fresh, err
		}
	}
	b, err := hex.DecodeString(v)
	if err != nil || len(b) == 0 {
		return fresh, errors.New("the saved session key is damaged")
	}
	return b, nil
}

// EncryptStored encrypts what a gorun older than v0.74.0 saved in the clear, and reports how many
// values that was. gorun web calls it as it starts, since what it seals is only the web UI's.
//
// On Postgres and MySQL it doesn't make the key. A container there may keep no files, and a key
// lost with it would take values that worked until now along.
func (s *Store) EncryptStored(ctx context.Context) (int, error) {
	type plainHook struct{ id, url, secret, lastError string }
	hooks, err := list(ctx, s, func(row scanner) (h plainHook, err error) {
		return h, row.Scan(&h.id, &h.url, &h.secret, &h.lastError)
	}, `SELECT id, url, secret, last_error FROM webhooks WHERE url NOT LIKE ?`, sealedPrefix+"%")
	if err != nil {
		return 0, err
	}
	settings := map[string]string{}
	for _, name := range secretSettings {
		v, _, err := s.Setting(ctx, name)
		if err != nil {
			return 0, err
		}
		if v != "" && !isSealed(v) {
			settings[name] = v
		}
	}
	if err := s.cleanIncludes(ctx); err != nil {
		return 0, err
	}
	if len(hooks)+len(settings) == 0 {
		return 0, nil
	}

	if _, err := readSecretKey(s.keyPath); errors.Is(err, fs.ErrNotExist) && s.dialect != dialectSQLite && envvars.Get(secretKeyEnv) == "" {
		return 0, fmt.Errorf("there is no key at %s: make one with openssl rand -base64 32 > %s, somewhere that outlives this machine or container (%s names another place), then start gorun web again",
			s.keyPath, s.keyPath, secretKeyEnv)
	}
	key, err := s.sealingKey(ctx)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, h := range hooks {
		if strings.Contains(h.lastError, "://") {
			h.lastError = "" // it quotes the URL
		}
		// only the value that was read, in case someone has just changed it
		if err := s.exec(ctx, `UPDATE webhooks SET url = ?, secret = ?, last_error = ? WHERE id = ? AND url = ?`,
			key.seal(h.url, "webhook url|"+h.id), key.seal(h.secret, "webhook secret|"+h.id), h.lastError, h.id, h.url); err != nil {
			return done, err
		}
		done++
	}
	for name, v := range settings {
		if err := s.exec(ctx, `UPDATE settings SET value = ? WHERE name = ? AND value = ?`, key.seal(v, "setting|"+name), name, v); err != nil {
			return done, err
		}
		done++
	}
	if s.dialect == dialectSQLite {
		// an SQLite file keeps old values in its free pages and log until it is rewritten
		if err := s.exec(ctx, `VACUUM`); err != nil {
			return done, fmt.Errorf("encrypted, but the old values may still be in the database file: %w", err)
		}
		var busy, log, moved sql.NullInt64
		if err := s.queryRow(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &log, &moved); err != nil || busy.Int64 != 0 {
			return done, fmt.Errorf("encrypted, but the old values may stay in the database's -wal file until every gorun using it stops: %v", cmpErr(err, "it is in use"))
		}
	}
	return done, nil
}

// cleanIncludes drops the user names and tokens that runs saved before v0.74.0 kept in the URLs of
// their git includes.
func (s *Store) cleanIncludes(ctx context.Context) error {
	type row struct{ id, includes string }
	rows, err := list(ctx, s, func(sc scanner) (r row, err error) {
		return r, sc.Scan(&r.id, &r.includes)
	}, `SELECT id, includes FROM runs WHERE includes LIKE '%://%@%'`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var incs []Include
		if json.Unmarshal([]byte(r.includes), &incs) != nil {
			continue
		}
		changed := false
		for i, inc := range incs {
			if u, err := url.Parse(inc.Source); err == nil && u.Scheme != "" && u.User != nil && (u.Scheme != "ssh") {
				u.User, changed = nil, true
				incs[i].Source = u.String()
			}
		}
		if changed {
			if err := s.exec(ctx, `UPDATE runs SET includes = ? WHERE id = ?`, toJSON(incs), r.id); err != nil {
				return err
			}
		}
	}
	return nil
}
