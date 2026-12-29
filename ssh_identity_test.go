package gorun

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// writeKey writes a fresh unencrypted OpenSSH private key to dir/name and returns its public key.
func writeKey(t *testing.T, dir, name string) ssh.PublicKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return sshPub
}

// keyOnlySSHServer accepts one connection that authenticates with allowed and returns its address.
func keyOnlySSHServer(t *testing.T, allowed ssh.PublicKey) string {
	t.Helper()
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), allowed.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("key not allowed")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		for nc := range chans {
			_ = nc.Reject(ssh.Prohibited, "no channels")
		}
	}()
	return ln.Addr().String()
}

// TestNewSSHClientTriesEveryConfigIdentityFile mirrors OpenSSH: a global IdentityFile listed before the
// host's own must not hide it, and a listed key that doesn't exist is skipped.
func TestNewSSHClientTriesEveryConfigIdentityFile(t *testing.T) {
	dir := t.TempDir()
	writeKey(t, dir, "global")
	hostKey := writeKey(t, dir, "host")
	addr := keyOnlySSHServer(t, hostKey)
	host, port, _ := net.SplitHostPort(addr)

	config := fmt.Sprintf(`IdentityFile %s
IdentityFile %s

Host %s
    Port %s
    User test
    IdentityFile %s
`, filepath.Join(dir, "global"), filepath.Join(dir, "missing"), host, port, filepath.Join(dir, "host"))
	configPath := filepath.Join(dir, "config")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	client, err := NewSSHClient(context.Background(), Server{Name: "s", Hostname: host, SSH: SSH{ConfigFile: configPath}})
	if err != nil {
		t.Fatalf("NewSSHClient: %v", err)
	}
	_ = client.Close()
}

// TestNewSSHClientExplicitIdentityfileWins checks a Gorunfile identityfile is the only key offered.
func TestNewSSHClientExplicitIdentityfileWins(t *testing.T) {
	dir := t.TempDir()
	writeKey(t, dir, "explicit")
	hostKey := writeKey(t, dir, "host")
	addr := keyOnlySSHServer(t, hostKey)
	host, port, _ := net.SplitHostPort(addr)

	config := fmt.Sprintf("Host %s\n    Port %s\n    User test\n    IdentityFile %s\n", host, port, filepath.Join(dir, "host"))
	configPath := filepath.Join(dir, "config")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	server := Server{Name: "s", Hostname: host, SSH: SSH{ConfigFile: configPath, Identityfile: filepath.Join(dir, "explicit")}}
	if client, err := NewSSHClient(context.Background(), server); err == nil {
		_ = client.Close()
		t.Fatal("NewSSHClient connected with a config key, want only the explicit identityfile offered")
	}
}

// sshHome points HOME at a fresh folder with a .ssh in it and no ssh-agent, and returns that .ssh.
func sshHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	dir := filepath.Join(home, ".ssh")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeLockedKey writes key to dir/name, encrypted with a passphrase.
func writeLockedKey(t *testing.T, dir, name string, key any) {
	t.Helper()
	block, err := ssh.MarshalPrivateKeyWithPassphrase(key.(crypto.PrivateKey), "", []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
}

// startAgent serves an ssh-agent holding keys and returns its socket.
func startAgent(t *testing.T, keys ...any) string {
	t.Helper()
	ring := agent.NewKeyring()
	for i, key := range keys {
		if err := ring.Add(agent.AddedKey{PrivateKey: key, Comment: fmt.Sprintf("key-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := os.MkdirTemp("", "agent") // t.TempDir can be too long for a socket's path
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(ring, conn) }()
		}
	}()
	return ln.Addr().String()
}

// newKey returns a fresh private key and its public half.
func newKey(t *testing.T) (*ed25519.PrivateKey, ssh.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return &priv, sshPub
}

// serverAt is a server at addr with the SSH settings given.
func serverAt(t *testing.T, addr string, s SSH) Server {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	if s.Port, err = strconv.Atoi(port); err != nil {
		t.Fatal(err)
	}
	return Server{Name: "s", Hostname: host, SSH: s}
}

func mustLogIn(t *testing.T, s Server) {
	t.Helper()
	client, err := NewSSHClient(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
}

func loginFails(t *testing.T, s Server) (msg, fix string) {
	t.Helper()
	client, err := NewSSHClient(context.Background(), s)
	if err == nil {
		_ = client.Close()
		t.Fatal("logged in, want an error")
	}
	return err.Error(), connectFix(err, s)
}

func wantText(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}

func TestSSHUsesTheUsualKeyWithNothingSet(t *testing.T) {
	dir := sshHome(t)
	mustLogIn(t, serverAt(t, keyOnlySSHServer(t, writeKey(t, dir, "id_ed25519")), SSH{}))
}

func TestSSHUsesTheAgent(t *testing.T) {
	dir := sshHome(t)
	key, pub := newKey(t)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaPub, _ := ssh.NewPublicKey(&rsaKey.PublicKey)
	writeLockedKey(t, dir, "locked", key)
	t.Setenv("SSH_AUTH_SOCK", startAgent(t, rsaKey, key))

	// RSA through the agent must sign with SHA-2, the only kind servers take
	mustLogIn(t, serverAt(t, keyOnlySSHServer(t, rsaPub), SSH{User: "u"}))
	mustLogIn(t, serverAt(t, keyOnlySSHServer(t, pub), SSH{User: "u"}))
	mustLogIn(t, serverAt(t, keyOnlySSHServer(t, pub), SSH{User: "u", Identityfile: filepath.Join(dir, "locked")}))

	// an identityfile is the only key offered, even with others in the agent
	writeKey(t, dir, "other")
	msg, _ := loginFails(t, serverAt(t, keyOnlySSHServer(t, pub), SSH{User: "u", Identityfile: filepath.Join(dir, "other")}))
	if strings.Contains(msg, "ssh-agent") {
		t.Errorf("offered the agent's keys beside the identityfile: %s", msg)
	}
}

// The usual keys go before the agent's others, as with ssh, so a full agent doesn't use up the tries.
func TestSSHAgentOffersTheUsualKeyFirst(t *testing.T) {
	dir := sshHome(t)
	key, _ := newKey(t)
	first, _ := newKey(t)
	writeLockedKey(t, dir, "id_ed25519", key)
	t.Setenv("SSH_AUTH_SOCK", startAgent(t, first, key))
	_, unknown := newKey(t)
	msg, _ := loginFails(t, serverAt(t, keyOnlySSHServer(t, unknown), SSH{User: "u"}))
	wantText(t, msg, "tried: "+filepath.Join(dir, "id_ed25519")+" from ssh-agent, key-0 from ssh-agent)")
}

func TestSSHConfigAgentSettings(t *testing.T) {
	dir := sshHome(t)
	key, pub := newKey(t)
	config := func(text string) SSH {
		path := filepath.Join(dir, "config")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return SSH{User: "u"}
	}
	sock := startAgent(t, key)
	mustLogIn(t, serverAt(t, keyOnlySSHServer(t, pub), config(`IdentityAgent "`+sock+`"`)))

	t.Setenv("SSH_AUTH_SOCK", sock)
	writeKey(t, dir, "mine")
	// the SSH config's key goes first, then the agent's unless IdentitiesOnly says not to
	mustLogIn(t, serverAt(t, keyOnlySSHServer(t, pub), config("IdentityFile %d/.ssh/mine")))
	loginFails(t, serverAt(t, keyOnlySSHServer(t, pub), config("IdentitiesOnly yes\nIdentityFile ~/.ssh/mine")))
	loginFails(t, serverAt(t, keyOnlySSHServer(t, pub), config("IdentityAgent none")))
}

// With a password set, the usual keys and the agent's aren't tried first: they could use up the
// tries a server allows before the password's turn.
func TestSSHPasswordComesBeforeFoundKeys(t *testing.T) {
	dir := sshHome(t)
	msg, _ := loginFails(t, serverAt(t, keyOnlySSHServer(t, writeKey(t, dir, "id_ed25519")), SSH{User: "u", Password: "p"}))
	wantText(t, msg, "tried: a password")
}

func TestSSHLoginErrorsSayWhatToDo(t *testing.T) {
	dir := sshHome(t)
	_, other := newKey(t)

	msg, fix := loginFails(t, serverAt(t, keyOnlySSHServer(t, other), SSH{User: "deploy"}))
	wantText(t, msg, `user "deploy"`, "no SSH key to offer")
	wantText(t, fix, "found no SSH key", dir, "no ssh-agent is running here", "ssh-copy-id -p", "deploy@127.0.0.1")

	writeKey(t, dir, "id_ed25519")
	msg, fix = loginFails(t, serverAt(t, keyOnlySSHServer(t, other), SSH{}))
	wantText(t, msg, "tried: "+filepath.Join(dir, "id_ed25519"))
	wantText(t, fix, "doesn't accept these keys for "+localUser(), "No username is set")

	key, pub := newKey(t)
	writeLockedKey(t, dir, "id_rsa", key)
	msg, fix = loginFails(t, serverAt(t, keyOnlySSHServer(t, pub), SSH{User: "deploy"}))
	wantText(t, msg, "id_rsa (needs a passphrase)")
	wantText(t, fix, "ssh-add "+filepath.Join(dir, "id_rsa"), "Docker")

	msg, fix = loginFails(t, serverAt(t, "127.0.0.1:1", SSH{User: "deploy", Identityfile: filepath.Join(dir, "id_rsa")}))
	wantText(t, msg, "needs a passphrase", "ssh-add")
	wantText(t, fix, "ssh-agent", "Docker")

	if err := os.WriteFile(filepath.Join(dir, "config"), []byte("ProxyJump bastion\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	msg, fix = loginFails(t, serverAt(t, "127.0.0.1:1", SSH{User: "deploy"}))
	wantText(t, msg, "ProxyJump bastion")
	wantText(t, fix, "jump host")
}

// A server that accepts the connection and then says nothing must not outlast the context.
func TestNewSSHClientStopsWithItsContext(t *testing.T) {
	sshHome(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := NewSSHClient(ctx, serverAt(t, ln.Addr().String(), SSH{User: "u"})); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
}

func TestIsRemoteHost(t *testing.T) {
	for host, want := range map[string]bool{"": false, "localhost": false, "127.0.0.1": false, "::1": false, "10.0.0.5": true, "web-1.example.com": true} {
		if got := IsRemoteHost(host); got != want {
			t.Errorf("IsRemoteHost(%q) = %v", host, got)
		}
	}
}
