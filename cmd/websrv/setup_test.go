package websrv

import (
	"context"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLiveOffersSetupUntilThereIsAnSSHServer(t *testing.T) {
	a, path := newTestApp(t)
	if body := get(t, a, "/").Body.String(); !strings.Contains(body, `href="/setup"`) || !strings.Contains(body, "New to gorun?") {
		t.Fatalf("Live with only a local server doesn't offer Get started:\n%s", body)
	}
	form := url.Values{"address": {"10.0.0.5:2222"}, "user": {"deploy"}, "key": {"~/.ssh/id_ed25519"}}
	rec := post(t, a, "/setup/server", form)
	if loc := rec.Header().Get("Location"); rec.Code != 303 || strings.Contains(loc, "bad=1") || !strings.HasPrefix(loc, "/setup?") || !strings.Contains(loc, "server=10-0-0-5") {
		t.Fatalf("add: %d %s\n%s", rec.Code, loc, rec.Body.String())
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"[servers.hosts.10-0-0-5]", `hostname = "10.0.0.5"`, "port = 2222", `username = "deploy"`, `identityfile = "~/.ssh/id_ed25519"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("Gorunfile lacks %q:\n%s", want, data)
		}
	}
	if body := get(t, a, "/").Body.String(); strings.Contains(body, "New to gorun?") {
		t.Error("Live still offers Get started with an SSH server")
	}
	// the wizard moves on to the check for that server
	body := get(t, a, "/setup?server=10-0-0-5").Body.String()
	if !strings.Contains(body, `action="/setup/test"`) || !strings.Contains(body, "deploy@10.0.0.5:2222") {
		t.Errorf("step 2 isn't offered:\n%s", body)
	}
}

func TestSetupServerRefusesBadInput(t *testing.T) {
	a, path := newTestApp(t)
	before, _ := os.ReadFile(path)
	for name, form := range map[string]url.Values{
		"no address": {"address": {""}},
		"bad port":   {"address": {"web1:99999"}},
		"two":        {"address": {"web1 web2"}},
		"bad name":   {"address": {"web1"}, "name": {"a b"}},
		"taken":      {"address": {"web1"}, "name": {"local-1"}},
	} {
		rec := post(t, a, "/setup/server", form)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Get started") {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("a refused server changed the Gorunfile:\n%s", after)
	}
	// what was typed is kept
	rec := post(t, a, "/setup/server", url.Values{"address": {"web1:0"}, "user": {"ops"}})
	if !strings.Contains(rec.Body.String(), `value="ops"`) {
		t.Error("the form lost the SSH user")
	}
}

// addClosedServer adds, through the wizard, a server whose SSH port refuses connections, so the
// check and the run fail at once without a network.
func addClosedServer(t *testing.T, a *app) string {
	t.Helper()
	rec := post(t, a, "/setup/server", url.Values{"name": {"closed"}, "address": {"127.0.0.1:1"}, "user": {"ops"}})
	if loc := rec.Header().Get("Location"); rec.Code != 303 || strings.Contains(loc, "bad=1") {
		t.Fatalf("add: %d %s", rec.Code, loc)
	}
	return "closed"
}

func TestSetupChecksTheServer(t *testing.T) {
	a, _ := newTestApp(t)
	name := addClosedServer(t, a)
	body := post(t, a, "/setup/test", url.Values{"server": {name}}).Body.String()
	for _, want := range []string{"connect", "failing", "Check again", "ops@127.0.0.1:1", `action="/setup/run"`} {
		if !strings.Contains(body, want) {
			t.Errorf("result lacks %q:\n%s", want, body)
		}
	}
	// only SSH servers: a local one needs no check
	for _, server := range []string{"nope", "local-1"} {
		if rec := post(t, a, "/setup/test", url.Values{"server": {server}}); !strings.Contains(rec.Header().Get("Location"), "bad=1") {
			t.Errorf("%s: %d %s", server, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// The sample run adds its task, runs it on the server alone and shows how it went; without
// NATS the service records the run itself.
func TestSetupRunsTheSampleTask(t *testing.T) {
	a, path := newTestApp(t)
	name := addClosedServer(t, a)
	rec := post(t, a, "/setup/run", url.Values{"server": {name}})
	loc := rec.Header().Get("Location")
	if rec.Code != 303 || strings.Contains(loc, "bad=1") || !strings.Contains(loc, "run=setup-") {
		t.Fatalf("run: %d %s", rec.Code, loc)
	}
	if _, ok := a.cfg.Tasks[setupTask]; !ok {
		t.Fatal("the sample task wasn't added")
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "[tasks."+setupTask+"]") || !strings.Contains(string(data), "[tasks.hello]") {
		t.Errorf("Gorunfile:\n%s", data)
	}
	u, _ := url.Parse(loc)
	id := u.Query().Get("run")
	deadline := time.Now().Add(15 * time.Second)
	for {
		d, err := a.store.GetRun(context.Background(), id)
		if err == nil && d != nil && d.Finished {
			if d.Success || !slices.Contains(d.Servers, name) || slices.Contains(d.Servers, "local-1") {
				t.Fatalf("run = %+v on %v", d.RunSummary, d.Servers)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sample run didn't finish")
		}
		time.Sleep(50 * time.Millisecond)
	}
	body := get(t, a, "/setup?server="+name+"&run="+url.QueryEscape(id)).Body.String()
	for _, want := range []string{"It failed", "connection refused", "/history/" + id, "Run it again"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "What next?") {
		t.Error("a failed run is offered what next")
	}
	// a second run reuses the task
	if rec := post(t, a, "/setup/run", url.Values{"server": {name}}); strings.Contains(rec.Header().Get("Location"), "bad=1") {
		t.Errorf("again: %s", rec.Header().Get("Location"))
	}
	if rec := post(t, a, "/setup/run", url.Values{"server": {"local-1"}}); !strings.Contains(rec.Header().Get("Location"), "bad=1") {
		t.Error("the wizard ran on a local server")
	}
}

func TestSetupRunNeedsASignedInUser(t *testing.T) {
	if !slices.Contains(runPaths, "/setup/run") {
		t.Fatal("/setup/run starts runs, so it must be a run path")
	}
}

// The check reads the key a run reads: a ~/ path is the home directory, not a file called ~.
func TestSetupCheckResolvesTheKeyPath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, _ := newTestApp(t)
	form := url.Values{"name": {"keyed"}, "address": {"127.0.0.1:1"}, "key": {"~/.ssh/missing"}}
	if rec := post(t, a, "/setup/server", form); strings.Contains(rec.Header().Get("Location"), "bad=1") {
		t.Fatalf("add: %s", rec.Header().Get("Location"))
	}
	body := post(t, a, "/setup/test", url.Values{"server": {"keyed"}}).Body.String()
	if !strings.Contains(body, os.Getenv("HOME")+"/.ssh/missing") {
		t.Errorf("the check didn't resolve ~/:\n%s", body)
	}
}

// An address alone is enough: the server is written to log in as ssh does, not as this machine.
func TestServerWithOnlyAnAddressUsesSSH(t *testing.T) {
	a, path := newTestApp(t)
	if body := get(t, a, "/setup").Body.String(); strings.Contains(body, `value="~/.ssh/`) {
		t.Error("the form fills in a key, which would win over ~/.ssh/config")
	}
	post(t, a, "/setup/server", url.Values{"address": {"web1"}})
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), `config_file = "~/.ssh/config"`) || strings.Contains(string(data), "port = 22") {
		t.Errorf("Gorunfile:\n%s", data)
	}
	for name, tt := range map[string]struct {
		form url.Values
		ssh  bool
	}{
		"address":       {url.Values{"hostname": {"10.0.0.5"}}, true},
		"this machine":  {url.Values{"hostname": {"localhost"}}, false},
		"no address":    {url.Values{}, false},
		"group's login": {url.Values{"hostname": {"10.0.0.5"}, "groups": {"web"}}, false},
	} {
		ch, err := newChange(kindHost, "x", "", tt.form)
		if _, ok := ch.Body["ssh"]; err != nil || ok != tt.ssh {
			t.Errorf("%s: body = %v, err = %v", name, ch.Body, err)
		}
	}
}
