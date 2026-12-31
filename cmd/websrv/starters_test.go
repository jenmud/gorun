package websrv

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jenmud/gorun"
)

// The add form offers the starters, and one picked shows its boxes and the task they write.
func TestStarterForm(t *testing.T) {
	a, _ := newTestApp(t)
	blank := get(t, a, "/tasks").Body.String()
	for _, want := range []string{`action="/tasks/add"`, "Install a package", "Add a user", "Copy a file", "Make a folder", "start=package"} {
		if !strings.Contains(blank, want) {
			t.Errorf("the blank form lacks %q", want)
		}
	}
	picked := get(t, a, "/tasks?start=package&param.pkg=jq&distro=debian").Body.String()
	for _, want := range []string{`action="/tasks/starter"`, `name="param.pkg"`, "[tasks.jq]", "apt-get install -y jq"} {
		if !strings.Contains(picked, want) {
			t.Errorf("the package starter lacks %q", want)
		}
	}
	if strings.Contains(picked, `action="/tasks/add"`) {
		t.Error("the blank form shows beside the starter")
	}
	if rec := get(t, a, "/tasks?start=nope"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `action="/tasks/add"`) {
		t.Errorf("an unknown starter: %d", rec.Code)
	}
}

func TestStarterAnswersAsYouType(t *testing.T) {
	a, _ := newTestApp(t)
	for _, tc := range []struct{ query, text, problem string }{
		{"start=package&param.pkg=jq&distro=alpine", "apk add --no-cache jq", ""},
		{"start=package&param.pkg=jq&distro=any", "[tasks.jq.arch]", ""},
		{"start=package&param.pkg=", "", ""}, // nothing typed yet isn't a mistake
		{"start=package&param.pkg=a%3Bb", "", "isn't a usable pkg"},
	} {
		var got struct{ Text, Error string }
		if err := json.Unmarshal(get(t, a, "/tasks/starter?"+tc.query).Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if (tc.text == "") != (got.Text == "") || !strings.Contains(got.Text, tc.text) || (tc.problem == "") != (got.Error == "") || !strings.Contains(got.Error, tc.problem) {
			t.Errorf("%s = %+v", tc.query, got)
		}
	}
}

// What is in the editor is what is saved, comments and all, and a refused one is kept to fix.
func TestStarterAdd(t *testing.T) {
	a, path := newTestApp(t)
	mine := "# the web server\r\n[tasks.nginx]\r\ncmd = \"apt-get install -y nginx-light\"  # smaller\r\n"
	form := url.Values{"start": {"package"}, "param.pkg": {"nginx"}, "distro": {"debian"}, "file": {path}, "tasks": {mine}}
	if rec := post(t, a, "/tasks/starter", form); rec.Code != 303 || strings.Contains(rec.Header().Get("Location"), "bad=1") {
		t.Fatalf("add: %d %s\n%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	data, _ := os.ReadFile(path)
	if want := "# the web server\n[tasks.nginx]\ncmd = \"apt-get install -y nginx-light\"  # smaller\n"; !strings.Contains(string(data), want) {
		t.Errorf("file:\n%s", data)
	}
	if a.cfg.Tasks["nginx"].Cmd != "apt-get install -y nginx-light" {
		t.Errorf("loaded: %+v", a.cfg.Tasks["nginx"])
	}

	for name, bad := range map[string]struct{ tasks, want string }{
		"taken":       {mine, "exists already"},
		"not TOML":    {"[tasks.x]\ncmd = ", "Your task"},
		"unknown key": {"[tasks.x]\ncmdd = \"keep me\"", "cmdd"},
		"no command":  {"[tasks.x]\ndescription = \"keep me\"", "no command"},
	} {
		form.Set("tasks", bad.tasks)
		rec := post(t, a, "/tasks/starter", form)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), bad.want) || strings.Contains(bad.tasks, "keep me") && !strings.Contains(rec.Body.String(), "keep me") {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(data) {
		t.Errorf("a refused task changed the file:\n%s", after)
	}

	// without JavaScript the boxes are enough
	form.Set("tasks", "")
	form.Set("param.pkg", "jq")
	if rec := post(t, a, "/tasks/starter", form); rec.Code != 303 || a.cfg.Tasks["jq"].Check == "" {
		t.Errorf("no JavaScript: %d, %+v", rec.Code, a.cfg.Tasks["jq"])
	}
}

// With every server's distribution known, a starter writes that one alone.
func TestStarterKnowsTheServers(t *testing.T) {
	a, _ := newTestApp(t)
	a.cfg.Servers = []gorun.Server{{Name: "web", Hostname: "web", Distro: "rocky", SSH: gorun.SSH{User: "u"}}}
	body := get(t, a, "/tasks?start=package&param.pkg=jq").Body.String()
	if !strings.Contains(body, "dnf install -y jq") || strings.Contains(body, "pacman") {
		t.Error("a starter for Rocky servers isn't written for Rocky alone")
	}
}
