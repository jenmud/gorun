// Package hints suggests a fix for a failed command from its exit code and what it printed.
// It knows the common causes on Linux servers; anything else gets no hint rather than a guess.
package hints

import (
	"regexp"
	"strings"
)

type rule struct {
	match *regexp.Regexp
	code  int // matches this exit code too; 0 for none
	hint  string
}

// rules are tried in order, so the more specific ones come first.
var rules = []rule{
	{re(`gorun: \$\S+ was empty: no secret called`), 0,
		"The task got an empty value. Save the secret named here on the Secrets page, or with gorun secret set and its name, then run again."},
	{re(`sudo: (a password is required|a terminal is required|\d+ incorrect password)`), 0,
		"sudo asks for a password for this user. Allow it without one (a file in /etc/sudoers.d with NOPASSWD), or log in as root. gorun doctor checks this."},
	{re(`could not get lock|is held by process|unable to acquire the dpkg frontend lock|another app is currently holding the yum lock|waiting for process with pid`), 0,
		"Another package manager is running, often the automatic updates on a new server. Run again in a minute, or give the task retries = 3 and retry_delay = \"30s\"."},
	{re(`dpkg was interrupted`), 0,
		"An earlier install was cut short. Run `sudo dpkg --configure -a` on the server, then run again."},
	{re(`unable to locate package|no match for argument|no package .* available|has no installation candidate|target not found|ERROR: unable to select packages`), 0,
		"The package isn't known here: check its name for this distribution, and refresh the package lists first (apt-get update, dnf makecache, apk update)."},
	{re(`no space left on device|disk quota exceeded`), 0,
		"The disk is full. Free some space (`df -h` shows where; `journalctl --vacuum-size=200M` and `docker system prune` often help), then run again."},
	{re(`temporary failure in name resolution|could not resolve host|name or service not known|no address associated with hostname`), 0,
		"The server can't look up names. Check its DNS (/etc/resolv.conf, `resolvectl status`) and that it can reach the network."},
	{re(`(ssh|identityfile|handshake).*needs a passphrase`), 0,
		"gorun can't ask for a key's passphrase. Run ssh-add with the key named here, start gorun from the same terminal and run again. In Docker or a service, use a key without a passphrase."},
	{re(`no SSH key to offer`), 0,
		"gorun found no SSH key. Name yours as identityfile in the server's ssh table, or make one with `ssh-keygen -t ed25519` and put it on the server with ssh-copy-id."},
	{re(`too many authentication failures`), 0,
		"The server hung up before the right key's turn. Name it as identityfile in the server's ssh table, and gorun offers only that one."},
	{re(`your SSH config reaches it with Proxy`), 0,
		"gorun connects straight to the server and doesn't use ProxyJump or ProxyCommand. Run it on a machine that reaches the server directly."},
	{re(`unable to authenticate|no supported methods remain|permission denied \(publickey`), 0,
		"The SSH login was refused. Check the username and key for this server, and that the key's public half is in ~/.ssh/authorized_keys there. gorun doctor shows the same error."},
	{re(`(dial tcp|ssh).*(i/o timeout|no route to host|network is unreachable)`), 0,
		"No answer from the server: check the address, that it is up, and that a firewall allows SSH from here."},
	{re(`(dial tcp|ssh).*connection refused`), 0,
		"Nothing is listening for SSH there: check sshd is running and the port is right."},
	{re(`are you root|must be run as root|must be root|requires root|permission denied|operation not permitted|access denied|eacces`), 126,
		"The command needs more rights than the login user has. Add sudo = true to the task, or fix the file's owner or mode."},
	{re(`command not found|sh: (\d+: )?\S+: not found|executable file not found`), 127,
		"The program isn't installed on the server, or isn't on the login user's PATH. Install it in a task this one depends_on, or use its full path."},
	{re(`connection refused`), 0,
		"Nothing answered on that address and port: is the service running and listening there (`ss -ltnp`)?"},
	{re(`timed out|deadline exceeded`), 124,
		"It ran out of time. Raise the task's timeout, or find out what it waits on."},
}

func re(s string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + s) }

// For returns a fix for a command that failed with exitCode and printed output, or "" when it
// doesn't recognise the cause.
func For(exitCode int, output string) string {
	for _, r := range rules {
		if r.match.MatchString(output) || (r.code != 0 && r.code == exitCode) {
			return r.hint
		}
	}
	return ""
}

// Tail is the last n non-empty lines of text, for showing the end of a long output.
func Tail(text string, n int) []string {
	var lines []string
	for _, ln := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if strings.TrimSpace(ln) != "" {
			lines = append(lines, strings.TrimRight(ln, " \r\t"))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
