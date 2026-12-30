package gorun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// DoctorStatus is how one doctor check came out.
type DoctorStatus string

const (
	DoctorOK   DoctorStatus = "ok"
	DoctorWarn DoctorStatus = "warn" // something a run may trip over
	DoctorFail DoctorStatus = "fail" // a run will fail
)

// DoctorCheck is one thing Doctor looked at on a server.
type DoctorCheck struct {
	Name   string // connect, user, system, sudo, disk, clock or systemd
	Status DoctorStatus
	Detail string // what it found
	Fix    string // what to do about it, when it isn't ok
}

// DoctorReport is everything Doctor found on one server.
type DoctorReport struct {
	Server   string
	Address  string
	Family   string // the distribution family, as DistroFamily names it; empty when unknown
	OS       OS     // what the server's /etc/os-release says; zero when it couldn't be read
	Checks   []DoctorCheck
	Duration time.Duration
}

// Failed reports whether any check failed.
func (r DoctorReport) Failed() bool {
	return slices.ContainsFunc(r.Checks, func(c DoctorCheck) bool { return c.Status == DoctorFail })
}

// Warned reports whether any check warned.
func (r DoctorReport) Warned() bool {
	return slices.ContainsFunc(r.Checks, func(c DoctorCheck) bool { return c.Status == DoctorWarn })
}

// doctorParallel is how many servers Doctor looks at at once.
const doctorParallel = 8

// probeTimeout bounds each command Doctor runs on a server.
const probeTimeout = 15 * time.Second

// Doctor looks at each server a run would use: that it can connect, who it logs in as, which
// distribution it runs, whether sudo works without a password, the disk's free space and the
// clock. It changes nothing on them. onReport, if set, gets each server's report as it is
// done, one call at a time; the reports are returned in the order of servers.
func (c *Config) Doctor(ctx context.Context, servers []Server, onReport func(DoctorReport)) []DoctorReport {
	tasks := map[string][]Task{}
	if pipes, err := c.ServersPipeline(); err == nil {
		for name, s := range pipes {
			tasks[name] = s.Tasks
		}
	}

	reports := make([]DoctorReport, len(servers))
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, doctorParallel)
	for i, s := range servers {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			start := time.Now()
			r := inspectServer(ctx, s, tasks[s.Name])
			r.Duration = time.Since(start)
			mu.Lock()
			defer mu.Unlock()
			reports[i] = r
			if onReport != nil {
				onReport(r)
			}
		})
	}
	wg.Wait()
	return reports
}

// probe runs a command on a server and returns what it printed and its exit code. err is set
// only when the command couldn't run at all.
type probe func(ctx context.Context, command string) (out string, code int, err error)

// probeFor returns the probe that runs commands over client, or on this machine when it is nil.
func probeFor(client *ssh.Client) probe {
	if client == nil {
		return runLocalProbe
	}
	return func(ctx context.Context, command string) (string, int, error) {
		return runRemoteProbe(ctx, client, command)
	}
}

// addCheck adds one check's outcome to a server's report.
type addCheck func(name string, st DoctorStatus, detail, fix string)

// inspectServer runs the checks on s, which runs tasks.
func inspectServer(ctx context.Context, s Server, tasks []Task) DoctorReport {
	needsSudo := slices.ContainsFunc(tasks, func(t Task) bool {
		if t.Sudo {
			return true
		}
		for _, f := range t.VariantFamilies() {
			if v, _ := t.ForOS(OS{Family: f}); v.Sudo {
				return true
			}
		}
		return false
	})
	r := DoctorReport{Server: s.Name, Address: s.Address()}
	add := func(name string, st DoctorStatus, detail, fix string) {
		r.Checks = append(r.Checks, DoctorCheck{name, st, detail, fix})
	}

	var client *ssh.Client
	if s.IsLocal() {
		add("connect", DoctorOK, "this machine, no SSH needed", "")
	} else {
		start := time.Now()
		cctx, cancel := context.WithTimeout(ctx, probeTimeout)
		var err error
		client, err = NewSSHClient(cctx, s)
		cancel()
		if err != nil {
			add("connect", DoctorFail, err.Error(), connectFix(err, s))
			return r
		}
		defer closeSSHClient(client)
		add("connect", DoctorOK, fmt.Sprintf("logged in over SSH in %s", time.Since(start).Round(time.Millisecond)), "")
	}
	run := probeFor(client)

	user := ""
	if out, code, err := run(ctx, "id -un"); err != nil || code != 0 {
		add("user", DoctorWarn, probeFailure(out, code, err), "")
	} else {
		user = strings.TrimSpace(out)
		add("user", DoctorOK, "logs in as "+user, "")
	}

	r.OS = systemCheck(ctx, run, add)
	r.Family = r.OS.Family
	if f, ok := DistroFamily(s.Distro); ok {
		// a run goes by distro, so a server that runs another family would get the wrong part
		if r.Family != "" && r.Family != f {
			add("distro", DoctorWarn, fmt.Sprintf("distro = %q in the Gorunfile, but the server runs %s: a run uses its %s part", s.Distro, FamilyLabel(r.Family), FamilyLabel(f)),
				"Set distro to what the server runs, or remove it so gorun reads /etc/os-release.")
		}
		r.Family = f
	}
	variantCheck(tasks, r.Family, add)
	sudoCheck(ctx, run, add, user, needsSudo, r.Family)
	diskCheck(ctx, run, add)
	clockCheck(ctx, run, add)

	switch _, code, err := run(ctx, "command -v systemctl"); {
	case err != nil:
	case code == 0:
		add("systemd", DoctorOK, "systemd is available", "")
	case r.Family == FamilyAlpine:
		add("systemd", DoctorOK, "OpenRC, as Alpine uses: the catalog's Alpine tasks use rc-service", "")
	default:
		add("systemd", DoctorWarn, "systemctl isn't there", "Tasks that run systemctl (the catalog's service tasks) need systemd; on this server write them for its init system.")
	}
	return r
}

// variantCheck reports the tasks with distribution variants that have no command for family.
func variantCheck(tasks []Task, family string, add addCheck) {
	var missing, fine []string
	for _, t := range tasks {
		if !t.HasVariants() {
			continue
		}
		if _, err := t.ForOS(OS{Family: family}); err != nil {
			missing = append(missing, t.Name)
		} else {
			fine = append(fine, t.Name)
		}
	}
	label := cmp.Or(FamilyLabel(family), "this distribution")
	switch {
	case len(missing) > 0:
		add("tasks", DoctorFail, fmt.Sprintf("%s %s no command for %s, so a run fails on this server before any of its tasks start", strings.Join(missing, ", "), plural(len(missing), "has", "have"), label),
			fmt.Sprintf("Give each a [tasks.<name>.%s] part, or a cmd that works on every distribution.", cmp.Or(family, "<family>")))
	case len(fine) > 0:
		add("tasks", DoctorOK, fmt.Sprintf("every task written per distribution has a command for %s", label), "")
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// systemCheck reads the server's distribution and returns it. Its Family is "" when the
// catalog has no tasks for it.
func systemCheck(ctx context.Context, run probe, add addCheck) OS {
	sys, err := readOS(ctx, run)
	if err != nil {
		add("system", DoctorWarn, err.Error(), "")
		return OS{}
	}
	pretty := sys.Name
	family, ok, reason := SupportedRelease(sys.ID, sys.Version, sys.Like...)
	sys.Family = family
	switch {
	case ok:
		add("system", DoctorOK, fmt.Sprintf("%s: the library's %s tasks fit it", pretty, FamilyLabel(family)), "")
	case family != "":
		add("system", DoctorWarn, pretty+": "+reason, fmt.Sprintf("The library's %s tasks are written and tested for %s. Upgrade the server, or write its tasks yourself: on an old release a task can fail at its first step, such as apt-get update on an end-of-life Ubuntu.", FamilyLabel(family), supportedReleases(family)))
	default:
		add("system", DoctorWarn, pretty+": "+reason, "The library has tasks for Ubuntu and Debian, RHEL and its rebuilds, Alpine and Arch; write this server's tasks for its own package manager.")
	}
	return sys
}

func sudoCheck(ctx context.Context, run probe, add addCheck, user string, needsSudo bool, family string) {
	if user == "root" {
		add("sudo", DoctorOK, "logs in as root, so sudo isn't needed", "")
		return
	}
	if _, code, err := run(ctx, "sudo -n true"); err == nil && code == 0 {
		add("sudo", DoctorOK, "sudo works without a password", "")
		return
	}
	status, detail := DoctorWarn, "sudo asks for a password or isn't installed; no task here uses sudo"
	if needsSudo {
		status, detail = DoctorFail, "sudo asks for a password or isn't installed, and tasks use sudo = true"
	}
	who := cmp.Or(user, "the SSH user")
	fix := fmt.Sprintf("Give %s passwordless sudo: as root on the server run `echo '%s ALL=(ALL) NOPASSWD:ALL' > /etc/sudoers.d/gorun && chmod 440 /etc/sudoers.d/gorun`, or log in as root.", who, cmp.Or(user, "USER"))
	if family == FamilyAlpine {
		fix = "Alpine has no sudo until it is installed: as root run `apk add sudo`, then " + strings.TrimPrefix(fix, fmt.Sprintf("Give %s passwordless sudo: as root on the server run ", who))
	}
	add("sudo", status, detail, fix)
}

func diskCheck(ctx context.Context, run probe, add addCheck) {
	out, code, err := run(ctx, `df -P / | awk 'NR==2 {print $5, $4}'`)
	if err != nil || code != 0 {
		add("disk", DoctorWarn, "can't read disk usage: "+probeFailure(out, code, err), "")
		return
	}
	var pct, freeKB int
	if _, err := fmt.Sscanf(strings.TrimSpace(out), "%d%% %d", &pct, &freeKB); err != nil {
		add("disk", DoctorWarn, "unexpected df output: "+strings.TrimSpace(out), "")
		return
	}
	detail := fmt.Sprintf("/ is %d%% full, %d MB free", pct, freeKB/1024)
	switch {
	case pct >= 95:
		add("disk", DoctorFail, detail, "Free space before running: `sudo apt-get clean`, `sudo journalctl --vacuum-size=200M`, and `du -xh / --max-depth=2 | sort -h | tail` shows what is big.")
	case pct >= 85:
		add("disk", DoctorWarn, detail, "Installs and downloads may fill it: see what is big with `du -xh / --max-depth=2 | sort -h | tail`.")
	default:
		add("disk", DoctorOK, detail, "")
	}
}

func clockCheck(ctx context.Context, run probe, add addCheck) {
	before := time.Now()
	out, code, err := run(ctx, "date +%s")
	after := time.Now()
	if err != nil || code != 0 {
		add("clock", DoctorWarn, "can't read the clock: "+probeFailure(out, code, err), "")
		return
	}
	secs, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		add("clock", DoctorWarn, "unexpected date output: "+strings.TrimSpace(out), "")
		return
	}
	skew := time.Unix(secs, 0).Sub(before.Add(after.Sub(before) / 2)).Round(time.Second)
	detail := fmt.Sprintf("%s apart from this machine", skew.Abs())
	switch {
	case skew.Abs() > 5*time.Minute:
		add("clock", DoctorFail, detail, "A clock this far off breaks TLS and apt's signature checks: `sudo timedatectl set-ntp true`, or run the catalog's chrony task.")
	case skew.Abs() > 30*time.Second:
		add("clock", DoctorWarn, detail, "Keep clocks in sync with chrony or systemd-timesyncd: `timedatectl status` shows whether NTP is on.")
	default:
		add("clock", DoctorOK, detail, "")
	}
}

func runRemoteProbe(ctx context.Context, client *ssh.Client, command string) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	session, closeSession, err := newSession(ctx, client)
	if err != nil {
		return "", 0, err
	}
	defer closeSession()
	stop := context.AfterFunc(ctx, func() { _ = session.Close() })
	defer stop()
	out, err := session.Output(command)
	var exit *ssh.ExitError
	if errors.As(err, &exit) {
		return string(out), exit.ExitStatus(), nil
	}
	if err != nil && ctx.Err() != nil {
		err = fmt.Errorf("no answer in %s", probeTimeout)
	}
	return string(out), 0, err
}

// probeFailure says why a probe didn't give an answer.
func probeFailure(out string, code int, err error) string {
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("exit code %d %s", code, strings.TrimSpace(out))
}

// connectFix says what to try for an SSH connection error.
func connectFix(err error, s Server) string {
	msg := err.Error()
	addr := s.Address()
	login := sshCommand(s)
	var tried *loginError
	switch {
	case errors.As(err, &tried) && tried.refused:
		return loginFix(tried, s)
	case strings.Contains(msg, "needs a passphrase"):
		return "gorun can't ask for a key's passphrase, so it uses ssh-agent: add the key with ssh-add and start gorun from the same terminal. " + noAgentFix
	case tried != nil && tried.proxy != "":
		return "gorun connects straight to the server, not through " + tried.proxy + ". Run gorun on a machine that reaches " + addr + " directly, such as the jump host."
	case strings.Contains(msg, "connection refused"):
		return "Nothing is listening on " + addr + ": is sshd running (`systemctl status ssh`), and is the port right?"
	case strings.Contains(msg, "no such host") || strings.Contains(msg, "lookup"):
		return "The name doesn't resolve: check the hostname, or use the server's IP address."
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline") || strings.Contains(msg, "unreachable"):
		return "No answer from " + addr + ": check the address, that the machine is up, and that a firewall allows the SSH port from here."
	default:
		return "Try `" + login + "` from this machine to see the same error with more detail."
	}
}

// noAgentFix is what to do where there is no ssh-agent.
const noAgentFix = "Where there is no agent, such as in Docker or a service, give gorun a key without a passphrase (identityfile)."

// loginFix says what to do about a login the server refused, from what gorun tried.
func loginFix(e *loginError, s Server) string {
	login := sshCommand(s)
	fix := ""
	switch {
	case strings.Contains(e.err.Error(), "Too many authentication failures"):
		return "The server hung up before the right key's turn. Name it as identityfile for " + s.Name + ", and gorun offers only that one."
	case e.unset != "":
		fix = "Nothing is saved as the secret " + e.unset + ", which " + s.Name + "'s password names. Save it on the Secrets page, or with `gorun secret set " + strings.ToUpper(e.unset) + "`."
	case e.password && len(e.offered) == 0:
		fix = "The server refused the password. Check it and the username for " + s.Name + ", or log in with a key."
	case e.encrypted != "":
		fix = "The key " + e.encrypted + " needs a passphrase, which gorun can't ask for. Run `ssh-add " + e.encrypted + "`, start gorun from the same terminal and check again. " + noAgentFix
	case len(e.offered) == 0:
		fix = "gorun found no SSH key: it looks in " + expandHome("~/.ssh") + " and in ssh-agent"
		if e.noAgent != "" {
			fix += " (" + e.noAgent + ")"
		}
		fix += ". Name your key as identityfile for " + s.Name + ", or make one with `ssh-keygen -t ed25519` and put it on the server with `ssh-copy-id " + strings.TrimPrefix(login, "ssh ") + "`."
	default:
		fix = "The server doesn't accept these keys for " + e.user + ". If `" + login + "` asks for a password, put your key on the server with `ssh-copy-id " + strings.TrimPrefix(login, "ssh ") + "`. If it logs in, `" + login + " -v` shows which key it used: name that one as identityfile."
	}
	if e.guessed {
		fix = fmt.Sprintf("No username is set, so gorun logged in as %s, who it runs as: set username if you log in as someone else. ", e.user) + fix
	}
	return fix
}

// sshCommand is the ssh command that opens the same login by hand.
func sshCommand(s Server) string {
	host := cmp.Or(s.Hostname, s.Name)
	if s.SSH.User != "" {
		host = s.SSH.User + "@" + host
	}
	cmd := "ssh"
	if s.SSH.Port != 0 && s.SSH.Port != 22 {
		cmd += " -p " + strconv.Itoa(s.SSH.Port)
	}
	if s.SSH.Identityfile != "" {
		cmd += " -i " + s.SSH.Identityfile
	}
	return cmd + " " + host
}
