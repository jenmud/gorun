//go:build !js

package gorun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// usualKeys are the keys ssh tries when nothing names one, in its order.
var usualKeys = []string{"~/.ssh/id_rsa", "~/.ssh/id_ecdsa", "~/.ssh/id_ecdsa_sk", "~/.ssh/id_ed25519", "~/.ssh/id_ed25519_sk"}

// agentTimeout bounds asking ssh-agent for its keys, so one that hangs doesn't stop a login that
// works without it. Signing isn't bounded: it may wait for a touch or a confirmation.
const agentTimeout = 3 * time.Second

// keyring collects the keys to offer a server, in order, and notes in login what it used.
type keyring struct {
	login     *loginError
	agentSock string
	agentConn net.Conn
	stopAgent func() bool
	asked     bool // the agent has been asked for its keys
	agentKeys []agentKey
	signers   []ssh.Signer
	seen      map[string]bool // public keys already in signers
}

// agentKey is a key ssh-agent holds. The signer isn't embedded: that would hide its RSA SHA-2
// signatures, and servers refuse SHA-1.
type agentKey struct {
	signer  ssh.Signer
	comment string
}

// errPassphrase is a key gorun can't open, because it doesn't ask for passphrases.
var errPassphrase = errors.New("needs a passphrase")

// close hangs up on the agent, once the login is over.
func (k *keyring) close() {
	if k.agentConn != nil {
		k.stopAgent()
		_ = k.agentConn.Close()
	}
}

func (k *keyring) add(s ssh.Signer, name string) {
	id := string(s.PublicKey().Marshal())
	if k.seen[id] {
		return
	}
	if k.seen == nil {
		k.seen = map[string]bool{}
	}
	k.seen[id] = true
	k.signers = append(k.signers, s)
	k.login.offered = append(k.login.offered, name)
}

// addExplicit adds the key a Gorunfile's identityfile names. It is the only key offered, so it
// must load, or be in ssh-agent when it can't be opened by itself.
func (k *keyring) addExplicit(ctx context.Context, path string) error {
	path = expandHome(path)
	err := k.addFile(ctx, path)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errPassphrase):
		return fmt.Errorf("SSH IdentityFile %q needs a passphrase, and %s: run `ssh-add %s`, then gorun from that terminal", path, k.agentLacks(), path)
	}
	return fmt.Errorf("error reading SSH IdentityFile %q: %w", path, err)
}

// addFound adds the keys to try when the Gorunfile names none: those the SSH config names, or
// the usual ones in ~/.ssh, and what ssh-agent holds. With only, the agent's other keys are left
// out, as with ssh's IdentitiesOnly; with configuredOnly, only the SSH config's are added.
func (k *keyring) addFound(ctx context.Context, configured []string, only, configuredOnly bool) {
	for _, path := range configured {
		if path == "none" {
			continue
		}
		if err := k.addFile(ctx, path); err != nil {
			k.skip(path, err)
		}
	}
	if configuredOnly {
		return
	}
	if len(configured) == 0 {
		// the usual keys go before the agent's others: a server allows only a few tries
		for _, path := range usualKeys {
			path = expandHome(path)
			if _, public, _ := readKey(path); public != nil {
				k.addFromAgent(ctx, path, public)
			}
		}
	}
	if !only {
		for _, key := range k.fromAgent(ctx) {
			k.add(key.signer, key.comment+" from ssh-agent")
		}
	}
	if len(configured) > 0 {
		return
	}
	for _, path := range usualKeys {
		path = expandHome(path)
		if err := k.addFile(ctx, path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			k.skip(path, err)
		}
	}
}

// skip notes a key that can't be offered, and why.
func (k *keyring) skip(path string, err error) {
	slog.Debug("skipping SSH IdentityFile", "path", path, "error", err)
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err // the path is said already
	}
	if errors.Is(err, errPassphrase) && k.login.encrypted == "" {
		k.login.encrypted = path
	}
	k.login.skipped = append(k.login.skipped, fmt.Sprintf("%s (%v)", path, err))
}

// addFile adds the private key at path. One that can't be opened by itself (it has a
// passphrase, is on a security key, or only its .pub is here) is used through ssh-agent.
func (k *keyring) addFile(ctx context.Context, path string) error {
	signer, public, err := readKey(path)
	if signer != nil {
		k.add(signer, path)
		return nil
	}
	if public != nil && k.addFromAgent(ctx, path, public) {
		return nil
	}
	return err
}

// addFromAgent adds the key at path as ssh-agent holds it, and reports whether it does.
func (k *keyring) addFromAgent(ctx context.Context, path string, public ssh.PublicKey) bool {
	for _, key := range k.fromAgent(ctx) {
		if bytes.Equal(key.signer.PublicKey().Marshal(), public.Marshal()) {
			k.add(key.signer, path+" from ssh-agent")
			return true
		}
	}
	return false
}

// readKey reads the private key at path. When it can't be opened, signer is nil, err says why, and
// public is its public half if that is known.
func readKey(path string) (signer ssh.Signer, public ssh.PublicKey, err error) {
	data, err := os.ReadFile(path)
	if err == nil {
		if signer, err = ssh.ParsePrivateKey(data); err == nil {
			return signer, signer.PublicKey(), nil
		}
		var locked *ssh.PassphraseMissingError
		if errors.As(err, &locked) {
			err, public = errPassphrase, locked.PublicKey
		} else if pub, _, _, _, perr := ssh.ParseAuthorizedKey(data); perr == nil {
			err, public = errors.New("is a public key, and ssh-agent doesn't have its private key"), pub
		}
	}
	if public == nil {
		if pub, perr := os.ReadFile(path + ".pub"); perr == nil {
			public, _, _, _, _ = ssh.ParseAuthorizedKey(pub)
		}
	}
	return nil, public, err
}

// fromAgent returns the keys ssh-agent holds, asking it the first time.
func (k *keyring) fromAgent(ctx context.Context) []agentKey {
	if k.asked {
		return k.agentKeys
	}
	k.asked = true
	if k.agentSock == "" {
		k.login.noAgent = "no ssh-agent is running here"
		return nil
	}
	conn, err := (&net.Dialer{Timeout: agentTimeout}).DialContext(ctx, "unix", k.agentSock)
	if err != nil {
		k.login.noAgent = "ssh-agent didn't answer at " + k.agentSock
		return nil
	}
	k.agentConn, k.stopAgent = conn, context.AfterFunc(ctx, func() { _ = conn.Close() })

	client := agent.NewClient(conn)
	_ = conn.SetDeadline(time.Now().Add(agentTimeout))
	listed, err := client.List()
	var signers []ssh.Signer
	if err == nil {
		signers, err = client.Signers()
	}
	if err != nil {
		k.login.noAgent = "ssh-agent didn't list its keys: " + err.Error()
		return nil
	}
	_ = conn.SetDeadline(time.Time{})

	comments := map[string]string{}
	for _, key := range listed {
		comments[string(key.Marshal())] = key.Comment
	}
	for _, s := range signers {
		comment := comments[string(s.PublicKey().Marshal())]
		if comment == "" {
			comment = ssh.FingerprintSHA256(s.PublicKey())
		}
		k.agentKeys = append(k.agentKeys, agentKey{s, comment})
	}
	return k.agentKeys
}

// agentLacks says why ssh-agent couldn't help with a key.
func (k *keyring) agentLacks() string {
	if k.login.noAgent != "" {
		return k.login.noAgent
	}
	return "ssh-agent doesn't have it"
}
