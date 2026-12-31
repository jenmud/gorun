package websrv

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jenmud/gorun"
)

func TestLintPageShowsFindingsAndLinksThem(t *testing.T) {
	a, _ := newTestApp(t)
	rec := get(t, a, "/lint")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "no check") || !strings.Contains(body, "/tasks?edit=hello") {
		t.Fatalf("status %d:\n%s", rec.Code, body)
	}
}

func TestDoctorPageChecksTickedServers(t *testing.T) {
	a, _ := newTestApp(t)
	if rec := get(t, a, "/doctor"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "local-1") {
		t.Fatalf("GET /doctor: %d\n%s", rec.Code, rec.Body.String())
	}
	if rec := post(t, a, "/doctor", url.Values{}); !strings.Contains(rec.Body.String(), "Tick at least one server") {
		t.Errorf("no servers ticked:\n%s", rec.Body.String())
	}
	rec := post(t, a, "/doctor", url.Values{"server": {"local-1"}})
	body := rec.Body.String()
	for _, want := range []string{"no check", "/tasks?edit=hello", "local-1", "connect", "disk", "clock", "sudo"} {
		if !strings.Contains(body, want) {
			t.Errorf("results lack %q:\n%s", want, body)
		}
	}
}

func TestCatalogPageAddsTasksToTheGorunfile(t *testing.T) {
	a, path := newTestApp(t)
	if rec := get(t, a, "/catalog"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Install Docker Engine") {
		t.Fatalf("GET /catalog: %d", rec.Code)
	}
	if rec := get(t, a, "/catalog?distro=alpine"); strings.Contains(rec.Body.String(), "firewall-port") {
		t.Error("Alpine lists firewall-port, which has no Alpine tasks")
	}
	form := url.Values{"entry": {"firewall-port"}, "param.port": {"8080"}, "file": {path}, "distro": {"redhat"}}
	if rec := post(t, a, "/catalog/add", form); rec.Code != 303 || strings.Contains(rec.Header().Get("Location"), "bad=1") {
		t.Fatalf("add: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if _, ok := a.cfg.Tasks["allow-8080"]; !ok {
		t.Fatalf("tasks = %v", a.cfg.Tasks)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "[tasks.allow-8080]") || !strings.Contains(string(data), "firewall-cmd") || !strings.Contains(string(data), "[tasks.hello]") {
		t.Errorf("file:\n%s", data)
	}
	// for every distribution, the task gets a part for each family the entry has
	every := url.Values{"entry": {"fail2ban"}, "param.n": {"4"}, "file": {path}, "distro": {"any"}}
	if rec := post(t, a, "/catalog/add", every); rec.Code != 303 || strings.Contains(rec.Header().Get("Location"), "bad=1") {
		t.Fatalf("add for every distribution: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	ban := a.cfg.Tasks["fail2ban"]
	if ban.Debian == nil || ban.RedHat == nil || ban.Alpine == nil || ban.Arch == nil || !strings.Contains(ban.Alpine.Cmd, "apk add") {
		t.Errorf("fail2ban should have every family's part: %+v", ban)
	}
	// the same one again is refused, and a value that isn't safe in a command is too
	for name, f := range map[string]url.Values{
		"again":     form,
		"unsafe":    {"entry": {"firewall-port"}, "param.port": {"1; reboot"}, "file": {path}},
		"no alpine": {"entry": {"firewall-port"}, "param.port": {"9090"}, "file": {path}, "distro": {"alpine"}},
	} {
		if rec := post(t, a, "/catalog/add", f); !strings.Contains(rec.Header().Get("Location"), "bad=1") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestGuidedNewGorunfile(t *testing.T) {
	a, st := newStoredApp(t)
	if rec := get(t, a, "/gorunfiles/init"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "fail2ban") || !strings.Contains(rec.Body.String(), "Alpine") {
		t.Fatalf("GET: %d", rec.Code)
	}
	form := url.Values{
		"name": {"shop"}, "title": {"Shop"}, "servers": {"web1=10.0.0.5, web2=10.0.0.6"}, "user": {"deploy"},
		"entry": {"service", "chrony"}, "distro": {"alpine"},
		"param.service.pkg": {"nginx"}, "param.service.svc": {"nginx"}, "param.service.name": {"nginx"},
	}
	rec := post(t, a, "/gorunfiles/init", form)
	if rec.Code != 303 || strings.Contains(rec.Header().Get("Location"), "bad=1") {
		t.Fatalf("POST: %d %s\n%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if got := a.currentStored(); got != "shop" {
		t.Errorf("open = %q", got)
	}
	content, ok, err := st.Gorunfile(t.Context(), "shop")
	if err != nil || !ok || !strings.Contains(content, "[tasks.chrony]") || !strings.Contains(content, "rc-update add chronyd") {
		t.Fatalf("stored = %q, %v, %v", content, ok, err)
	}
	var cfg gorun.Config
	if err := cfg.Load(strings.NewReader(content)); err != nil || len(cfg.Servers) != 2 {
		t.Errorf("load: %v, %d servers", err, len(cfg.Servers))
	}

	// mistakes show the form again with what was typed
	bad := post(t, a, "/gorunfiles/init", url.Values{"name": {"x"}, "servers": {"bad host!"}, "title": {"Keep me"}})
	if bad.Code != 422 || !strings.Contains(bad.Body.String(), "isn&#39;t a hostname") || !strings.Contains(bad.Body.String(), "Keep me") {
		t.Errorf("bad form: %d\n%s", bad.Code, bad.Body.String())
	}
	if dup := post(t, a, "/gorunfiles/init", form); dup.Code != 422 || !strings.Contains(dup.Body.String(), "kept already") {
		t.Errorf("duplicate name: %d", dup.Code)
	}
}

// The Library and Doctor pages say which releases the library supports, as Doctor checks them.
func TestSupportedReleasesAreOnThePages(t *testing.T) {
	a, _ := newTestApp(t)
	for _, path := range []string{"/catalog", "/doctor", "/help"} {
		body := get(t, a, path).Body.String()
		if !strings.Contains(body, "Supported releases") || !strings.Contains(body, "Ubuntu 22.04 and newer") || !strings.Contains(body, "Alpine 3.18 and newer") {
			t.Errorf("%s doesn't list the supported releases", path)
		}
	}
}
