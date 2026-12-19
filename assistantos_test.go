package gorun

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestServerDistro(t *testing.T) {
	read := OS{ID: "rocky", Name: "Rocky Linux 9.4", Family: FamilyRedHat}
	for _, tc := range []struct {
		name   string
		server Server
		want   string
	}{
		{"distro setting", Server{Distro: "ubuntu"}, "ubuntu (family debian)"},
		{"distro wins over what was read", Server{Distro: "ubuntu", OS: read}, "ubuntu (family debian)"},
		{"read name kept when it agrees", Server{Distro: "rhel", OS: read}, "Rocky Linux 9.4 (family redhat)"},
		{"read", Server{OS: read}, "Rocky Linux 9.4 (family redhat)"},
		{"family tag", Server{Tags: []string{"web", "alpine"}}, "family alpine (Alpine)"},
		{"unknown family", Server{OS: OS{ID: "opensuse-leap", Name: "openSUSE Leap 15.6"}}, "openSUSE Leap 15.6 (no family gorun knows)"},
	} {
		o, ok := ServerDistro(tc.server)
		if got := DescribeOS(o); !ok || got != tc.want {
			t.Errorf("%s: ServerDistro() = %q, %v; want %q", tc.name, got, ok, tc.want)
		}
	}
	if _, ok := ServerDistro(Server{Tags: []string{"web"}}); ok {
		t.Error("ServerDistro() knows a server nothing describes")
	}
}

func TestDistroNote(t *testing.T) {
	if got := DistroNote(&Config{}); got != "" {
		t.Errorf("DistroNote() with no servers = %q", got)
	}
	none := DistroNote(&Config{Servers: []Server{{Name: "web"}, {Name: "db"}}})
	if !strings.Contains(none, "can't tell which distribution web, db run") || !strings.Contains(none, "Ubuntu and Debian") {
		t.Errorf("DistroNote() with no family known = %q", none)
	}
	one := DistroNote(&Config{Servers: []Server{{Name: "db", Distro: "rocky"}, {Name: "web"}}})
	if !strings.Contains(one, "all run RHEL, Rocky, Alma, Fedora") || !strings.Contains(one, "dnf install") || !strings.Contains(one, "no per-distribution parts") || !strings.Contains(one, "can't tell which distribution web runs") {
		t.Errorf("DistroNote() for one family = %q", one)
	}
	mixed := DistroNote(&Config{Servers: []Server{{Name: "web-1", Distro: "ubuntu"}, {Name: "db-1", Distro: "rocky"}, {Name: "web-2", Tags: []string{"debian"}}}})
	for _, want := range []string{"more than one distribution family", "debian (Ubuntu, Debian) on web-1, web-2", "redhat (RHEL, Rocky, Alma, Fedora) on db-1", "part for each of debian and redhat"} {
		if !strings.Contains(mixed, want) {
			t.Errorf("DistroNote() for two families lacks %q:\n%s", want, mixed)
		}
	}
}

func TestCheckDistros(t *testing.T) {
	rocky := &Config{Servers: []Server{{Name: "db", Distro: "rocky"}}}
	mixed := &Config{Servers: []Server{{Name: "db", Distro: "rocky"}, {Name: "web", Distro: "ubuntu"}}}
	apt := "[tasks.jq]\ncheck = \"dpkg -s jq\"\ncmd = \"apt-get install -y jq\"\nverify = \"jq --version\"\n"
	parts := "[tasks.jq]\nverify = \"jq --version\"\n[tasks.jq.debian]\ncheck = \"dpkg -s jq\"\ncmd = \"apt-get install -y jq\"\n[tasks.jq.redhat]\ncheck = \"rpm -q jq\"\ncmd = \"dnf install -y jq\"\n"
	swapped := strings.Replace(parts, "dnf install -y jq", "apt-get install -y jq", 1)
	for _, tc := range []struct {
		name, text string
		cfg        *Config
		want       string // part of the error; "" for none
	}{
		{"apt with nothing known", apt, nil, ""},
		{"apt on a Debian server among others", apt, mixed, ""},
		{"apt where no server runs Debian", apt, rocky, "no server here runs Ubuntu, Debian: they run RHEL, Rocky, Alma, Fedora (family redhat), so use dnf install -y"},
		{"apt on a local task", strings.Replace(apt, "[tasks.jq]\n", "[tasks.jq]\nlocal = true\n", 1), rocky, ""},
		{"a part per family", parts, rocky, ""},
		{"apt in the redhat part", swapped, nil, "task jq's redhat part uses apt-get"},
	} {
		err := CheckDistros(tc.text, tc.cfg)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: CheckDistros() = %v", tc.name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: CheckDistros() = %v, want %q", tc.name, err, tc.want)
		}
	}
}

// The model is told what the servers run, and asked again when its task can't run on them.
func TestGenerateTasksUsesTheServersDistribution(t *testing.T) {
	dnf := "[tasks.jq]\ndescription = \"Install jq\"\ncheck = \"rpm -q jq\"\ncmd = \"dnf install -y jq\"\nverify = \"jq --version\"\nsudo = true\n"
	apt := strings.NewReplacer("rpm -q", "dpkg -s", "dnf", "apt-get").Replace(dnf)
	srv, got := fakeModel(t, apt, dnf)
	cfg := &Config{Servers: []Server{{Name: "db", Hostname: "db.example", SSH: SSH{User: "ops"}, Distro: "rocky"}}}
	text, err := Assistant{URL: srv.URL + "/v1"}.GenerateTasks(context.Background(), "install jq", cfg)
	if err != nil || !strings.Contains(text, "dnf install") {
		t.Fatalf("GenerateTasks() = %q, %v", text, err)
	}
	if !strings.Contains((*got)[0][0].Content, "all run RHEL, Rocky, Alma, Fedora") {
		t.Errorf("system prompt lacks the servers' distribution:\n%s", (*got)[0][0].Content)
	}
	if retry := (*got)[1]; !strings.Contains(retry[len(retry)-1].Content, "no server here runs Ubuntu, Debian") {
		t.Errorf("retry = %q", retry[len(retry)-1].Content)
	}
}

// TaskFormat's own example of parts per family loads and passes the check.
func TestTaskFormatPartsExample(t *testing.T) {
	start := strings.Index(TaskFormat, "[tasks.chrony-install]")
	end := strings.Index(TaskFormat, "\nTo run a task")
	text, err := ExtractTasks(TaskFormat[start:end], nil)
	if err != nil {
		t.Fatal(err)
	}
	mixed := &Config{Servers: []Server{{Name: "db", Distro: "rocky"}, {Name: "web", Distro: "ubuntu"}}}
	if err := CheckDistros(text, mixed); err != nil {
		t.Error(err)
	}
}

func TestReadServerOSLocal(t *testing.T) {
	if _, err := os.Stat("/etc/os-release"); err != nil {
		t.Skip("this machine has no /etc/os-release")
	}
	o, err := ReadServerOS(context.Background(), Server{Name: "here"})
	if err != nil || o.ID == "" {
		t.Fatalf("ReadServerOS() = %+v, %v", o, err)
	}
}
