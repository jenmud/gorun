package websrv

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun/cmd/web/ui"
)

func TestRunStepsMatchWhatTheRunDoes(t *testing.T) {
	a, path := newTestApp(t)
	src := `[tasks.update]
cmd = "true"

[tasks.nginx]
description = "Install nginx"
cmd = "true"
depends_on = ["update"]

[tasks.mine]
cmd = "true"
local = true

[bundles.all]
tasks = ["nginx", "mine"]

[servers.hosts.web-1]
hostname = "10.0.0.1"
tasks = ["nginx"]
ssh = { username = "deploy" }

[servers.hosts.here]
tasks = ["nginx"]
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		q    url.Values
		want []string // in this order
	}{
		"usual":       {url.Values{"server": {"web-1"}}, []string{"web-1", "2 steps", ">1<", "update", "Runs first because nginx needs it", ">2<", "nginx", "Install nginx"}},
		"bundle":      {url.Values{"what": {"bundle"}, "bundle": {"all"}, "server": {"web-1"}}, []string{"web-1", "update", "nginx", "here", "1 step", "mine"}},
		"wrong kind":  {url.Values{"server": {"web-1", "here"}}, []string{"web-1", "here", "0 steps", "only runs tasks marked Local"}},
		"no server":   {url.Values{"what": {"usual"}}, []string{"Pick a server"}},
		"no bundle":   {url.Values{"what": {"bundle"}, "server": {"web-1"}}, []string{"Pick a bundle"}},
		"not planned": {url.Values{"task": {"nginx"}}, []string{"Tick a server to run nginx on"}},
	} {
		body := get(t, a, "/run/steps?"+c.q.Encode()).Body.String()
		rest := body
		for _, w := range c.want {
			i := strings.Index(rest, w)
			if i < 0 {
				t.Errorf("%s: %q is missing or out of order in %s", name, w, body)
				break
			}
			rest = rest[i+len(w):]
		}
	}
}

func TestRunStepsShareACardInALargeFleet(t *testing.T) {
	a, path := newTestApp(t)
	src, q := "[tasks.a]\ncmd = \"true\"\n[tasks.b]\ncmd = \"true\"\n", url.Values{}
	for i := range maxStepCards + 1 {
		src += fmt.Sprintf("[servers.hosts.s%d]\nhostname = \"10.0.0.%d\"\ntasks = [%q]\nssh = { username = \"deploy\" }\n", i, i+1, map[bool]string{true: "a", false: "b"}[i > 0])
		q.Add("server", fmt.Sprintf("s%d", i))
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	body := get(t, a, "/run/steps?"+q.Encode()).Body.String()
	if n := strings.Count(body, "<details"); n != 2 || !strings.Contains(body, "s1, s2, s3, s4, s5, s6") {
		t.Errorf("%d cards, want 2: %s", n, body)
	}
}

func TestRunStepsUsualTimes(t *testing.T) {
	card := func(name string, parallel int, steps ...string) ui.ServerSteps {
		s := ui.ServerSteps{Names: []string{name}, Parallel: parallel}
		for _, n := range steps {
			s.Steps = append(s.Steps, ui.Step{Name: n})
		}
		return s
	}
	e := &ui.Expected{Tasks: map[string]time.Duration{"web-1/a": 3 * time.Second}, Names: map[string]time.Duration{"a": time.Second, "b": 2 * time.Second}}

	cards := []ui.ServerSteps{card("web-1", 1, "a", "b"), card("web-2", 1, "a", "b")}
	if got := addUsual(cards, e); got != 5*time.Second || cards[0].Usual != 5*time.Second || cards[1].Usual != 3*time.Second {
		t.Errorf("run %v, servers %v and %v, want 5s, 5s and 3s", got, cards[0].Usual, cards[1].Usual)
	}
	// a step never timed, or steps at once, leave the totals out rather than guess
	cards = []ui.ServerSteps{card("web-1", 1, "a", "new"), card("web-2", 2, "a", "b")}
	if got := addUsual(cards, e); got != 0 || cards[0].Usual != 0 || cards[1].Usual != 0 || cards[0].Steps[0].Usual != 3*time.Second {
		t.Errorf("run %v, cards %+v, want no totals", got, cards)
	}
}
