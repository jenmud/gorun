package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jenmud/gorun/internal/envvars"
)

// Secret is a saved secret, without its value: only Store.Secret decrypts one.
type Secret struct {
	Name      string
	UpdatedBy string
	UpdatedAt time.Time
	Readable  bool // this gorun has the key it was encrypted with
}

// secretKeyEnv names the file that holds the key, for one kept apart from the database.
const secretKeyEnv = "GORUN_SECRET_KEY_FILE"

const (
	minSecret = 4         // a shorter value would blank out ordinary output when it is hidden
	maxSecret = 32 * 1024 // fits MySQL's TEXT once encrypted
)

var secretName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

// SecretName is name as secrets are saved, upper-cased, or an error for one that can't be used.
func SecretName(name string) (string, error) {
	name = strings.ToUpper(strings.TrimSpace(name))
	if !secretName.MatchString(name) {
		return "", errors.New("a secret's name is up to 64 letters, digits and _, and doesn't start with a digit, such as DB_PASSWORD")
	}
	return name, nil
}

// secretKeyPath is the key file of the database at location: GORUN_SECRET_KEY_FILE, else
// gorun-secret.key beside an SQLite database, or in ~/.gorun for Postgres and MySQL.
func secretKeyPath(location string) string {
	const file = "gorun-secret.key"
	if p := envvars.Get(secretKeyEnv); p != "" {
		return p
	}
	if !IsURL(location) {
		return filepath.Join(filepath.Dir(location), file)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return file
	}
	return filepath.Join(home, ".gorun", file)
}

// SecretKeyPath is the file that holds the key to the saved secrets. It is made with the first one.
func (s *Store) SecretKeyPath() string { return s.keyPath }

// secretKey is the key the secrets are encrypted with, and an id that tells it from others.
type secretKey struct {
	aead cipher.AEAD
	id   string
}

// readSecretKey reads the key file. The error is fs.ErrNotExist when there is none.
func readSecretKey(path string) (secretKey, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return secretKey{}, err
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	if err != nil || len(key) != 32 {
		return secretKey{}, fmt.Errorf("%s doesn't hold a key: it needs 32 random bytes in base64, as openssl rand -base64 32 prints", path)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return secretKey{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return secretKey{}, err
	}
	sum := sha256.Sum256(append([]byte("gorun secret key id|"), key...))
	return secretKey{aead, hex.EncodeToString(sum[:8])}, nil
}

// makeSecretKey writes a new key file that only its owner can read. When another gorun has just
// made one, that one stays.
func makeSecretKey(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(key) + "\n")
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(path) // half a key would be in the way of a whole one
	}
	return err
}

// secretAAD ties a value to its name, so one row's value can't be passed off as another's.
func secretAAD(name string) []byte { return []byte("gorun secret|" + name) }

// SetSecret encrypts value and saves it as name, replacing the one there was, and returns the
// name it was saved under.
func (s *Store) SetSecret(ctx context.Context, name, value, by string) (string, error) {
	name, err := SecretName(name)
	if err != nil {
		return "", err
	}
	// a form sends CRLF, and a file or a pipe ends in a newline that isn't part of a password
	value = strings.TrimRight(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	switch {
	case len(value) < minSecret:
		return "", fmt.Errorf("a secret needs %d or more characters: gorun couldn't hide a shorter one from output", minSecret)
	case len(value) > maxSecret:
		return "", fmt.Errorf("a secret can be at most %d KB", maxSecret/1024)
	case strings.ContainsAny(value, "\r\x00"):
		return "", errors.New("a secret is text: it can't have a carriage return or a zero byte in it")
	}

	saved, err := s.Secrets(ctx)
	if err != nil {
		return "", err
	}
	key, err := readSecretKey(s.keyPath)
	switch {
	case errors.Is(err, fs.ErrNotExist) && len(saved) > 0:
		return "", s.missingKey()
	case errors.Is(err, fs.ErrNotExist) && envvars.Get(secretKeyEnv) != "":
		// one made here could be gone with the container, when a mount was forgotten
		return "", fmt.Errorf("%s names %s, which doesn't exist: make it with openssl rand -base64 32 > %s", secretKeyEnv, s.keyPath, s.keyPath)
	case errors.Is(err, fs.ErrNotExist):
		if err := makeSecretKey(s.keyPath); err != nil {
			return "", fmt.Errorf("make the key to the secrets: %w", err)
		}
		key, err = readSecretKey(s.keyPath)
	}
	if err != nil {
		return "", fmt.Errorf("the key to the secrets: %w", err)
	}
	// one key for all, so that a gorun with the wrong one is noticed now and not in a run
	for _, old := range saved {
		if !old.Readable {
			return "", s.wrongKey()
		}
	}

	nonce := make([]byte, key.aead.NonceSize())
	_, _ = rand.Read(nonce)
	sealed := base64.StdEncoding.EncodeToString(key.aead.Seal(nonce, nonce, []byte(value), secretAAD(name)))
	cols := []string{"name", "value", "key_id", "updated_by", "updated_at"}
	return name, s.exec(ctx, s.dialect.upsert("secrets", cols, cols[:1], cols[1:]), name, sealed, key.id, by, stamp(time.Now()))
}

func (s *Store) missingKey() error {
	return fmt.Errorf("the key to the saved secrets, %s, is missing: put it back from a backup or the gorun that saved them, or delete the secrets and save them again", s.keyPath)
}

func (s *Store) wrongKey() error {
	return fmt.Errorf("the key in %s isn't the one the saved secrets were encrypted with: copy that key here from the gorun that saved them, or delete the secrets and save them again", s.keyPath)
}

// Secret decrypts the secret called name, in any case. It returns false when there is none.
func (s *Store) Secret(ctx context.Context, name string) (string, bool, error) {
	name, err := SecretName(name)
	if err != nil {
		return "", false, nil // nothing can be saved under it
	}
	var sealed, keyID string
	err = s.queryRow(ctx, `SELECT value, key_id FROM secrets WHERE name = ?`, name).Scan(&sealed, &keyID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	key, err := readSecretKey(s.keyPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false, s.missingKey()
	case err != nil:
		return "", false, fmt.Errorf("the key to the secrets: %w", err)
	case key.id != keyID:
		return "", false, s.wrongKey()
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if n := key.aead.NonceSize(); err == nil && len(raw) > n {
		var plain []byte
		if plain, err = key.aead.Open(nil, raw[:n], raw[n:], secretAAD(name)); err == nil {
			return string(plain), true, nil
		}
	}
	return "", false, errors.New("its saved value is damaged: save it again")
}

// Secrets lists the saved secrets by name, without their values.
func (s *Store) Secrets(ctx context.Context) ([]Secret, error) {
	key, _ := readSecretKey(s.keyPath) // without one, none is readable
	return list(ctx, s, func(row scanner) (Secret, error) {
		var sec Secret
		var keyID, at string
		err := row.Scan(&sec.Name, &keyID, &sec.UpdatedBy, &at)
		sec.UpdatedAt, sec.Readable = readTime(at), key.id != "" && key.id == keyID
		return sec, err
	}, `SELECT name, key_id, updated_by, updated_at FROM secrets ORDER BY name`)
}

// DeleteSecret removes the secret called name, and reports whether there was one.
func (s *Store) DeleteSecret(ctx context.Context, name string) (bool, error) {
	res, err := s.db.ExecContext(ctx, s.dialect.rebind(`DELETE FROM secrets WHERE name = ?`), strings.ToUpper(strings.TrimSpace(name)))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
