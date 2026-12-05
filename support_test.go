package gorun

import (
	"context"
	"strings"
	"testing"
)

func TestSupportedRelease(t *testing.T) {
	for _, tc := range []struct {
		id, version string
		likes       []string
		family      string
		ok          bool
		reason      string
	}{
		{"ubuntu", "24.04", nil, FamilyDebian, true, ""},
		{"ubuntu", "22.04", nil, FamilyDebian, true, ""},
		{"ubuntu", "16.04", nil, FamilyDebian, false, "older than 22.04"},
		{"debian", "11", nil, FamilyDebian, false, "older than 12"},
		{"rocky", "9.4", nil, FamilyRedHat, true, ""},
		{"rocky", "7.9", nil, FamilyRedHat, false, "older than 8"},
		{"fedora", "41", nil, FamilyRedHat, true, ""},
		{"alpine", "3.20.1", nil, FamilyAlpine, true, ""},
		{"alpine", "3.16", nil, FamilyAlpine, false, "older than 3.18"},
		{"arch", "", nil, FamilyArch, true, ""},
		{"manjaro", "", nil, FamilyArch, true, ""},
		{"linuxmint", "21", []string{"ubuntu"}, FamilyDebian, false, "isn't a release the catalog is written for"},
		{"opensuse-leap", "15.5", []string{"suse"}, "", false, "isn't a distribution the catalog has tasks for"},
		{"rocky", "", nil, FamilyRedHat, false, "doesn't say which release"},
	} {
		family, ok, reason := SupportedRelease(tc.id, tc.version, tc.likes...)
		if family != tc.family || ok != tc.ok || !strings.Contains(reason, tc.reason) && tc.reason != "" || (tc.reason == "" && reason != "") {
			t.Errorf("SupportedRelease(%s %s) = %q, %v, %q; want %q, %v, %q", tc.id, tc.version, family, ok, reason, tc.family, tc.ok, tc.reason)
		}
	}
}

func TestCompareReleases(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"22.04", "22.04", 0}, {"9.10", "9.9", 1}, {"9.9", "9.10", -1},
		{"3.20.1", "3.18", 1}, {"3.18", "3.20.1", -1}, {"12", "12.0", 0},
	} {
		if got := compareReleases(tc.a, tc.b); got != tc.want {
			t.Errorf("compareReleases(%s, %s) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// systemFake answers the system check's probe with one os-release line.
func systemFake(line string) probe {
	return func(context.Context, string) (string, int, error) { return line, 0, nil }
}

func runSystemCheck(run probe) []DoctorCheck {
	var checks []DoctorCheck
	systemCheck(context.Background(), run, func(name string, st DoctorStatus, detail, fix string) {
		checks = append(checks, DoctorCheck{name, st, detail, fix})
	})
	return checks
}

func TestDoctorWarnsOnUnsupportedRelease(t *testing.T) {
	ok := runSystemCheck(systemFake("Ubuntu 24.04 LTS|ubuntu|debian|24.04\n"))
	if len(ok) != 1 || ok[0].Status != DoctorOK {
		t.Fatalf("supported: %+v", ok)
	}
	old := runSystemCheck(systemFake("Ubuntu 16.04.7 LTS|ubuntu|debian|16.04\n"))
	if len(old) != 1 || old[0].Status != DoctorWarn || !strings.Contains(old[0].Detail, "older than 22.04") || !strings.Contains(old[0].Fix, "Ubuntu 22.04 and newer") {
		t.Errorf("old Ubuntu: %+v", old)
	}
	other := runSystemCheck(systemFake("openSUSE Leap 15.5|opensuse-leap|suse|15.5\n"))
	if len(other) != 1 || other[0].Status != DoctorWarn || !strings.Contains(other[0].Detail, "isn't a distribution") {
		t.Errorf("unknown distribution: %+v", other)
	}
}

func TestLintWarnsOnFamilyMismatch(t *testing.T) {
	findings := lintText(t, `
[server_groups.rhel]
tags = ["redhat"]
[servers.hosts.box]
groups = ["rhel"]
tasks = ["install"]
hostname = "10.0.0.9"
[servers.hosts.box.ssh]
username = "deploy"

[tasks.install]
cmd = "apt-get install -y jq"
check = "dpkg -s jq"
verify = "rpm -q jq"
`)
	if !has(findings, SeverityWarning, "server", "box", "runs RHEL, Rocky, Alma, Fedora, but task install uses Ubuntu, Debian's tools") {
		t.Errorf("no mismatch warning in %v", findings)
	}
	clean := lintText(t, `
[server_groups.rhel]
tags = ["redhat"]
[servers.hosts.box]
groups = ["rhel"]
tasks = ["install"]
hostname = "10.0.0.9"
[servers.hosts.box.ssh]
username = "deploy"

[tasks.install]
cmd = "dnf install -y jq"
verify = "rpm -q jq"
`)
	for _, f := range clean {
		if strings.Contains(f.Message, "is tagged") {
			t.Errorf("matching family warned: %s", f)
		}
	}
}
