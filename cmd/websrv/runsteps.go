package websrv

import (
	"cmp"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
)

// maxStepCards is how many servers get a card of steps each; with more, those that run the same
// share one, so a large fleet stays readable.
const maxStepCards = 6

// runStepsHandler answers the run page with the steps its choices would run on each server.
func (a *app) runStepsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := ui.RunStepsList(a.runSteps(r)).Render(a.pageCtx(r), w); err != nil {
		log.Printf("gorun web: render run steps: %v", err)
	}
}

// runSteps plans the run r asks for as startRunHandler would, without starting it.
func (a *app) runSteps(r *http.Request) ui.RunSteps {
	q := r.URL.Query()
	a.mu.Lock()
	path, usual := a.cfgPath, a.dash.Expect
	a.mu.Unlock()
	picked := len(q["task"]) + len(q["bundle"])
	switch what := q.Get("what"); {
	case path == "":
		return ui.RunSteps{Why: "Load a Gorunfile in Set up → Settings first."}
	case what == "bundle" && picked == 0:
		return ui.RunSteps{Why: "Pick a bundle to see its steps."}
	case what == "tasks" && picked == 0:
		return ui.RunSteps{Why: "Pick a task to see the steps."}
	case picked == 0 && len(q["server"]) == 0:
		return ui.RunSteps{Why: "Pick a server to see its steps."}
	}
	cfg, servers, err := planRun(a.newConfig(), path, q["server"], q["task"], q["bundle"])
	if err != nil {
		return ui.RunSteps{Why: err.Error()}
	}
	steps := ui.RunSteps{Servers: serverSteps(cfg, servers)}
	if q.Get("how") != "check" { // a dry run takes nothing like as long
		steps.Usual = addUsual(steps.Servers, usual)
	}
	if cfg.MaxParallel > 0 && cfg.MaxParallel < len(servers) {
		steps.Usual = 0 // servers wait for each other
	}
	return steps
}

// serverSteps lists what each planned server runs, in order.
func serverSteps(cfg *gorun.Config, servers []gorun.Server) []ui.ServerSteps {
	var out []ui.ServerSteps
	for _, s := range servers {
		steps := ui.ServerSteps{Names: []string{s.Name}, Local: s.IsLocal(), Parallel: cmp.Or(s.MaxTaskParallel, cfg.MaxTaskParallel, 1)}
		if n := len(s.Tasks); steps.Parallel < 0 || steps.Parallel > n {
			steps.Parallel = n
		}
		for _, t := range s.Tasks {
			step := ui.Step{Name: t.Name, Description: t.Description, Rerun: t.Rerun}
			if !slices.Contains(s.TaskNames, t.Name) {
				i := slices.IndexFunc(s.Tasks, func(o gorun.Task) bool { return slices.Contains(o.DependsOn, t.Name) })
				if i >= 0 {
					step.NeededBy = s.Tasks[i].Name
				}
			}
			steps.Steps = append(steps.Steps, step)
		}
		if len(servers) > maxStepCards {
			same := func(o ui.ServerSteps) bool {
				return o.Local == steps.Local && o.Parallel == steps.Parallel && slices.Equal(o.Steps, steps.Steps)
			}
			if i := slices.IndexFunc(out, same); i >= 0 {
				out[i].Names = append(out[i].Names, s.Name)
				continue
			}
		}
		out = append(out, steps)
	}
	return out
}

// addUsual fills in how long steps and servers usually take, and returns the slowest server's time: they
// run side by side. A total that would need a guess, for a step never timed or steps that run at once, is
// left at 0.
func addUsual(servers []ui.ServerSteps, e *ui.Expected) time.Duration {
	slowest, known := time.Duration(0), true
	for i := range servers {
		s := &servers[i]
		server := ""
		if len(s.Names) == 1 {
			server = s.Names[0] // servers sharing a card share the task's usual time anywhere
		}
		total, all := time.Duration(0), s.Parallel <= 1
		for j := range s.Steps {
			d := e.Usual(server, s.Steps[j].Name)
			s.Steps[j].Usual = d
			total += d
			all = all && d > 0
		}
		if all {
			s.Usual = total
		}
		known = known && all
		slowest = max(slowest, total)
	}
	if !known {
		return 0
	}
	return slowest
}
