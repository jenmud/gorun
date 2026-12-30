package gorun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	sshconfig "github.com/kevinburke/ssh_config"
	"golang.org/x/crypto/ssh"
)

// SSH is how gorun connects to a server. A server with none of it set runs on this machine. What
// is left out is found as ssh finds it: see NewSSHClient.
type SSH struct {
	User         string `toml:"username,omitempty"`
	Password     string `toml:"password,omitempty"`
	Port         int    `toml:"port,omitzero"`
	Identityfile string `toml:"identityfile,omitempty"`
	// ConfigFile is an OpenSSH config file to fill the gaps from; Config is another name for it.
	ConfigFile string `toml:"config_file,omitempty"`
	Config     string `toml:"config,omitempty"`
}

// readSSHConfig reads the OpenSSH config at path, or ~/.ssh/config when path is empty. It
// returns nil when there is none to read, with an error unless ~/.ssh/config just isn't there.
func readSSHConfig(path string) (*sshconfig.Config, error) {
	usual := expandHome("~/.ssh/config")
	path = expandHome(cmp.Or(path, usual))
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) && path == usual {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	cfg, err := sshconfig.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// loginError is an SSH connection that failed, with what gorun tried, so that people see why
// without running ssh -v.
type loginError struct {
	err       error
	user      string
	guessed   bool     // no username was set, so user is who gorun runs as
	refused   bool     // the server answered, but let nobody in
	password  bool     // a password was tried too
	unset     string   // the secret the password names, when nothing is saved under it
	offered   []string // the keys the server was offered
	skipped   []string // what couldn't be used, and why
	encrypted string   // the first key left out because it needs a passphrase
	noAgent   string   // why ssh-agent wasn't asked; "" when it was
	proxy     string   // the ProxyJump or ProxyCommand the SSH config has, which gorun doesn't use
}

func (e *loginError) Unwrap() error { return e.err }

func (e *loginError) Error() string {
	msg := "error creating SSH client: " + e.err.Error()
	if !e.refused {
		if e.proxy != "" {
			msg += " (your SSH config reaches it with " + e.proxy + ", which gorun doesn't use)"
		}
		return msg
	}
	tried := slices.Clone(e.offered)
	if e.password {
		tried = append(tried, "a password")
	}
	if len(tried) == 0 {
		tried = []string{"no SSH key to offer"}
	}
	msg += fmt.Sprintf(" (user %q; tried: %s", e.user, strings.Join(tried, ", "))
	if len(e.skipped) > 0 {
		msg += "; skipped: " + strings.Join(e.skipped, ", ")
	}
	return msg + ")"
}

// expandHome expands the leading ~/ that ssh_config values may have.
func expandHome(path string) string {
	if !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[2:])
}

// maxSessions is how many sessions gorun opens at once on one SSH connection.
// OpenSSH's sshd allows 10 by default (MaxSessions) and rejects any more with
// "open failed", so tasks beyond that wait for a free session instead.
const maxSessions = 10

// sessionSlots holds a semaphore of maxSessions slots per SSH connection.
var sessionSlots sync.Map // *ssh.Client -> chan struct{}

// slotsFor returns the session semaphore of client.
func slotsFor(client *ssh.Client) chan struct{} {
	v, _ := sessionSlots.LoadOrStore(client, make(chan struct{}, maxSessions))
	return v.(chan struct{})
}

// closeSSHClient closes client and forgets its session slots.
func closeSSHClient(client *ssh.Client) error {
	if client == nil { // WebAssembly, where NewSSHClient connects to nothing
		return nil
	}
	sessionSlots.Delete(client)
	return client.Close()
}

// newSession opens a session on client once one of its maxSessions slots is
// free. The returned close func closes the session and frees the slot.
//
// A server configured with a lower MaxSessions, or one that hasn't finished
// tearing down a just-closed session, rejects the open with "open failed";
// that is retried with backoff until ctx is done.
func newSession(ctx context.Context, client *ssh.Client) (*ssh.Session, func(), error) {
	slots := slotsFor(client)
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}

	backoff := 20 * time.Millisecond
	for attempt := 1; ; attempt++ {
		session, err := client.NewSession()
		if err == nil {
			var once sync.Once
			return session, func() {
				once.Do(func() {
					_ = session.Close()
					<-slots
				})
			}, nil
		}

		var openErr *ssh.OpenChannelError
		if !errors.As(err, &openErr) || openErr.Reason != ssh.ConnectionFailed || attempt >= 30 {
			<-slots
			return nil, nil, err
		}
		select {
		case <-time.After(backoff):
			backoff = min(2*backoff, time.Second)
		case <-ctx.Done():
			<-slots
			return nil, nil, ctx.Err()
		}
	}
}
