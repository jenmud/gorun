package websrv

import (
	"context"
	"slices"
	"strings"

	"github.com/jenmud/gorun"
)

// distroRuns is how many of the newest runs are read for the distributions servers ran.
const distroRuns = 5

// noteDoctorDistros keeps the families gorun doctor read from the servers, for the assistant.
func (a *app) noteDoctorDistros(reports []gorun.DoctorReport) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range reports {
		if r.Family == "" {
			continue
		}
		if a.seenOS == nil {
			a.seenOS = map[string]gorun.OS{}
		}
		a.seenOS[r.Server] = gorun.OS{ID: r.Family, Family: r.Family}
	}
}

// withDistros returns cfg with each server's OS set to what this service has seen it run: what
// the newest runs read from it, else what gorun doctor read. cfg is shared, so its servers are
// copied rather than changed.
func (a *app) withDistros(ctx context.Context, cfg *gorun.Config) *gorun.Config {
	if cfg == nil || len(cfg.Servers) == 0 {
		return cfg
	}
	seen := a.runDistros(ctx)
	a.mu.Lock()
	for name, o := range a.seenOS {
		if _, ok := seen[name]; !ok {
			seen[name] = o
		}
	}
	a.mu.Unlock()
	if len(seen) == 0 {
		return cfg
	}
	c := *cfg
	c.Servers = slices.Clone(cfg.Servers)
	for i, s := range c.Servers {
		if o, ok := seen[s.Name]; ok && s.OS.ID == "" && s.OS.Family == "" && s.OS.Name == "" {
			c.Servers[i].OS = o
		}
	}
	return &c
}

// runDistros returns, by server name, the distribution the newest runs read from each server.
// A run reads it only when a task has distribution parts or uses .OS.
func (a *app) runDistros(ctx context.Context) map[string]gorun.OS {
	seen := map[string]gorun.OS{}
	if a.store == nil {
		return seen
	}
	runs, err := a.runList(ctx)
	if err != nil {
		return seen
	}
	for _, r := range runs[:min(len(runs), distroRuns)] {
		run, err := a.store.GetRun(ctx, r.ID)
		if err != nil || run == nil {
			continue
		}
		for _, t := range run.Tasks {
			if _, ok := seen[t.Server]; ok || t.OS == "" {
				continue
			}
			seen[t.Server] = osFromRecord(t.OS, t.Variant)
		}
	}
	return seen
}

// osFromRecord is the distribution a run saved for a task: its name, such as "Rocky Linux 9.4",
// and the family whose part ran, which is empty when the task had none for it.
func osFromRecord(name, variant string) gorun.OS {
	o := gorun.OS{Name: name, Family: variant}
	words := strings.Fields(strings.ToLower(name))
	if len(words) > 0 {
		o.ID = words[0]
	}
	for i := 0; o.Family == "" && i < len(words); i++ {
		if f, ok := gorun.DistroFamily(words[i]); ok {
			o.Family = f
		} else if i+1 < len(words) {
			// "Red Hat Enterprise Linux"
			o.Family, _ = gorun.DistroFamily(words[i] + words[i+1])
		}
	}
	return o
}
