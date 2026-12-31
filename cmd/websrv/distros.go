package websrv

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jenmud/gorun"
)

// distroRuns is how many of the newest runs are read for the distributions servers ran.
const distroRuns = 5

// distroSetting is the setting that keeps the distributions read from servers, as JSON, so
// they outlast a restart.
const distroSetting = "server_distros"

// Reading servers' /etc/os-release before the assistant writes tasks is bounded: at most
// probeMax servers a request, probeWait in all, and a server that couldn't be read isn't tried
// again for probeRetry.
const (
	probeMax   = 16
	probeWait  = 8 * time.Second
	probeRetry = 10 * time.Minute
)

// seenDistro is a distribution read from a server at an address.
type seenDistro struct {
	Address string   `json:"address,omitempty"`
	OS      gorun.OS `json:"os"`
}

// loadSeenLocked reads the kept distributions from the history database, once. a.mu is held.
func (a *app) loadSeenLocked(ctx context.Context) {
	if a.seenLoaded {
		return
	}
	a.seenLoaded = true
	if a.seenOS == nil {
		a.seenOS = map[string]seenDistro{}
	}
	if a.store == nil {
		return
	}
	v, ok, err := a.store.Setting(ctx, distroSetting)
	if err != nil || !ok {
		return
	}
	var kept map[string]seenDistro
	if err := json.Unmarshal([]byte(v), &kept); err != nil {
		slog.Warn("gorun web: the kept server distributions don't read", "error", err)
		return
	}
	for name, d := range kept {
		if _, ok := a.seenOS[name]; !ok {
			a.seenOS[name] = d
		}
	}
}

// noteDistros keeps what was read from servers, by name, and saves it when it changed.
func (a *app) noteDistros(ctx context.Context, seen map[string]seenDistro) {
	if len(seen) == 0 {
		return
	}
	a.mu.Lock()
	a.loadSeenLocked(ctx)
	changed := false
	for name, d := range seen {
		if d.OS.ID == "" && d.OS.Family == "" && d.OS.Name == "" {
			continue
		}
		if old, ok := a.seenOS[name]; ok && old.Address == d.Address && reflect.DeepEqual(old.OS, d.OS) {
			continue
		}
		a.seenOS[name] = d
		delete(a.probeFailed, name)
		changed = true
	}
	var data []byte
	if changed && a.store != nil {
		data, _ = json.Marshal(a.seenOS)
	}
	a.mu.Unlock()
	if data != nil {
		if err := a.store.SetSetting(ctx, distroSetting, string(data)); err != nil {
			slog.Warn("gorun web: could not keep the server distributions", "error", err)
		}
	}
}

// noteDoctorDistros keeps the distributions gorun doctor read from the servers.
func (a *app) noteDoctorDistros(ctx context.Context, reports []gorun.DoctorReport) {
	seen := map[string]seenDistro{}
	for _, r := range reports {
		o := r.OS
		if o.ID == "" && o.Name == "" {
			if r.Family == "" {
				continue
			}
			o = gorun.OS{ID: r.Family, Family: r.Family}
		}
		seen[r.Server] = seenDistro{Address: r.Address, OS: o}
	}
	a.noteDistros(ctx, seen)
}

// rememberedDistro is the distribution kept for server, when it was read at the address the
// server has now.
func (a *app) rememberedDistro(ctx context.Context, s gorun.Server) (gorun.OS, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.loadSeenLocked(ctx)
	d, ok := a.seenOS[s.Name]
	if !ok || (d.Address != "" && d.Address != s.Address()) {
		return gorun.OS{}, false
	}
	return d.OS, true
}

// withDistros returns cfg with each server's OS set to what this service has seen it run: what
// the newest runs read from it, else what gorun doctor or an earlier look read. Servers gorun
// still can't place are read now, when a.probeOS is set: their /etc/os-release, over SSH, with
// status told which. cfg is shared, so its servers are copied rather than changed.
func (a *app) withDistros(ctx context.Context, cfg *gorun.Config, status func(string)) *gorun.Config {
	c, unknown := a.seenDistros(ctx, cfg)
	for name, o := range a.probeDistros(ctx, serversOf(c), unknown, status) {
		i := slices.IndexFunc(c.Servers, func(s gorun.Server) bool { return s.Name == name })
		c.Servers[i].OS = o
	}
	return c
}

// serversOf is cfg's servers, or none without a cfg.
func serversOf(cfg *gorun.Config) []gorun.Server {
	if cfg == nil {
		return nil
	}
	return cfg.Servers
}

// seenDistros is withDistros without asking any server: it returns a copy of cfg with the
// distributions seen so far, and the indexes of the servers with none.
func (a *app) seenDistros(ctx context.Context, cfg *gorun.Config) (*gorun.Config, []int) {
	if cfg == nil || len(cfg.Servers) == 0 {
		return cfg, nil
	}
	runs := a.runDistros(ctx)
	c := *cfg
	c.Servers = slices.Clone(cfg.Servers)
	kept := map[string]seenDistro{}
	var unknown []int
	for i, s := range c.Servers {
		if s.OS.ID != "" || s.OS.Family != "" || s.OS.Name != "" {
			continue
		}
		if o, ok := runs[s.Name]; ok {
			c.Servers[i].OS = o
			kept[s.Name] = seenDistro{Address: s.Address(), OS: o}
		} else if o, ok := a.rememberedDistro(ctx, s); ok {
			c.Servers[i].OS = o
		}
		if o, ok := gorun.ServerDistro(c.Servers[i]); !ok || o.Family == "" && o.Name == "" {
			unknown = append(unknown, i)
		}
	}
	a.noteDistros(ctx, kept)
	return &c, unknown
}

// probeDistros reads the distribution of the servers at indexes unknown, a few at once, and
// keeps what it read.
func (a *app) probeDistros(ctx context.Context, servers []gorun.Server, unknown []int, status func(string)) map[string]gorun.OS {
	if a.probeOS == nil || len(unknown) == 0 {
		return nil
	}
	now := time.Now()
	var try []gorun.Server
	a.mu.Lock()
	for _, i := range unknown {
		s := servers[i]
		if at, ok := a.probeFailed[s.Name]; ok && now.Sub(at) < probeRetry {
			continue
		}
		try = append(try, s)
	}
	a.mu.Unlock()
	try = try[:min(len(try), probeMax)]
	if len(try) == 0 {
		return nil
	}
	if status != nil {
		names := make([]string, len(try))
		for i, s := range try {
			names[i] = s.Name
		}
		verb := "run"
		if len(names) == 1 {
			verb = "runs"
		}
		status("Reading which distribution " + strings.Join(names, ", ") + " " + verb)
	}
	pctx, cancel := context.WithTimeout(ctx, probeWait)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	read := map[string]gorun.OS{}
	failed := map[string]time.Time{}
	slots := make(chan struct{}, 8)
	for _, s := range try {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			o, err := a.probeOS(pctx, s)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || (o.ID == "" && o.Name == "") {
				failed[s.Name] = time.Now()
				return
			}
			read[s.Name] = o
		}()
	}
	wg.Wait()
	a.mu.Lock()
	if a.probeFailed == nil {
		a.probeFailed = map[string]time.Time{}
	}
	maps.Copy(a.probeFailed, failed)
	a.mu.Unlock()
	kept := map[string]seenDistro{}
	for _, s := range try {
		if o, ok := read[s.Name]; ok {
			kept[s.Name] = seenDistro{Address: s.Address(), OS: o}
		}
	}
	a.noteDistros(ctx, kept)
	return read
}

// distroNotice tells a person which of cfg's servers gorun couldn't place, so the tasks the
// assistant wrote assume Ubuntu or Debian there: "" when it knows them all.
func distroNotice(cfg *gorun.Config) string {
	names := gorun.UnknownDistros(cfg)
	if len(names) == 0 {
		return ""
	}
	verb := "run"
	if len(names) == 1 {
		verb = "runs"
	}
	if len(names) > 6 {
		names = append(names[:6:6], fmt.Sprintf("%d more", len(names)-6))
	}
	return fmt.Sprintf("gorun couldn't tell which distribution %s %s, so these tasks assume Ubuntu or Debian there. Pick it as the server's Distribution on the Servers page, or run Doctor once it can be reached", strings.Join(names, ", "), verb)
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
