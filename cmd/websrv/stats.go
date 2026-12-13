package websrv

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// statsRanges are the time ranges the Stats page offers, by the name its picker sends.
var statsRanges = map[string]time.Duration{
	"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour,
	"7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour, "90d": 90 * 24 * time.Hour,
}

// statsSteps are the bucket widths a time series may use; the smallest that gives at most
// statsBuckets buckets wins.
var statsSteps = []time.Duration{
	time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour,
	24 * time.Hour, 2 * 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour,
}

const statsBuckets = 60

// statsQuery is what the Stats page asks for: a time window and the filters picked.
type statsQuery struct {
	Range                      string
	From, To                   time.Time
	Server, Task, Who, Trigger string
	Title                      string
	Zone                       *time.Location // the zone picked in the header, for the heatmap and day buckets
}

// parseStatsQuery reads the query from the URL. A from/to pair (a zoom) beats a named range.
func parseStatsQuery(r *http.Request, now time.Time) statsQuery {
	v := r.URL.Query()
	q := statsQuery{
		Range: v.Get("range"), Server: v.Get("server"), Task: v.Get("task"),
		Who: v.Get("who"), Trigger: v.Get("trigger"), Title: v.Get("title"), To: now,
	}
	// the zone picked in the header, by name, so a range across a daylight saving change buckets
	// right; tz (minutes east of UTC) is the fallback for a name this server doesn't know
	if loc, err := time.LoadLocation(v.Get("zone")); v.Get("zone") != "" && err == nil {
		q.Zone = loc
	} else {
		off, _ := strconv.Atoi(v.Get("tz"))
		q.Zone = time.FixedZone("browser", off*60)
	}
	from, errF := strconv.ParseInt(v.Get("from"), 10, 64)
	to, errT := strconv.ParseInt(v.Get("to"), 10, 64)
	if errF == nil && errT == nil && to > from {
		q.Range, q.From, q.To = "custom", time.UnixMilli(from), time.UnixMilli(to)
		return q
	}
	if q.Range == "all" {
		return q // From is set from the oldest run
	}
	d, ok := statsRanges[q.Range]
	if !ok {
		q.Range, d = "7d", statsRanges["7d"]
	}
	q.From = now.Add(-d)
	return q
}

// The JSON the Stats page draws. Times are Unix milliseconds; durations are milliseconds.
type (
	statsData struct {
		Range     string         `json:"range"`
		From      int64          `json:"from"`
		To        int64          `json:"to"`
		Step      int64          `json:"step"`
		History   bool           `json:"history"` // the database is open
		Options   statsOptions   `json:"options"`
		KPI       statsKPI       `json:"kpi"`
		Prev      statsKPI       `json:"prev"` // the same length of time just before
		Series    statsSeries    `json:"series"`
		Who       []statsGroup   `json:"who"`
		Triggers  []statsGroup   `json:"triggers"`
		Titles    []statsGroup   `json:"titles"`
		Schedules []statsGroup   `json:"schedules"`
		Servers   []statsServer  `json:"servers"`
		Tasks     []statsTask    `json:"tasks"`
		Heatmap   [7][24]int     `json:"heatmap"` // runs by weekday (Sunday first) and hour
		Failures  []statsFailure `json:"failures"`
		Slowest   []statsRun     `json:"slowest"`
	}
	statsOptions struct {
		Servers  []string `json:"servers"`
		Tasks    []string `json:"tasks"`
		Who      []string `json:"who"`
		Triggers []string `json:"triggers"`
		Titles   []string `json:"titles"`
	}
	statsKPI struct {
		Runs        int      `json:"runs"`
		Finished    int      `json:"finished"`
		Passed      int      `json:"passed"`
		Failed      int      `json:"failed"`
		Running     int      `json:"running"`
		Stopped     int      `json:"stopped"`
		SuccessRate *float64 `json:"successRate"`
		P50         *float64 `json:"p50"`
		P95         *float64 `json:"p95"`
		Tasks       int      `json:"tasks"`
		TasksFailed int      `json:"tasksFailed"`
		Changed     int      `json:"changed"` // tasks that ran their command, not just their check
		Servers     int      `json:"servers"`
		People      int      `json:"people"`
		TaskTime    float64  `json:"taskTime"` // time spent in tasks, all servers together
	}
	statsSeries struct {
		T           []int64    `json:"t"`
		Passed      []int      `json:"passed"`
		Failed      []int      `json:"failed"`
		Check       []int      `json:"check"`
		Running     []int      `json:"running"`
		Stopped     []int      `json:"stopped"`
		SuccessRate []*float64 `json:"successRate"`
		P50         []*float64 `json:"p50"`
		P95         []*float64 `json:"p95"`
		TaskDone    []int      `json:"taskDone"`
		TaskSame    []int      `json:"taskSame"`
		TaskFailed  []int      `json:"taskFailed"`
		TaskSkipped []int      `json:"taskSkipped"`
	}
	statsGroup struct {
		Name   string   `json:"name"`
		Runs   int      `json:"runs"`
		Failed int      `json:"failed"`
		Last   int64    `json:"last"`
		Avg    *float64 `json:"avg"`
		Spark  []int    `json:"spark"` // runs per bucket
	}
	statsServer struct {
		Name        string   `json:"name"`
		Address     string   `json:"address"`
		Runs        int      `json:"runs"`
		Tasks       int      `json:"tasks"`
		Failed      int      `json:"failed"`
		Unreachable int      `json:"unreachable"` // runs where it couldn't run its tasks at all
		Avg         *float64 `json:"avg"`
		P95         *float64 `json:"p95"`
		Busy        float64  `json:"busy"` // time spent in tasks
		Last        int64    `json:"last"`
		Spark       []int    `json:"spark"` // failed tasks per bucket
	}
	statsTask struct {
		Name      string     `json:"name"`
		Link      bool       `json:"link"` // the open Gorunfile has it, so it has a card
		Runs      int        `json:"runs"`
		Servers   int        `json:"servers"`
		Done      int        `json:"done"`
		Unchanged int        `json:"unchanged"`
		Failed    int        `json:"failed"`
		Skipped   int        `json:"skipped"`
		Avg       *float64   `json:"avg"`
		P95       *float64   `json:"p95"`
		Max       *float64   `json:"max"`
		Spark     []*float64 `json:"spark"` // average time per bucket
		Exit      string     `json:"exit"`  // the most common failing exit code
	}
	statsFailure struct {
		Run    string `json:"run"`
		Title  string `json:"title"`
		Task   string `json:"task"`
		Server string `json:"server"`
		Exit   int    `json:"exit"`
		At     int64  `json:"at"`
		Who    string `json:"who"`
		Reason string `json:"reason,omitempty"` // a server that couldn't run, in place of a task
	}
	statsRun struct {
		ID       string  `json:"id"`
		Title    string  `json:"title"`
		At       int64   `json:"at"`
		Duration float64 `json:"duration"`
		State    string  `json:"state"`
		Who      string  `json:"who"`
	}
)

// runWho is the person a run stands for: who signed in to the web UI, the CI user, or the
// account gorun ran as.
func runWho(r store.RunSummary) string {
	o := r.Origin
	switch {
	case o == nil:
		return "unknown"
	case o.WebUser != "":
		return o.WebUser
	case o.CIUser != "":
		return o.CIUser
	case o.User != "":
		return o.User
	}
	return "unknown"
}

// runTrigger is how a run started: web, cli, tui, schedule, ci or library.
func runTrigger(r store.RunSummary) string {
	switch {
	case r.Schedule != "":
		return "schedule"
	case r.Origin == nil:
		return "unknown"
	case r.Origin.CI != "":
		return "ci"
	case r.Origin.Trigger != "":
		return r.Origin.Trigger
	}
	return "unknown"
}

// runState is a run's outcome as the charts colour it.
func runState(r store.RunSummary, now time.Time) string {
	switch {
	case !r.MarkedStoppedAt.IsZero() || r.Quiet(now):
		return "stopped"
	case !r.Finished:
		return "running"
	case !r.Success:
		return "failed"
	case r.CheckOnly:
		return "check"
	}
	return "passed"
}

// statsPage is the Stats page; its charts load from statsDataHandler.
func (a *app) statsPage(w http.ResponseWriter, r *http.Request) {
	a.page(w, r, "Stats", "stats", ui.StatsPage(a.store != nil))
}

// statsDataHandler answers the Stats page's charts with JSON.
func (a *app) statsDataHandler(w http.ResponseWriter, r *http.Request) {
	q := parseStatsQuery(r, time.Now())
	d, err := a.statsData(r.Context(), q, time.Now())
	if err != nil {
		slog.ErrorContext(r.Context(), "stats", "error", err)
		http.Error(w, "could not read the history: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(d)
}

// statsData works out everything the Stats page shows for q.
func (a *app) statsData(ctx context.Context, q statsQuery, now time.Time) (statsData, error) {
	d := statsData{Range: q.Range, History: a.store != nil}
	if a.store == nil {
		return d, nil
	}
	runs, err := a.store.ListRuns(ctx) // oldest first
	if err != nil {
		return d, err
	}
	if q.Range == "all" {
		q.From = now.Add(-time.Hour)
		if len(runs) > 0 && runs[0].StartedAt.Before(q.From) {
			q.From = runs[0].StartedAt
		}
	}
	span := q.To.Sub(q.From)
	prevFrom := q.From.Add(-span)

	// the runs in this window and the one before, before the filters
	var cur, prev []store.RunSummary
	for _, r := range runs {
		switch {
		case !r.StartedAt.Before(q.From) && r.StartedAt.Before(q.To):
			cur = append(cur, r)
		case !r.StartedAt.Before(prevFrom) && r.StartedAt.Before(q.From):
			prev = append(prev, r)
		}
	}
	ids := make([]string, 0, len(cur)+len(prev))
	for _, r := range slices.Concat(cur, prev) {
		ids = append(ids, r.ID)
	}
	taskRows, serverRows, err := a.store.RunRows(ctx, ids)
	if err != nil {
		return d, err
	}
	tasksOf := map[string][]store.TaskRow{}
	for _, t := range taskRows {
		tasksOf[t.RunID] = append(tasksOf[t.RunID], t)
	}
	serversOf := map[string][]store.ServerRow{}
	for _, s := range serverRows {
		serversOf[s.RunID] = append(serversOf[s.RunID], s)
	}

	d.Options = statsOptionsOf(cur, tasksOf, serversOf)
	keep := func(r store.RunSummary) bool {
		if q.Who != "" && runWho(r) != q.Who || q.Trigger != "" && runTrigger(r) != q.Trigger || q.Title != "" && r.Title != q.Title {
			return false
		}
		if q.Server != "" && !slices.ContainsFunc(serversOf[r.ID], func(s store.ServerRow) bool { return s.Name == q.Server }) &&
			!slices.ContainsFunc(tasksOf[r.ID], func(t store.TaskRow) bool { return t.Server == q.Server }) {
			return false
		}
		if q.Task != "" && !slices.ContainsFunc(tasksOf[r.ID], func(t store.TaskRow) bool { return t.Name == q.Task }) {
			return false
		}
		return true
	}
	// a task or server filter narrows the task tables to it, too
	keepTask := func(t store.TaskRow) bool {
		return (q.Server == "" || t.Server == q.Server) && (q.Task == "" || t.Name == q.Task)
	}
	cur = slices.DeleteFunc(cur, func(r store.RunSummary) bool { return !keep(r) })
	prev = slices.DeleteFunc(prev, func(r store.RunSummary) bool { return !keep(r) })

	d.KPI = statsKPIOf(cur, tasksOf, serversOf, keepTask, now)
	d.Prev = statsKPIOf(prev, tasksOf, serversOf, keepTask, now)

	// buckets
	step := statsSteps[len(statsSteps)-1]
	for _, s := range statsSteps {
		if span/s <= statsBuckets {
			step = s
			break
		}
	}
	start := q.From.In(q.Zone)
	if step >= 24*time.Hour {
		start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, q.Zone)
	} else {
		start = start.Truncate(step)
	}
	n := int(q.To.Sub(start)/step) + 1
	d.From, d.To, d.Step = q.From.UnixMilli(), q.To.UnixMilli(), step.Milliseconds()
	bucket := func(t time.Time) int { return min(max(int(t.Sub(start)/step), 0), n-1) }

	s := &d.Series
	s.T = make([]int64, n)
	for i := range n {
		s.T[i] = start.Add(time.Duration(i) * step).UnixMilli()
	}
	s.Passed, s.Failed, s.Check, s.Running, s.Stopped = make([]int, n), make([]int, n), make([]int, n), make([]int, n), make([]int, n)
	s.TaskDone, s.TaskSame, s.TaskFailed, s.TaskSkipped = make([]int, n), make([]int, n), make([]int, n), make([]int, n)
	s.SuccessRate, s.P50, s.P95 = make([]*float64, n), make([]*float64, n), make([]*float64, n)
	durs := make([][]float64, n)

	who := map[string]*statsGroup{}
	triggers := map[string]*statsGroup{}
	titles := map[string]*statsGroup{}
	schedules := map[string]*statsGroup{}
	group := func(m map[string]*statsGroup, name string, r store.RunSummary, failed bool, b int) {
		g := m[name]
		if g == nil {
			g = &statsGroup{Name: name, Spark: make([]int, n)}
			m[name] = g
		}
		g.Runs++
		g.Spark[b]++
		if failed {
			g.Failed++
		}
		g.Last = max(g.Last, r.StartedAt.UnixMilli())
		if r.Finished {
			ms := float64(r.Duration.Milliseconds())
			if g.Avg == nil {
				g.Avg = new(float64)
			}
			// a running average, so no list is kept per group
			*g.Avg += (ms - *g.Avg) / float64(g.Runs)
		}
	}

	type taskAgg struct {
		statsTask
		durs    []float64
		servers map[string]bool
		exits   map[int]int
		sum     []float64
		cnt     []int
	}
	tasks := map[string]*taskAgg{}
	type serverAgg struct {
		statsServer
		durs []float64
		runs map[string]bool
	}
	servers := map[string]*serverAgg{}
	server := func(name string) *serverAgg {
		g := servers[name]
		if g == nil {
			g = &serverAgg{statsServer: statsServer{Name: name, Spark: make([]int, n)}, runs: map[string]bool{}}
			servers[name] = g
		}
		return g
	}
	// empty, not nil, so the page gets [] and not null when nothing failed
	failures := []statsFailure{}
	slowest := []statsRun{}

	for _, r := range cur {
		b := bucket(r.StartedAt)
		state := runState(r, now)
		switch state {
		case "passed":
			s.Passed[b]++
		case "failed":
			s.Failed[b]++
		case "check":
			s.Check[b]++
		case "running":
			s.Running[b]++
		case "stopped":
			s.Stopped[b]++
		}
		if r.Finished {
			durs[b] = append(durs[b], float64(r.Duration.Milliseconds()))
			slowest = append(slowest, statsRun{ID: r.ID, Title: r.Title, At: r.StartedAt.UnixMilli(), Duration: float64(r.Duration.Milliseconds()), State: state, Who: runWho(r)})
		}
		bad := state == "failed"
		group(who, runWho(r), r, bad, b)
		group(triggers, runTrigger(r), r, bad, b)
		group(titles, cmp.Or(r.Title, "(untitled)"), r, bad, b)
		if r.Schedule != "" {
			group(schedules, r.Schedule, r, bad, b)
		}
		lt := r.StartedAt.In(q.Zone)
		d.Heatmap[lt.Weekday()][lt.Hour()]++

		for _, sv := range serversOf[r.ID] {
			if q.Server != "" && sv.Name != q.Server {
				continue
			}
			g := server(sv.Name)
			g.Address = cmp.Or(g.Address, sv.Address)
			g.runs[r.ID] = true
			g.Last = max(g.Last, r.StartedAt.UnixMilli())
			if sv.Error != "" {
				g.Unreachable++
				failures = append(failures, statsFailure{Run: r.ID, Title: r.Title, Server: sv.Name, At: r.StartedAt.UnixMilli(), Who: runWho(r), Reason: sv.Error})
			}
		}
		for _, t := range tasksOf[r.ID] {
			if !keepTask(t) {
				continue
			}
			ms := float64(t.Duration.Milliseconds())
			g := server(t.Server)
			g.runs[r.ID] = true
			g.Last = max(g.Last, r.StartedAt.UnixMilli())
			g.Tasks++
			ta := tasks[t.Name]
			if ta == nil {
				ta = &taskAgg{statsTask: statsTask{Name: t.Name}, servers: map[string]bool{}, exits: map[int]int{}, sum: make([]float64, n), cnt: make([]int, n)}
				tasks[t.Name] = ta
			}
			ta.Runs++
			ta.servers[t.Server] = true
			switch t.State {
			case store.StateDone:
				ta.Done++
				s.TaskDone[b]++
			case store.StateUnchanged:
				ta.Unchanged++
				s.TaskSame[b]++
			case store.StateFailed:
				ta.Failed++
				g.Failed++
				g.Spark[b]++
				ta.exits[t.ExitCode]++
				s.TaskFailed[b]++
				failures = append(failures, statsFailure{Run: r.ID, Title: r.Title, Task: t.Name, Server: t.Server, Exit: t.ExitCode, At: r.StartedAt.UnixMilli(), Who: runWho(r)})
			case store.StateSkipped:
				ta.Skipped++
				s.TaskSkipped[b]++
			}
			if t.Duration > 0 {
				ta.durs = append(ta.durs, ms)
				ta.sum[b] += ms
				ta.cnt[b]++
				g.durs = append(g.durs, ms)
				g.Busy += ms
			}
		}
	}

	for i := range n {
		if done := s.Passed[i] + s.Failed[i] + s.Check[i]; done > 0 {
			s.SuccessRate[i] = ptr(float64(s.Passed[i]+s.Check[i]) * 100 / float64(done))
		}
		s.P50[i], s.P95[i] = percentile(durs[i], 50), percentile(durs[i], 95)
	}

	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	for _, ta := range tasks {
		t := ta.statsTask
		t.Servers = len(ta.servers)
		t.Avg, t.P95, t.Max = mean(ta.durs), percentile(ta.durs, 95), percentile(ta.durs, 100)
		t.Spark = make([]*float64, n)
		for i := range n {
			if ta.cnt[i] > 0 {
				t.Spark[i] = ptr(ta.sum[i] / float64(ta.cnt[i]))
			}
		}
		if len(ta.exits) > 0 {
			code := slices.MaxFunc(slices.Sorted(maps.Keys(ta.exits)), func(x, y int) int { return cmp.Compare(ta.exits[x], ta.exits[y]) })
			t.Exit = strconv.Itoa(code)
		}
		if cfg != nil {
			_, t.Link = cfg.Tasks[t.Name]
		}
		d.Tasks = append(d.Tasks, t)
	}
	slices.SortFunc(d.Tasks, func(x, y statsTask) int {
		return cmp.Or(cmp.Compare(y.Failed, x.Failed), cmp.Compare(deref(y.Avg), deref(x.Avg)), cmp.Compare(x.Name, y.Name))
	})
	for _, g := range servers {
		sv := g.statsServer
		sv.Runs = len(g.runs)
		sv.Avg, sv.P95 = mean(g.durs), percentile(g.durs, 95)
		d.Servers = append(d.Servers, sv)
	}
	slices.SortFunc(d.Servers, func(x, y statsServer) int {
		return cmp.Or(cmp.Compare(y.Failed+y.Unreachable, x.Failed+x.Unreachable), cmp.Compare(y.Tasks, x.Tasks), cmp.Compare(x.Name, y.Name))
	})
	d.Who, d.Triggers, d.Titles, d.Schedules = sortedGroups(who), sortedGroups(triggers), sortedGroups(titles), sortedGroups(schedules)

	slices.SortStableFunc(failures, func(x, y statsFailure) int { return cmp.Compare(y.At, x.At) })
	d.Failures = failures[:min(len(failures), 25)]
	slices.SortFunc(slowest, func(x, y statsRun) int { return cmp.Compare(y.Duration, x.Duration) })
	d.Slowest = slowest[:min(len(slowest), 10)]
	return d, nil
}

// statsOptionsOf lists what the filters can pick from in the window, before any filter.
func statsOptionsOf(runs []store.RunSummary, tasksOf map[string][]store.TaskRow, serversOf map[string][]store.ServerRow) statsOptions {
	sv, tk, who, tr, ti := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, r := range runs {
		who[runWho(r)], tr[runTrigger(r)] = true, true
		if r.Title != "" {
			ti[r.Title] = true
		}
		for _, s := range serversOf[r.ID] {
			sv[s.Name] = true
		}
		for _, t := range tasksOf[r.ID] {
			sv[t.Server], tk[t.Name] = true, true
		}
	}
	keys := func(m map[string]bool) []string { return slices.Sorted(maps.Keys(m)) }
	return statsOptions{Servers: keys(sv), Tasks: keys(tk), Who: keys(who), Triggers: keys(tr), Titles: keys(ti)}
}

// statsKPIOf sums up runs for the headline tiles.
func statsKPIOf(runs []store.RunSummary, tasksOf map[string][]store.TaskRow, serversOf map[string][]store.ServerRow, keepTask func(store.TaskRow) bool, now time.Time) statsKPI {
	var k statsKPI
	var durs []float64
	servers, people := map[string]bool{}, map[string]bool{}
	for _, r := range runs {
		k.Runs++
		people[runWho(r)] = true
		switch runState(r, now) {
		case "passed", "check":
			k.Passed++
			k.Finished++
		case "failed":
			k.Failed++
			k.Finished++
		case "running":
			k.Running++
		case "stopped":
			k.Stopped++
		}
		if r.Finished {
			durs = append(durs, float64(r.Duration.Milliseconds()))
		}
		for _, s := range serversOf[r.ID] {
			servers[s.Name] = true
		}
		for _, t := range tasksOf[r.ID] {
			if !keepTask(t) {
				continue
			}
			servers[t.Server] = true
			k.Tasks++
			k.TaskTime += float64(t.Duration.Milliseconds())
			switch t.State {
			case store.StateFailed:
				k.TasksFailed++
			case store.StateDone:
				k.Changed++
			}
		}
	}
	if k.Finished > 0 {
		k.SuccessRate = ptr(float64(k.Passed) * 100 / float64(k.Finished))
	}
	k.P50, k.P95 = percentile(durs, 50), percentile(durs, 95)
	k.Servers, k.People = len(servers), len(people)
	return k
}

// sortedGroups lists groups with the most runs first.
func sortedGroups(m map[string]*statsGroup) []statsGroup {
	out := make([]statsGroup, 0, len(m))
	for _, g := range m {
		out = append(out, *g)
	}
	slices.SortFunc(out, func(x, y statsGroup) int { return cmp.Or(cmp.Compare(y.Runs, x.Runs), strings.Compare(x.Name, y.Name)) })
	return out
}

// percentile is the p-th percentile of xs by nearest rank, or nil when xs is empty.
func percentile(xs []float64, p float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	s := slices.Sorted(slices.Values(xs))
	i := int(float64(len(s))*p/100+0.5) - 1
	return ptr(s[min(max(i, 0), len(s)-1)])
}

// mean is the average of xs, or nil when xs is empty.
func mean(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return ptr(sum / float64(len(xs)))
}

func ptr[T any](v T) *T { return &v }

func deref(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}
