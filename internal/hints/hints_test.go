package hints

import (
	"strings"
	"testing"
)

func TestFor(t *testing.T) {
	for _, c := range []struct {
		code   int
		output string
		want   string // a word of the hint; "" for none
	}{
		{127, "", "isn't installed"},
		{1, "permission denied\ngorun: $DB_PASSWORD was empty: no secret called DB_PASSWORD is saved, and it isn't set in gorun's environment", "Save the secret"},
		{1, "/bin/sh: 1: jq: not found", "isn't installed"},
		{1, "HTTP/1.1 404: Not Found", ""},
		{100, "E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 1234", "Another package manager"},
		{100, "E: Unable to locate package nginxx", "isn't known"},
		{1, "sudo: a password is required", "NOPASSWD"},
		{1, "mkdir: cannot create directory '/opt/app': Permission denied", "sudo = true"},
		{1, "ssh: handshake failed: ssh: unable to authenticate, attempted methods [none publickey]", "SSH login was refused"},
		{1, "dial tcp 10.0.0.5:22: i/o timeout", "No answer"},
		{7, "curl: (7) Failed to connect to localhost port 8080: Connection refused", "listening"},
		{1, "write /var/log/x: no space left on device", "disk is full"},
		{6, "curl: (6) Could not resolve host: example.invalid", "look up names"},
		{124, "", "ran out of time"},
		{1, "something else went wrong", ""},
	} {
		got := For(c.code, c.output)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("For(%d, %q) = %q, want one with %q", c.code, c.output, got, c.want)
		}
	}
}

func TestTail(t *testing.T) {
	if got := Tail("a\n\nb\nc\n", 2); strings.Join(got, ",") != "b,c" {
		t.Errorf("Tail = %q", got)
	}
}
