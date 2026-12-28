//go:build !js

package gorun

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
)

// NewSSHClient connects to the server over SSH. What the Gorunfile doesn't set (the host's real
// name, user, port and keys) is taken from the server's SSH config file, or ~/.ssh/config.
func NewSSHClient(ctx context.Context, server Server) (*ssh.Client, error) {
	creds := server.SSH
	host := cmp.Or(server.Hostname, server.Name)
	var configKeys []string
	if cfg := readSSHConfig(creds.ConfigFile); cfg != nil {
		alias := host
		get := func(key string) string { v, _ := cfg.Get(alias, key); return v }
		host = cmp.Or(get("HostName"), alias)
		creds.User = cmp.Or(creds.User, get("User"))
		if port, err := strconv.Atoi(get("Port")); err == nil && creds.Port == 0 {
			creds.Port = port
		}
		if creds.Identityfile == "" {
			// every match, not just the first: a global IdentityFile must not hide the host's own
			configKeys, _ = cfg.GetAll(alias, "IdentityFile")
		}
	}

	var auth []ssh.AuthMethod
	signers, err := identitySigners(creds.Identityfile, configKeys)
	if err != nil {
		return nil, err
	}
	if len(signers) > 0 {
		auth = append(auth, ssh.PublicKeys(signers...))
	}
	if creds.Password != "" {
		auth = append(auth, ssh.Password(creds.Password))
	}

	client, err := ssh.Dial("tcp", fmt.Sprintf("%s:%d", host, cmp.Or(creds.Port, 22)), &ssh.ClientConfig{
		User:            creds.User,
		Auth:            auth,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         30 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("error creating SSH client: %w", err)
	}
	return client, nil
}
