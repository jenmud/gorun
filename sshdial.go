//go:build !js

package gorun

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// NewSSHClient connects to the server over SSH. What the Gorunfile doesn't set (the host's real
// name, user, port and keys) is taken from the server's SSH config file, or ~/.ssh/config, and
// then from what ssh itself falls back on: the user gorun runs as, ssh-agent and the usual keys
// in ~/.ssh.
func NewSSHClient(ctx context.Context, server Server) (*ssh.Client, error) {
	creds := server.SSH
	alias := strings.Trim(cmp.Or(server.Hostname, server.Name), "[]") // [::1] is ::1
	login := &loginError{password: creds.Password != ""}
	password, unset, err := server.password()
	if err != nil {
		return nil, err
	}
	if login.unset = unset; unset != "" {
		login.skipped = append(login.skipped, "$"+unset+", which isn't saved as a secret or set in gorun's environment")
	}

	cfg, err := readSSHConfig(creds.ConfigFile)
	if err != nil {
		login.skipped = append(login.skipped, "the SSH config: "+err.Error())
	}
	get := func(key string) string {
		if cfg == nil {
			return ""
		}
		v, _ := cfg.Get(alias, key)
		return v
	}

	me := localUser()
	login.user = cmp.Or(creds.User, get("User"))
	if login.user == "" {
		login.user, login.guessed = me, true
	}
	host := cmp.Or(strings.ReplaceAll(get("HostName"), "%h", alias), alias)
	port := cmp.Or(creds.Port, 22)
	if p, err := strconv.Atoi(get("Port")); err == nil && creds.Port == 0 {
		port = p
	}
	for _, key := range []string{"ProxyJump", "ProxyCommand"} {
		if v := get(key); v != "" && !strings.EqualFold(v, "none") && login.proxy == "" {
			login.proxy = key + " " + v
		}
	}

	home, _ := os.UserHomeDir()
	tokens := strings.NewReplacer("%%", "%", "%d", home, "%h", host, "%n", alias, "%p", strconv.Itoa(port), "%r", login.user, "%u", me)
	path := func(v string) string { return expandHome(tokens.Replace(v)) }

	keys := &keyring{login: login, agentSock: agentSocket(path(get("IdentityAgent")))}
	defer keys.close()
	if creds.Identityfile != "" {
		err = keys.addExplicit(ctx, creds.Identityfile)
	} else {
		var configured []string
		if cfg != nil {
			// every match, not just the first: a global IdentityFile must not hide the host's own
			configured, _ = cfg.GetAll(alias, "IdentityFile")
		}
		for i := range configured {
			configured[i] = path(configured[i])
		}
		// with a password set, only the keys the SSH config names go before it: a server allows
		// a few tries, and the usual keys could use them up
		keys.addFound(ctx, configured, strings.EqualFold(get("IdentitiesOnly"), "yes"), creds.Password != "")
	}
	if err != nil {
		return nil, err
	}

	var auth []ssh.AuthMethod
	if len(keys.signers) > 0 {
		auth = append(auth, ssh.PublicKeys(keys.signers...))
	}
	if creds.Password != "" {
		auth = append(auth, ssh.Password(password))
	}
	client, err := dialSSH(ctx, net.JoinHostPort(host, strconv.Itoa(port)), &ssh.ClientConfig{
		User:            login.user,
		Auth:            auth,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         30 * time.Second,
	})
	if err != nil {
		login.err, login.refused = err, authRefused(err)
		return nil, login
	}
	return client, nil
}

// dialSSH is ssh.Dial that gives up when ctx is done, also on a server that accepts the
// connection and then says nothing.
func dialSSH(ctx context.Context, addr string, config *ssh.ClientConfig) (*ssh.Client, error) {
	d := net.Dialer{Timeout: config.Timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if !stop() && err == nil { // ctx ended as the login finished
		_ = c.Close()
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("no SSH login from %s: %w", addr, ctx.Err())
		}
		return nil, err
	}
	return ssh.NewClient(c, chans, reqs), nil
}

// authRefused reports whether err is a server that answered and turned the login down.
func authRefused(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "Too many authentication failures")
}

// localUser is who gorun runs as, the user ssh logs in as when none is set.
func localUser() string {
	u, err := user.Current()
	if err != nil {
		return cmp.Or(os.Getenv("USER"), os.Getenv("USERNAME"))
	}
	return u.Username[strings.LastIndex(u.Username, `\`)+1:] // DOMAIN\name on Windows
}

// agentSocket is where ssh-agent listens: the SSH config's IdentityAgent, or $SSH_AUTH_SOCK.
// It is "" when there is none.
func agentSocket(configured string) string {
	switch {
	case configured == "" || configured == "SSH_AUTH_SOCK":
		return os.Getenv("SSH_AUTH_SOCK")
	case strings.EqualFold(configured, "none"):
		return ""
	}
	return os.ExpandEnv(configured)
}
