package gorun

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// InitServer is a server for a new Gorunfile.
type InitServer struct {
	Name string // the <name> in [servers.hosts.<name>]
	Host string // hostname or IP address
	Port int    // 0 means 22
}

// InitEntry is a catalog entry to add to a new Gorunfile, with the values for its params.
type InitEntry struct {
	ID     string
	Params map[string]string
}

// InitSpec is what gorun init, and the web UI's New Gorunfile page, asks for: a title, the
// servers, their distribution, how to log in to them, and which catalog tasks to start with.
type InitSpec struct {
	Title   string
	Distro  string // the servers' distribution or family, such as ubuntu or rocky; empty or "any" writes every family's commands
	User    string // the SSH user, for every server
	Key     string // the SSH private key, for every server; empty uses the SSH agent and default keys
	Servers []InitServer
	Entries []InitEntry
}

var (
	initHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	initName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	initUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)
	initPath = regexp.MustCompile(`^[A-Za-z0-9~/._-][A-Za-z0-9~/._ -]*$`)
)

// ParseInitServers reads servers from text, separated by commas, spaces or new lines. Each is
// host, host:port or name=host[:port]; without a name, the name is the host with its dots
// turned into dashes.
func ParseInitServers(text string) ([]InitServer, error) {
	var out []InitServer
	seen := map[string]bool{}
	for _, field := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' || r == '\r' }) {
		name, host, _ := strings.Cut(field, "=")
		if host == "" {
			name, host = "", name
		}
		port := 0
		if h, p, ok := strings.Cut(host, ":"); ok {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return nil, fmt.Errorf("%q: %q isn't a port", field, p)
			}
			host, port = h, n
		}
		if !initHost.MatchString(host) {
			return nil, fmt.Errorf("%q isn't a hostname or address", host)
		}
		name = cmp.Or(name, strings.ReplaceAll(host, ".", "-"))
		if !initName.MatchString(name) {
			return nil, fmt.Errorf("%q isn't a usable server name: use letters, digits, - and _", name)
		}
		if seen[name] {
			return nil, fmt.Errorf("two servers are called %s", name)
		}
		seen[name] = true
		out = append(out, InitServer{Name: name, Host: host, Port: port})
	}
	return out, nil
}

// InitFamily returns the family a distro names for init, -add and the library pages: "" for
// every family when distro is empty or "any".
func InitFamily(distro string) (string, error) {
	if distro == "" || strings.EqualFold(distro, "any") {
		return "", nil
	}
	family, ok := DistroFamily(distro)
	if !ok {
		return "", fmt.Errorf("%q isn't a distribution the catalog knows: use %s, or any", distro, strings.Join(Families, ", "))
	}
	return family, nil
}

// Gorunfile writes the new Gorunfile's text, and checks that it loads.
func (s InitSpec) Gorunfile() (string, error) {
	if len(s.Servers) == 0 {
		return "", fmt.Errorf("add at least one server")
	}
	if s.User != "" && !initUser.MatchString(s.User) {
		return "", fmt.Errorf("%q isn't a Linux user name", s.User)
	}
	if s.Key != "" && !initPath.MatchString(s.Key) {
		return "", fmt.Errorf("%q isn't a usable key path", s.Key)
	}
	family, err := InitFamily(s.Distro)
	if err != nil {
		return "", err
	}
	title := cmp.Or(strings.TrimSpace(s.Title), "My servers")
	if strings.ContainsAny(title, "\r\n") {
		return "", fmt.Errorf("the title is one line")
	}

	var tasks strings.Builder
	var names []string
	for _, e := range s.Entries {
		entry, ok := CatalogEntryByID(e.ID)
		if !ok {
			return "", fmt.Errorf("the catalog has no %q", e.ID)
		}
		text, err := entry.Render(family, e.Params)
		if err != nil {
			return "", err
		}
		got, _ := entry.TaskNames(family, e.Params)
		for _, n := range got {
			if slices.Contains(names, n) {
				return "", fmt.Errorf("%s defines the task %s, which another entry already did: give it another name", e.ID, n)
			}
		}
		names = append(names, got...)
		fmt.Fprintf(&tasks, "# %s\n%s\n", entry.Title, strings.TrimSpace(text))
		tasks.WriteString("\n")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Written by gorun init. Run it with:  gorun Gorunfile\n# Every option is described by:         gorun -dump\n\ntitle = %s\n\n", strconv.Quote(title))
	if len(names) > 0 {
		b.WriteString("[servers]\ntasks = [\"@setup\"]\n\n")
	}
	if family == "" {
		b.WriteString("# gorun reads each server's /etc/os-release and runs the part of each task written for its\n# distribution: [tasks.<name>.debian], .redhat, .alpine or .arch.\n[server_groups.linux]\ntags = [\"linux\"]\n")
	} else {
		fmt.Fprintf(&b, "# The servers run %s: the tasks below are written for it.\n[server_groups.linux]\ntags = [\"linux\", %s]\n", FamilyLabel(family), strconv.Quote(family))
	}
	// a server with no SSH settings at all runs on this machine, so there is always one
	b.WriteString("\n[server_groups.linux.ssh]\n")
	if s.User != "" {
		fmt.Fprintf(&b, "username = %s\n", strconv.Quote(s.User))
	}
	if s.Key != "" {
		fmt.Fprintf(&b, "identityfile = %s\n", strconv.Quote(s.Key))
	}
	if s.User == "" && s.Key == "" {
		b.WriteString("config_file = \"~/.ssh/config\"  # your SSH config fills in the user and key\n")
	}
	for _, srv := range s.Servers {
		fmt.Fprintf(&b, "\n[servers.hosts.%s]\nhostname = %s\ngroups = [\"linux\"]\n", srv.Name, strconv.Quote(srv.Host))
		if srv.Port != 0 && srv.Port != 22 {
			fmt.Fprintf(&b, "\n[servers.hosts.%s.ssh]\nport = %d\n", srv.Name, srv.Port)
		}
	}
	if len(names) > 0 {
		quoted := make([]string, len(names))
		for i, n := range names {
			quoted[i] = strconv.Quote(n)
		}
		fmt.Fprintf(&b, "\n[bundles.setup]\ndescription = \"What every server gets\"\ntasks = [%s]\n\n%s", strings.Join(quoted, ", "), tasks.String())
	}

	text := strings.TrimRight(b.String(), "\n") + "\n"
	var check Config
	if err := check.Load(strings.NewReader(text)); err != nil {
		return "", fmt.Errorf("the Gorunfile it wrote doesn't load: %w", err)
	}
	return text, nil
}
