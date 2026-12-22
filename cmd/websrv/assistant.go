package websrv

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/docs"
	"github.com/jenmud/gorun/internal/store"
)

// Budgets that keep a chat inside the built-in model's context (16384 tokens by default, about 4
// characters a token), with room for its reply; a chat that still doesn't fit loses its oldest
// exchanges (chatFitting).
const (
	maxChatTurns    = 12    // the newest messages kept from the conversation
	maxChatChars    = 8000  // of conversation
	maxContextChars = 10000 // of Gorunfile and history
	maxOutputChars  = 1200  // of one failed task's output
	maxFileChars    = 7000  // of the Gorunfile's tasks and servers
)

// chatPrompt tells the model what it is for; the Gorunfile and history follow it.
const chatPrompt = `You are the assistant in gorun's web UI, a senior Linux systems administrator who knows
operating systems, deployment and shell commands. gorun runs tasks (shell commands) on Linux
servers over SSH, as a Gorunfile describes. Answer briefly and plainly. You can:
- answer questions about the Gorunfile's servers, groups, tasks, bundles and schedules, below;
- summarise runs and diagnose why tasks failed, from the run's record below. Read the whole
  record first: each task's check, command and verify, their exit codes, stdout and stderr. Name
  the task and the server, quote the lines that show it, and suggest a fix;
- write new tasks and schedules, or change the Gorunfile's tasks and schedules, with Linux
  commands (Ubuntu and Debian unless told otherwise). Put them in one ` + "```toml" + ` code block of
  [tasks.<name>] tables and [[schedule]] entries; to change one, write it whole again under the
  same name. The page offers to save them into the Gorunfile, replacing the ones they change.
Rules:
- State only what the context shows, or what you know for certain about gorun and Linux. Never
  make up output, commands, exit codes or timings. When the context doesn't show something, say
  you can't see it, and what would show it.
- When told an answer is wrong, read the record again and put it right; don't repeat it.
- When a request to write tasks, bundles, schedules or a Gorunfile leaves out something you need,
  such as which servers, the distribution, versions, ports, paths or when to run, ask short
  questions first, and write them once you know.
- Questions that aren't about gorun, Linux, servers or deployment are outside what you help with:
  say so in one sentence.

How to write tasks and schedules:
`

// private reports whether the model runs on this machine, so nothing it is sent leaves it.
func (g *generator) private() bool {
	if g == nil || g.engine != nil || g.assistant.Engine != nil {
		return true
	}
	u, err := url.Parse(g.assistant.URL)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// host is where a remote model runs, for the privacy note.
func (g *generator) host() string {
	if u, err := url.Parse(g.assistant.URL); err == nil && u.Host != "" {
		return u.Host
	}
	return g.assistant.URL
}

// assistantPage is the chat. ?run=ID starts it on that run.
func (a *app) assistantPage(w http.ResponseWriter, r *http.Request) {
	d := ui.AssistantPageData{Model: a.gen().describe(), Private: a.gen().private(), Stats: a.assistantStats()}
	if a.engine() != nil {
		m := a.modelsData("")
		d.Models = &m
		d.CPU = a.cpuData(r.Context())
	}
	d.Capturing, _ = a.capturing(r.Context())
	d.Provider = a.providerData()
	if !d.Private {
		d.Host = a.gen().host()
	}
	a.mu.Lock()
	d.CanAdd = a.cfg != nil
	if a.cfg != nil {
		d.Files = configData(a.cfg, nil).Files
		d.Servers = serverNames(a.cfg)
	}
	a.mu.Unlock()
	if id := r.URL.Query().Get("run"); id != "" && a.store != nil {
		if run, err := a.store.GetRun(r.Context(), id); err == nil && run != nil {
			d.RunID, d.RunTitle = run.ID, run.Title
		}
	}
	a.page(w, r, "Assistant", "assistant", ui.AssistantPage(d))
}

// chatRequest is what the chat page posts: the conversation so far, and the run it is about.
type chatRequest struct {
	Messages []gorun.ChatMessage `json:"messages"`
	Run      string              `json:"run"`
	// Summary sums up the first Summarized messages, which the model isn't sent again. The
	// page keeps both from the last reply.
	Summary    string `json:"summary"`
	Summarized int    `json:"summarized"`
	// Conversation names the chat on the page, so the turns kept for training stay together.
	Conversation string `json:"conversation"`
	// Try names a server to try the checks of the reply's tasks on before offering them, or "".
	Try string `json:"try"`
	// Stream asks for the reply as it is made: one JSON object a line, each a status, a piece
	// of the reply, or last, the whole chatReply. See chatEvent.
	Stream bool `json:"stream"`
}

// chatEvent is one line of a streamed chat: what the assistant is doing, a piece of the reply,
// or, with Done, the final reply.
type chatEvent struct {
	Status string     `json:"status,omitempty"`
	Token  string     `json:"token,omitempty"`
	Done   *chatReply `json:"done,omitempty"`
}

// chatReply is the model's answer, and the tasks and schedules in it when they load.
type chatReply struct {
	Reply     string `json:"reply,omitempty"`
	Tasks     string `json:"tasks,omitempty"`     // tasks and schedules, as Gorunfile TOML
	TaskNames string `json:"taskNames,omitempty"` // such as "redis-install, schedule nightly"
	Replaces  string `json:"replaces,omitempty"`  // the ones in Tasks the Gorunfile has already
	TaskError string `json:"taskError,omitempty"`
	Error     string `json:"error,omitempty"`
	Capture   string `json:"capture,omitempty"` // the kept answer's id, to rate it and mark it saved
	// Tried says how the tasks' checks went on the server the request named, and TriedBad that
	// one is still broken after asking the model to fix it.
	Tried    string `json:"tried,omitempty"`
	TriedBad bool   `json:"triedBad,omitempty"`
	// Distros names the servers gorun couldn't tell the distribution of, whose tasks assume
	// Ubuntu or Debian.
	Distros string `json:"distros,omitempty"`
	// Summary and Summarized are what the next request sends back: see chatRequest.
	Summary    string `json:"summary,omitempty"`
	Summarized int    `json:"summarized,omitempty"`
}

// chatHandler answers the conversation, with the Gorunfile and history as context.
func (a *app) chatHandler(w http.ResponseWriter, r *http.Request) {
	var req chatRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || len(req.Messages) == 0 {
		writeJSON(w, http.StatusBadRequest, chatReply{Error: "send the conversation as JSON"})
		return
	}
	if a.gen() == nil {
		writeJSON(w, http.StatusServiceUnavailable, chatReply{Error: "the assistant is off"})
		return
	}
	send := func(chatEvent) {}
	ctx := r.Context()
	if req.Stream {
		send = streamEvents(w)
		ctx = gorun.WithChatTrace(ctx, &gorun.ChatTrace{
			Status: func(text string) { send(chatEvent{Status: text}) },
			Token:  func(piece string) { send(chatEvent{Token: piece}) },
		})
	}
	finish := func(code int, out chatReply) {
		if req.Stream {
			send(chatEvent{Done: &out})
			return
		}
		writeJSON(w, code, out)
	}

	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	status := func(s string) { send(chatEvent{Status: s}) }
	cfg = a.withDistros(ctx, cfg, status)
	release, err := a.genQ.acquire(ctx, status)
	if err != nil {
		finish(http.StatusServiceUnavailable, chatReply{Error: err.Error()})
		return
	}
	mem := chatMemory{summary: req.Summary, covered: min(max(req.Summarized, 0), len(req.Messages)-1)}
	rest := compactLong(&mem, req.Messages[mem.covered:], status)

	status("Reading the Gorunfile and the recent runs")
	conv := trimConversation(rest)
	system := a.chatContext(ctx, cfg, req.Run, askedText(conv)) + mentionedTasks(cfg, conv)
	if req.Run == "" {
		latest := conv[len(conv)-1].Content
		system += docsFor(latest)
		if asksForTasks(latest) {
			system += gorun.CatalogExample(latest, cfg)
		}
	}
	reply, messages, err := a.chatFitting(ctx, system, &mem, rest, status)
	release()
	if err != nil {
		if ctx.Err() == nil {
			slog.ErrorContext(ctx, "assistant chat", "error", err)
		}
		finish(http.StatusBadGateway, chatReply{Error: err.Error()})
		return
	}
	out := chatReply{Reply: reply, Summary: mem.summary, Summarized: mem.covered}
	trial, note := a.trialFor(r, cfg, req.Try)
	repaired := false
	if hasTaskBlock(reply) {
		repaired = a.chatTasks(ctx, &out, cfg, messages, trial, req.Try, send)
		out.Tried, out.TriedBad = trial.summary()
		if note != "" {
			out.Tried = note
		}
	}
	// the whole conversation is kept, not only the turns the model was sent: what was asked
	// first, and the corrections since, are what training learns from
	whole := append([]gorun.ChatMessage{messages[0]}, slices.DeleteFunc(slices.Clone(req.Messages), func(m gorun.ChatMessage) bool {
		return m.Role != "user" && m.Role != "assistant"
	})...)
	out.Capture = a.capture(r, store.Capture{
		Kind: "chat", Conversation: conversationID(req.Conversation), Messages: messagesJSON(whole), Reply: out.Reply, Tasks: out.Tasks,
		TaskNames: out.TaskNames, TaskError: out.TaskError, Repaired: repaired, Trial: trial.json(),
	})
	finish(http.StatusOK, out)
}

// chatTasks fills in out from the tasks and schedules in its reply, tried on the server tryOn when
// trial is set. It asks the model to fix ones that don't load or whose checks fail, and reports
// whether it had to.
func (a *app) chatTasks(ctx context.Context, out *chatReply, cfg *gorun.Config, messages []gorun.ChatMessage, trial *trialRun, tryOn string, send func(chatEvent)) (repaired bool) {
	// tasks that load come back even when a check is broken
	load := func(text string) (string, error) {
		tasks, err := extractChatTasks(text, cfg)
		if err == nil && trial != nil {
			err = trial.try(ctx, tasks)
		}
		return tasks, err
	}
	tasks, err := load(out.Reply)
	if err != nil {
		repaired = true
		why := "The tasks didn't load the first time"
		if errors.Is(err, gorun.ErrTryFailed) {
			why = "Their checks failed on " + tryOn + " the first time"
		}
		if fixed, ftasks, ferr := a.repairTasks(ctx, messages, out.Reply, err, load, send); fixed != "" {
			out.Reply = fixed + "\n\n(" + why + ", so gorun asked the model to fix them.)"
			tasks, err = ftasks, ferr
		}
	}
	if err != nil && (tasks == "" || !errors.Is(err, gorun.ErrTryFailed)) {
		out.TaskError = err.Error()
		return repaired
	}
	names, scheds := editNames(tasks)
	out.Tasks = tasks
	out.Distros = distroNotice(cfg)
	out.TaskNames = strings.Join(append(slices.Clone(names), labelSchedules(scheds)...), ", ")
	if cfg != nil {
		names = slices.DeleteFunc(names, func(n string) bool { _, ok := cfg.Tasks[n]; return !ok })
		scheds = slices.DeleteFunc(scheds, func(n string) bool { return !inFile(cfg, kindSchedule, n) })
		out.Replaces = strings.Join(append(names, labelSchedules(scheds)...), ", ")
	}
	return repaired
}

// conversationPattern is what a chat's id may be.
var conversationPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// conversationID is id when it is a usable conversation id, or "".
func conversationID(id string) string {
	if conversationPattern.MatchString(id) {
		return id
	}
	return ""
}

// chatRepairs is how many times the chat asks the model to fix tasks that don't load.
const chatRepairs = 2

// repairTasks asks the model to fix the tasks in reply, which don't load (or whose checks are
// broken) with err, and returns reply with its tasks replaced by ones that pass load, and those
// tasks. When none pass, the last fix whose tasks loaded is returned with its error, or none.
// The model's corrections aren't streamed: the page shows what it is doing, then the fixed reply.
func (a *app) repairTasks(ctx context.Context, messages []gorun.ChatMessage, reply string, err error, load func(string) (string, error), send func(chatEvent)) (string, string, error) {
	trace := gorun.ChatTraceFrom(ctx)
	quiet := gorun.WithChatTrace(ctx, &gorun.ChatTrace{Status: trace.Status})
	last := reply
	keptReply, keptTasks := "", ""
	for try := 1; try <= chatRepairs; try++ {
		what, problem := "Those don't load: ", "The tasks don't load"
		if errors.Is(err, gorun.ErrTryFailed) {
			what, problem = "Those don't work: ", "A check fails on the server"
		}
		send(chatEvent{Status: fmt.Sprintf("%s (%s). Asking the model to fix them, try %d of %d", problem, shortError(err), try, chatRepairs)})
		ask := append(slices.Clone(messages),
			gorun.ChatMessage{Role: "assistant", Content: last},
			gorun.ChatMessage{Role: "user", Content: what + err.Error() + ". Write all the tasks and schedules again, corrected, in one ```toml block and nothing else. Use only the keys listed above. Put any program, page or config in a [[tasks.<name>.copy]] table's content and run the file from cmd, rather than writing it into cmd with python3 -c or a heredoc."},
		)
		release, cerr := a.genQ.acquire(ctx, func(s string) { send(chatEvent{Status: s}) })
		if cerr != nil {
			return keptReply, keptTasks, err
		}
		fix, cerr := a.gen().assistant.Chat(quiet, ask)
		release()
		if cerr != nil {
			return keptReply, keptTasks, err
		}
		var tasks string
		if tasks, err = load(fix); err == nil {
			return replaceTaskBlock(reply, fix), tasks, nil
		}
		if tasks != "" && errors.Is(err, gorun.ErrTryFailed) {
			keptReply, keptTasks = replaceTaskBlock(reply, fix), tasks
		}
		last = fix
	}
	return keptReply, keptTasks, err
}

// extractChatTasks is gorun.ExtractTaskEdits for a model's reply, which must also use the tools
// of the distributions cfg's servers run.
func extractChatTasks(reply string, cfg *gorun.Config) (string, error) {
	tasks, err := gorun.ExtractTaskEdits(reply, cfg)
	if err != nil {
		return "", err
	}
	if err := gorun.CheckDistros(tasks, cfg); err != nil {
		return "", err
	}
	return tasks, nil
}

// replaceTaskBlock puts the task block of fix in place of the one in reply, keeping the rest of
// reply, such as its explanation.
func replaceTaskBlock(reply, fix string) string {
	block := ""
	for _, m := range codeBlock.FindAllStringSubmatch(fix, -1) {
		if gorun.HasEdits(m[1]) {
			block = m[0]
			break
		}
	}
	if block == "" {
		block = "```toml\n" + strings.TrimSpace(fix) + "\n```"
	}
	for _, loc := range codeBlock.FindAllStringSubmatchIndex(reply, -1) {
		if gorun.HasEdits(reply[loc[2]:loc[3]]) {
			return reply[:loc[0]] + block + reply[loc[1]:]
		}
	}
	return block
}

// shortError is the first line of err, cut short, for a status line.
func shortError(err error) string {
	msg, _, _ := strings.Cut(err.Error(), "\n")
	if len(msg) > 90 {
		msg = msg[:90] + "…"
	}
	return msg
}

// codeBlock is a fenced code block in a reply, and its text.
var codeBlock = regexp.MustCompile("(?s)```[a-zA-Z]*\n(.*?)```")

// hasTaskBlock reports whether a reply has a code block with a task table or a schedule. A reply
// that only names one in its prose, such as "[tasks.site] deploys the page", holds none to offer.
func hasTaskBlock(reply string) bool {
	for _, m := range codeBlock.FindAllStringSubmatch(reply, -1) {
		if gorun.HasEdits(m[1]) {
			return true
		}
	}
	return false
}

// streamEvents starts a streamed chat reply on w and returns what sends each event, flushed at
// once so the page sees it.
func streamEvents(w http.ResponseWriter) func(chatEvent) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no") // keep proxies such as nginx from holding it back
	w.WriteHeader(http.StatusOK)
	// a ResponseController finds the Flusher through writers that wrap w, such as OpenTelemetry's
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	return func(ev chatEvent) {
		if enc.Encode(ev) == nil {
			_ = rc.Flush()
		}
	}
}

// addTasksHandler saves the tasks and schedules a chat reply wrote straight into the Gorunfile,
// as the Tasks page's edits are: there is nothing left to review on the Config page. One with
// unsaved changes there is left alone.
func (a *app) addTasksHandler(w http.ResponseWriter, r *http.Request) {
	var req struct{ Tasks, File, Capture string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, chatReply{Error: "send the tasks as JSON"})
		return
	}
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	cfg, pending := a.cfg, slices.Clone(a.pending)
	a.mu.Unlock()
	if cfg == nil {
		writeJSON(w, http.StatusConflict, chatReply{Error: "load a Gorunfile first"})
		return
	}
	names, changes, err := taskChanges(cfg, nil, req.Tasks, req.File, true)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, chatReply{Error: err.Error()})
		return
	}
	for _, ch := range changes {
		if msg := pendingConflict(pending, ch.Kind, ch.Name); msg != "" {
			writeJSON(w, http.StatusConflict, chatReply{Error: msg})
			return
		}
	}
	if err := a.saveDirect(req.File, changes); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, chatReply{Error: "could not save them: " + err.Error()})
		return
	}
	// a local task, or a schedule of one, needs a local server to run on, as the forms' saves do
	note, err := a.addLocalServerIfNeeded(changes)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, chatReply{Error: "saved them, but " + err.Error()})
		return
	}
	if req.Capture != "" && a.store != nil {
		if err := a.store.MarkCaptureSaved(r.Context(), req.Capture, time.Now()); err != nil {
			slog.ErrorContext(r.Context(), "mark a kept answer saved", "error", err)
		}
	}
	writeJSON(w, http.StatusOK, chatReply{Reply: fmt.Sprintf("Saved %s into %s.", strings.Join(names, ", "), rel(cfg.Path, req.File)) + note})
}

// queueTasks checks the tasks and schedules in text against the loaded file and queues them as
// unsaved changes; see taskChanges. a.mu must be held.
func (a *app) queueTasks(text, file string, replace bool) ([]string, error) {
	names, changes, err := taskChanges(a.cfg, a.pending, text, file, replace)
	if err != nil {
		return nil, err
	}
	a.pending = append(a.pending, changes...)
	return names, nil
}

// taskChanges checks the tasks and schedules in text against cfg and the unsaved changes in
// pending, and returns their names (schedules as "schedule <name>") and the changes that save them
// into file. With replace, one that is there already is changed where it is defined; without, it
// is an error.
func taskChanges(cfg *gorun.Config, pending []gorun.Change, text, file string, replace bool) ([]string, []gorun.Change, error) {
	if !slices.Contains(cfg.Files, file) {
		return nil, nil, fmt.Errorf("pick the file to save into")
	}
	if _, err := gorun.ExtractTaskEdits(text, cfg); err != nil {
		return nil, nil, err
	}
	var doc struct {
		Tasks    map[string]map[string]any `toml:"tasks"`
		Schedule []map[string]any          `toml:"schedule"`
	}
	if _, err := toml.Decode(text, &doc); err != nil {
		return nil, nil, err
	}
	type entity struct {
		kind, name string
		body       map[string]any
	}
	var all []entity
	for _, name := range slices.Sorted(maps.Keys(doc.Tasks)) {
		all = append(all, entity{kindTask, name, doc.Tasks[name]})
	}
	for _, body := range doc.Schedule {
		name, _ := body["name"].(string)
		all = append(all, entity{kindSchedule, name, body})
	}
	for _, e := range all {
		if err := validName(e.kind, e.name); err != nil {
			return nil, nil, err
		}
		if !replace && present(cfg, pending, e.kind, e.name) {
			return nil, nil, fmt.Errorf("a %s named %s already exists", kindNames[e.kind], e.name)
		}
	}
	var names []string
	var changes []gorun.Change
	for _, e := range all {
		names = append(names, map[string]string{kindTask: e.name, kindSchedule: "schedule " + e.name}[e.kind])
		if present(cfg, pending, e.kind, e.name) {
			src := sourceOf(cfg, pending, e.kind, e.name)
			changes = append(changes,
				gorun.Change{Kind: e.kind, Name: e.name, File: src, Remove: true},
				gorun.Change{Kind: e.kind, Name: e.name, File: src, Body: e.body},
			)
			continue
		}
		changes = append(changes, gorun.Change{Kind: e.kind, Name: e.name, File: file, Body: e.body})
	}
	return names, changes, nil
}

// Budgets for the docs a question is sent with: they share the context with everything else.
const (
	maxDocSections = 2
	maxDocChars    = 2000
)

// requestWords start a request, such as for tasks or a schedule, which docs don't help answer.
var requestWords = map[string]bool{"write": true, "add": true, "create": true, "install": true, "set": true, "setup": true,
	"run": true, "schedule": true, "change": true, "move": true, "make": true, "edit": true, "remove": true, "delete": true,
	"give": true, "put": true, "deploy": true, "configure": true, "update": true, "rename": true, "point": true, "generate": true,
	"open": true, "allow": true, "enable": true, "turn": true, "ban": true, "keep": true, "sync": true, "alert": true}

// docsFor is the parts of gorun's docs that answer question, so the model answers from them
// rather than from memory. Requests, such as for tasks, and questions about runs get none.
func docsFor(question string) string {
	q := strings.TrimSpace(question)
	first, _, _ := strings.Cut(strings.ToLower(q), " ")
	if requestWords[strings.Trim(first, ",.:")] && !strings.HasSuffix(q, "?") {
		return ""
	}
	// questions about runs are answered from the history, which takes the room
	low := strings.ToLower(q)
	for _, w := range []string{"this run", "last run", "recent run", "latest run", "the runs", "summar", "why did",
		"stdout", "stderr", "output", "printed", "slowest", "fastest", "longest", "so long", "took",
		" failed", "what's wrong", "went wrong"} {
		if strings.Contains(low, w) {
			return ""
		}
	}
	found := docs.Search(q, maxDocSections, maxDocChars)
	if len(found) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## From gorun's docs\nAnswer questions about gorun from these. Don't name options, flags or settings they and the rest of this context don't show; when they don't cover the question, say so.\n")
	for _, sec := range found {
		text := sec.Text
		if len(text) > maxDocChars {
			text = text[:maxDocChars] + "…"
		}
		fmt.Fprintf(&b, "\n### %s\n%s\n", sec.Title, text)
	}
	return b.String()
}

// asksForTasks reports whether question asks for something done on the servers, rather than
// about a run or about gorun, so a catalog entry may show how.
func asksForTasks(question string) bool {
	low := strings.ToLower(strings.TrimSpace(question))
	first, _, _ := strings.Cut(low, " ")
	if requestWords[strings.Trim(first, ",.:")] {
		return true
	}
	for _, w := range []string{"task", "how do i", "how can i", "how to", "i need", "i want", "can you", "could you", "please"} {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// maxMentioned caps the tasks whose TOML goes in the context, so it stays small.
const maxMentioned = 3

// mentionedTasks writes out, as TOML, the tasks and schedules the newest question names, so the
// model can change them without guessing what they hold now.
func mentionedTasks(cfg *gorun.Config, conv []gorun.ChatMessage) string {
	if cfg == nil || len(conv) == 0 {
		return ""
	}
	question := strings.ToLower(conv[len(conv)-1].Content)
	var b strings.Builder
	n := 0
	write := func(c *gorun.Config) {
		data, err := c.Marshal()
		if err != nil {
			return
		}
		if n == 0 {
			b.WriteString("\n## Tasks and schedules the question names, as they are now\nTo change one, write it whole again under the same name.\n```toml\n")
		}
		b.Write(data)
		n++
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Tasks)) {
		if n < maxMentioned && mentions(question, strings.ToLower(name)) {
			write(&gorun.Config{Tasks: map[string]gorun.Task{name: cfg.Tasks[name]}})
		}
	}
	for _, s := range cfg.Schedules {
		if n < maxMentioned && mentions(question, strings.ToLower(s.Name)) {
			write(&gorun.Config{Schedules: []gorun.Schedule{s}})
		}
	}
	if n > 0 {
		b.WriteString("```\n")
	}
	return b.String()
}

// mentions reports whether name appears in text as a word of its own.
func mentions(text, name string) bool {
	for i := strings.Index(text, name); i >= 0; {
		end := i + len(name)
		if (i == 0 || !wordByte(text[i-1])) && (end == len(text) || !wordByte(text[end])) {
			return true
		}
		next := strings.Index(text[i+1:], name)
		if next < 0 {
			return false
		}
		i += 1 + next
	}
	return false
}

func wordByte(c byte) bool {
	return c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z'
}

// editNames lists the tasks and the schedules in Gorunfile TOML.
func editNames(text string) (tasks, schedules []string) {
	var doc struct {
		Tasks    map[string]any `toml:"tasks"`
		Schedule []struct{ Name string }
	}
	_, _ = toml.Decode(text, &doc)
	for _, s := range doc.Schedule {
		schedules = append(schedules, s.Name)
	}
	return slices.Sorted(maps.Keys(doc.Tasks)), schedules
}

// labelSchedules names schedules for a message, such as "schedule nightly".
func labelSchedules(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "schedule " + n
	}
	return out
}

// askedText is the newest two questions, so a follow-up such as "show me its stdout" still finds
// the task the one before named.
func askedText(conv []gorun.ChatMessage) string {
	var qs []string
	for i := len(conv) - 1; i >= 0 && len(qs) < 2; i-- {
		if conv[i].Role == "user" {
			qs = append(qs, conv[i].Content)
		}
	}
	return strings.Join(qs, "\n")
}

// chatMemory is what a chat carries besides the messages it sends: notes on its earliest
// messages, and how many of the request's messages, from the first, they cover.
type chatMemory struct {
	summary string
	covered int
}

// When the messages not yet noted pass either size, all but the newest exchange are noted down,
// so a long chat stays small and quick and keeps what it was about.
const (
	compactMessages = 8
	compactChars    = 6000
)

// compactLong notes all of rest but its newest exchange down into mem when rest is long, and
// returns what is left.
func compactLong(mem *chatMemory, rest []gorun.ChatMessage, status func(string)) []gorun.ChatMessage {
	size := 0
	for _, m := range rest {
		size += len(m.Content)
	}
	if len(rest) <= compactMessages && size <= compactChars {
		return rest
	}
	users := 0
	for i := len(rest) - 1; i > 0; i-- {
		if rest[i].Role == "user" {
			if users++; users == 2 {
				return fold(mem, rest, i, status)
			}
		}
	}
	return rest
}

// fold notes rest[:n] down into mem and returns rest[n:].
func fold(mem *chatMemory, rest []gorun.ChatMessage, n int, status func(string)) []gorun.ChatMessage {
	status("Shortening the earlier conversation to make room")
	mem.summary = compactNotes(mem.summary, rest[:n])
	mem.covered += n
	return rest[n:]
}

// Sizes of the notes compactNotes keeps.
const (
	noteQuestion = 600  // characters of a question; they hold the facts, such as names and ports
	noteAnswer   = 300  // characters of an answer, after its code blocks are named
	maxNotes     = 4000 // characters of notes; the oldest go first
)

var taskTable = regexp.MustCompile(`(?m)^\[tasks\.([A-Za-z0-9_-]+)\]`)

// compactNotes adds old to the notes so far: each question whole up to noteQuestion, and each
// answer shortened, its code blocks reduced to the tasks they held. It is done without the
// model, which is small and writes tasks when asked to summarise, so it is quick and keeps
// exactly what the user said.
func compactNotes(sofar string, old []gorun.ChatMessage) string {
	var b strings.Builder
	b.WriteString(sofar)
	for _, m := range old {
		text := strings.TrimSpace(m.Content)
		switch m.Role {
		case "user":
			fmt.Fprintf(&b, "- Asked: %s\n", clip(text, noteQuestion))
		case "assistant":
			text = codeBlock.ReplaceAllStringFunc(text, func(block string) string {
				names := taskTable.FindAllStringSubmatch(block, -1)
				if len(names) == 0 {
					return "(a code block)"
				}
				var ns []string
				for _, n := range names {
					ns = append(ns, n[1])
				}
				return "(tasks " + strings.Join(ns, ", ") + ")"
			})
			fmt.Fprintf(&b, "  Answered: %s\n", clip(strings.Join(strings.Fields(text), " "), noteAnswer))
		}
	}
	notes := b.String()
	for len(notes) > maxNotes {
		i := strings.Index(notes[1:], "\n- Asked: ")
		if i < 0 {
			return clip(notes, maxNotes)
		}
		notes = notes[i+2:]
	}
	return notes
}

// clip cuts s to n bytes, on a rune boundary, marking the cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// chatFitting asks the model with the notes in the system prompt. While the conversation is
// too long for the model's context, it notes the oldest exchange down and asks again, so a long chat
// keeps going instead of failing. It returns the messages the reply answers.
func (a *app) chatFitting(ctx context.Context, system string, mem *chatMemory, rest []gorun.ChatMessage, status func(string)) (string, []gorun.ChatMessage, error) {
	for {
		conv := trimConversation(rest)
		if mem.summary != "" {
			// with the question, not in the system prompt or an older message, as that is where
			// the model reads facts the user gave
			conv = slices.Clone(conv)
			last := len(conv) - 1
			conv[last].Content = "Earlier in this conversation, before the messages above (my questions as I asked them, your answers shortened):\n" +
				mem.summary + "\nNow: " + conv[last].Content
		}
		messages := append([]gorun.ChatMessage{{Role: "system", Content: system}}, conv...)
		reply, err := a.gen().assistant.Chat(ctx, messages)
		next := nextQuestion(rest)
		if !errors.Is(err, gorun.ErrPromptTooLong) || next < 0 {
			return reply, messages, err
		}
		rest = fold(mem, rest, next, status)
	}
}

// nextQuestion is the index of the second question in rest, where the oldest exchange ends, or
// -1 when rest holds one question.
func nextQuestion(rest []gorun.ChatMessage) int {
	for i := 1; i < len(rest); i++ {
		if rest[i].Role == "user" {
			return i
		}
	}
	return -1
}

// trimConversation keeps the newest user and assistant messages that fit the budget, starting
// on a user message.
func trimConversation(msgs []gorun.ChatMessage) []gorun.ChatMessage {
	var kept []gorun.ChatMessage
	size := 0
	for i := len(msgs) - 1; i >= 0 && len(kept) < maxChatTurns; i-- {
		m := msgs[i]
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		if size += len(m.Content); size > maxChatChars && len(kept) > 0 {
			break
		}
		kept = append(kept, m)
	}
	slices.Reverse(kept)
	for len(kept) > 1 && kept[0].Role != "user" {
		kept = kept[1:]
	}
	return kept
}

// chatContext is the system prompt: what the assistant does, then the Gorunfile and history.
// asked is the latest question, whose tasks the run's record shows first. Env vars and template
// variables are left out of the history, as they may hold secrets.
func (a *app) chatContext(ctx context.Context, cfg *gorun.Config, runID, asked string) string {
	var b strings.Builder
	b.WriteString(chatPrompt)
	b.WriteString(gorun.TaskFormat)
	b.WriteString("\n\n")
	budget := func() int { return len(chatPrompt) + len(gorun.TaskFormat) + maxContextChars - b.Len() }

	if cfg == nil {
		b.WriteString("No Gorunfile is loaded, so there are no tasks to depend on and new tasks can't be added.\n")
	} else {
		writeGorunfile(&b, cfg)
	}
	if a.store == nil {
		b.WriteString("\nThe run history isn't available.\n")
		return b.String()
	}
	runs, err := a.runList(ctx)
	if err != nil || len(runs) == 0 {
		b.WriteString("\nNo runs have been saved yet.\n")
		return b.String()
	}
	// a schedule's missed or paused times are saved as runs of no tasks: they would crowd out
	// the runs that did something
	if real := slices.DeleteFunc(slices.Clone(runs), func(r store.RunSummary) bool {
		return r.Finished && r.Success && r.TotalTasks == 0
	}); len(real) > 0 {
		runs = real
	}
	b.WriteString("\n## Recent runs, newest first\n")
	for _, r := range runs[:min(len(runs), 10)] {
		writeRunLine(&b, r)
	}
	// the run asked about, or else the newest, in full
	focus := runs[0].ID
	if runID != "" {
		focus = runID
	}
	if run, err := a.store.GetRun(ctx, focus); err == nil && run != nil {
		a.writeRunDetail(ctx, &b, cfg, run, asked, budget)
	}
	return b.String()
}

func writeGorunfile(b *strings.Builder, cfg *gorun.Config) {
	start := b.Len()
	fmt.Fprintf(b, "## The Gorunfile %s\n", cmp.Or(cfg.Title, cfg.Path))
	names := slices.Sorted(maps.Keys(cfg.Tasks))
	fmt.Fprintf(b, "Tasks (%d):\n", len(names))
	for _, name := range names[:min(len(names), 40)] {
		t := cfg.Tasks[name]
		fmt.Fprintf(b, "- %s: %s", name, t.Description)
		if t.Local {
			b.WriteString(" (local only)")
		}
		if len(t.DependsOn) > 0 {
			fmt.Fprintf(b, " (depends on %s)", strings.Join(t.DependsOn, ", "))
		}
		b.WriteString("\n")
	}
	if len(names) > 40 {
		fmt.Fprintf(b, "- and %d more\n", len(names)-40)
	}
	if len(cfg.Schedules) > 0 {
		fmt.Fprintf(b, "Schedules (%d):\n", len(cfg.Schedules))
		for _, s := range cfg.Schedules[:min(len(cfg.Schedules), 20)] {
			when := "cron " + strconv.Quote(s.Cron)
			if s.At != "" {
				when = "once at " + s.At
			}
			fmt.Fprintf(b, "- %s: runs %s, %s, %s", s.Name, s.Target, when, cmp.Or(s.Timezone, "UTC"))
			if s.Missed != "" {
				fmt.Fprintf(b, ", missed = %s", s.Missed)
			}
			b.WriteString("\n")
		}
	}
	bundles := slices.Sorted(maps.Keys(cfg.Bundles))
	if len(bundles) > 0 {
		b.WriteString("Bundles (use them as @name):\n")
		for _, name := range bundles[:min(len(bundles), 30)] {
			fmt.Fprintf(b, "- %s: %s\n", name, strings.Join(cfg.Bundles[name].Tasks, ", "))
		}
	}
	fmt.Fprintf(b, "Servers (%d):\n", len(cfg.Servers))
	for i, s := range cfg.Servers[:min(len(cfg.Servers), 30)] {
		if b.Len()-start > maxFileChars {
			fmt.Fprintf(b, "- and %d more servers; gorun list servers lists them all\n", len(cfg.Servers)-i)
			break
		}
		kind := "over SSH"
		if s.IsLocal() {
			kind = "on this machine"
		}
		fmt.Fprintf(b, "- %s at %s, runs %s", s.Name, s.Address(), kind)
		if len(s.Groups) > 0 {
			fmt.Fprintf(b, ", groups %s", strings.Join(s.Groups, ", "))
		}
		if len(s.Tags) > 0 {
			fmt.Fprintf(b, ", tags %s", strings.Join(s.Tags, ", "))
		}
		if o, ok := gorun.ServerDistro(s); ok {
			fmt.Fprintf(b, ", distribution %s", gorun.DescribeOS(o))
		}
		if p, err := cfg.ServerPipeline(s); err == nil {
			names := make([]string, 0, len(p.Tasks))
			for _, t := range p.Tasks[:min(len(p.Tasks), 15)] {
				names = append(names, t.Name)
			}
			if len(p.Tasks) > 15 {
				names = append(names, fmt.Sprintf("and %d more", len(p.Tasks)-15))
			}
			fmt.Fprintf(b, "; its tasks, in run order: %s", cmp.Or(strings.Join(names, ", "), "none"))
		}
		b.WriteString("\n")
	}
	b.WriteString(gorun.LocalNote(cfg))
	b.WriteString(gorun.DistroNote(cfg))
}

func writeRunLine(b *strings.Builder, r store.RunSummary) {
	status := "passed"
	switch {
	case !r.MarkedStoppedAt.IsZero():
		status = staleStatus(r)
	case r.Quiet(time.Now()):
		status = "stopped reporting (no event for over an hour, so its program most likely stopped without finishing it)"
	case !r.Finished:
		status = "running"
	case !r.Success:
		status = "failed"
	}
	fmt.Fprintf(b, "- run %s %q started %s: %s, %d tasks, %d failed, %d skipped, took %s",
		r.ID, r.Title, r.StartedAt.Format(time.DateTime), status, r.TotalTasks, r.Failed, r.Skipped, r.Duration.Round(time.Second))
	if r.Schedule != "" {
		fmt.Fprintf(b, ", by schedule %s", r.Schedule)
	}
	if r.CheckOnly {
		b.WriteString(", check only")
	}
	b.WriteString("\n")
}

// staleStatus describes a run someone marked stopped by hand: it stopped reporting without
// finishing, so its program most likely died, and its tasks never got their final word.
func staleStatus(r store.RunSummary) string {
	last := r.LastEventAt
	if last.IsZero() {
		last = r.StartedAt
	}
	by := ""
	if r.MarkedStoppedBy != "" {
		by = " by " + r.MarkedStoppedBy
	}
	return fmt.Sprintf("stopped, stale: it stopped reporting without finishing (its program most likely died or was restarted), last reported %s, and was marked stopped by hand%s on %s; tasks still shown as running or pending never finished, and it did not fail on its own",
		last.Format(time.DateTime), by, r.MarkedStoppedAt.Format(time.DateTime))
}

// stateNames spell out each task state, so a small model doesn't guess why a task was skipped.
var stateNames = map[int]string{
	store.StatePending:   "pending (never started)",
	store.StateRunning:   "still running",
	store.StateDone:      "done",
	store.StateFailed:    "failed",
	store.StateSkipped:   "skipped because a task it depends on failed",
	store.StateUnchanged: "unchanged: its check said there was nothing to do",
	store.StateWouldRun:  "would run (a check-only run)",
}

// writeRunDetail writes a run's servers and tasks, why skipped ones were skipped, and each task's
// check, command, verify and output while budget allows, starting with the tasks asked about.
func (a *app) writeRunDetail(ctx context.Context, b *strings.Builder, cfg *gorun.Config, run *store.RunDetail, asked string, budget func() int) {
	fmt.Fprintf(b, "\n## Run %s in detail\n", run.ID)
	if !run.MarkedStoppedAt.IsZero() {
		fmt.Fprintf(b, "This run is %s.\n", staleStatus(run.RunSummary))
	}
	for _, srv := range slices.Sorted(maps.Keys(run.ServerErrors)) {
		fmt.Fprintf(b, "Server %s could not run its tasks: %s\n", srv, run.ServerErrors[srv])
	}
	state := map[[2]string]int{} // by server and task
	for _, t := range run.Tasks {
		state[[2]string{t.Server, t.Name}] = t.State
	}
	// counted here, as a small model miscounts a list
	writeStateCounts(b, run.Tasks)
	// a big run is counted per server, and only its tasks that didn't pass are listed
	listed := run.Tasks
	if len(run.Tasks) > maxListedTasks {
		writeServerCounts(b, run.Tasks)
		listed = slices.DeleteFunc(slices.Clone(run.Tasks), func(t store.TaskDetail) bool {
			return t.State == store.StateDone || t.State == store.StateUnchanged
		})
		if len(listed) > maxListedTasks {
			fmt.Fprintf(b, "(%d more tasks that didn't pass are left out for space)\n", len(listed)-maxListedTasks)
			listed = listed[:maxListedTasks]
		}
	}
	for _, t := range listed {
		fmt.Fprintf(b, "- %s on %s: %s", t.Name, t.Server, stateNames[t.State])
		// name the dependency that failed: a small model can't follow the chain itself
		if t.State == store.StateSkipped && cfg != nil {
			var why []string
			for _, d := range cfg.Tasks[t.Name].DependsOn {
				switch state[[2]string{t.Server, d}] {
				case store.StateFailed:
					why = append(why, d+" failed")
				case store.StateSkipped:
					why = append(why, d+" was skipped")
				}
			}
			if len(why) > 0 {
				fmt.Fprintf(b, " (%s)", strings.Join(why, ", "))
			}
		}
		fmt.Fprintf(b, ", took %s\n", t.Duration.Round(time.Millisecond))
	}
	writeSlowest(b, listed)
	a.writeSteps(ctx, b, run, listed, asked, budget)
}

// writeSlowest lists the tasks by how long they took, slowest first: a small model can't sort.
func writeSlowest(b *strings.Builder, tasks []store.TaskDetail) {
	timed := slices.DeleteFunc(slices.Clone(tasks), func(t store.TaskDetail) bool { return t.Duration <= 0 })
	if len(timed) < 3 {
		return
	}
	slices.SortStableFunc(timed, func(x, y store.TaskDetail) int { return cmp.Compare(y.Duration, x.Duration) })
	servers := map[string]bool{}
	for _, t := range timed {
		servers[t.Server] = true
	}
	parts := make([]string, 0, 10)
	for _, t := range timed[:min(len(timed), 10)] {
		name := t.Name
		if len(servers) > 1 {
			name += " on " + t.Server
		}
		parts = append(parts, name+" "+t.Duration.Round(time.Millisecond).String())
	}
	fmt.Fprintf(b, "Slowest first: %s\n", strings.Join(parts, ", "))
}

// writeSteps writes each task's check, command and verify as the run recorded them, with exit
// codes and the end of stdout and stderr, so answers come from the record, not from guesses.
// Tasks named in asked come first, then failed ones, then the rest; the ones the budget leaves
// out are named.
func (a *app) writeSteps(ctx context.Context, b *strings.Builder, run *store.RunDetail, listed []store.TaskDetail, asked string, budget func() int) {
	rank := func(t store.TaskDetail) int {
		switch {
		case asked != "" && mentions(asked, t.Name):
			return 0
		case t.State == store.StateFailed:
			return 1
		case t.State == store.StateDone:
			return 2
		default:
			return 3
		}
	}
	order := slices.DeleteFunc(slices.Clone(listed), func(t store.TaskDetail) bool {
		return t.State == store.StateSkipped || t.State == store.StatePending
	})
	slices.SortStableFunc(order, func(x, y store.TaskDetail) int { return cmp.Compare(rank(x), rank(y)) })

	var left []string
	header := false
	for _, t := range order {
		named := rank(t) == 0
		if budget() < 1200 && !(named && budget() > 300) {
			left = append(left, t.Name+" on "+t.Server)
			continue
		}
		full, err := a.store.GetTask(ctx, run.ID, t.Server, t.Name)
		if err != nil {
			continue
		}
		if !header {
			b.WriteString("\n## Each task's check, command and verify, as the run recorded them\n(stdout and stderr are the end of what each printed)\n")
			header = true
		}
		cmdLen, outLen := 200, maxOutputChars/4
		if named {
			cmdLen, outLen = 900, min(maxOutputChars*2, max(budget()-1200, 300))
		}
		writeTaskSteps(b, full, cmdLen, outLen)
	}
	if len(left) > 0 {
		fmt.Fprintf(b, "\nNot shown, for space: the commands and output of %s. Ask about one by name to see it.\n", strings.Join(left, ", "))
	}
}

// writeTaskSteps writes one task's record: its check, command, exit code, output and verify.
func writeTaskSteps(b *strings.Builder, t store.TaskDetail, cmdLen, outLen int) {
	fmt.Fprintf(b, "\n### %s on %s: %s, took %s\n", t.Name, t.Server, shortStates[t.State], t.Duration.Round(time.Millisecond))
	switch {
	case t.Check != nil:
		then := "so the command ran"
		if t.Check.ExitCode == 0 {
			then = "so there was nothing to do and the command didn't run"
		}
		fmt.Fprintf(b, "check: `%s` exited %d, %s\n", tail(t.Check.Command, cmdLen), t.Check.ExitCode, then)
		writeStepOutput(b, t.Check, 200)
	case t.State == store.StateUnchanged:
		b.WriteString("check: its copies matched, so the command didn't run\n")
	default:
		b.WriteString("check: none ran\n")
	}
	if t.State == store.StateUnchanged || t.State == store.StateWouldRun {
		return
	}
	fmt.Fprintf(b, "command: `%s`\nexit code: %d\n", tail(t.Command, cmdLen), t.ExitCode)
	// keep the first line's indent: it lines columns up
	out := strings.TrimRight(strings.TrimLeft(t.Stdout, "\n"), " \t\n")
	if strings.TrimSpace(out) == "" {
		b.WriteString("stdout: nothing\n")
	} else {
		fmt.Fprintf(b, "stdout:\n%s\n", tail(out, outLen))
	}
	if strings.TrimSpace(t.Stderr) != "" {
		fmt.Fprintf(b, "stderr:\n%s\n", tail(t.Stderr, outLen))
	}
	if t.Verify != nil {
		fmt.Fprintf(b, "verify: `%s` exited %d\n", tail(t.Verify.Command, cmdLen), t.Verify.ExitCode)
		writeStepOutput(b, t.Verify, 300)
	}
}

// writeStepOutput writes the end of what a check or verify printed, when it printed anything.
func writeStepOutput(b *strings.Builder, s *store.Step, n int) {
	if out := strings.TrimSpace(s.Stderr + "\n" + s.Stdout); out != "" {
		fmt.Fprintf(b, "  its output: %s\n", tail(out, n))
	}
}

// stateOrder is the order writeStateCounts names the states in.
var stateOrder = []int{store.StateDone, store.StateUnchanged, store.StateFailed, store.StateSkipped,
	store.StateWouldRun, store.StateRunning, store.StatePending}

// writeStateCounts writes how many of the tasks ended in each state.
func writeStateCounts(b *strings.Builder, tasks []store.TaskDetail) {
	counts := map[int]int{}
	for _, t := range tasks {
		counts[t.State]++
	}
	var parts []string
	for _, s := range stateOrder {
		if counts[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[s], shortStates[s]))
		}
	}
	if len(parts) == 0 {
		b.WriteString("No tasks ran.\n")
		return
	}
	fmt.Fprintf(b, "%d tasks: %s\n", len(tasks), strings.Join(parts, ", "))
}

// maxListedTasks is how many of a run's tasks the context lists one by one.
const maxListedTasks = 40

var shortStates = map[int]string{
	store.StatePending: "pending", store.StateRunning: "running", store.StateDone: "done", store.StateFailed: "failed",
	store.StateSkipped: "skipped", store.StateUnchanged: "unchanged", store.StateWouldRun: "would run",
}

// writeServerCounts writes how many of each server's tasks ended in each state.
func writeServerCounts(b *strings.Builder, tasks []store.TaskDetail) {
	var servers []string
	counts := map[string]map[int]int{}
	for _, t := range tasks {
		if counts[t.Server] == nil {
			servers = append(servers, t.Server)
			counts[t.Server] = map[int]int{}
		}
		counts[t.Server][t.State]++
	}
	for _, s := range servers {
		var parts []string
		total := 0
		for _, st := range slices.Sorted(maps.Keys(counts[s])) {
			total += counts[s][st]
			parts = append(parts, fmt.Sprintf("%d %s", counts[s][st], shortStates[st]))
		}
		fmt.Fprintf(b, "- %s ran %d tasks: %s\n", s, total, strings.Join(parts, ", "))
	}
	b.WriteString("The tasks that didn't pass:\n")
}

// tail is the end of s, at most n bytes, cut at a line start when it can be.
func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	if i := strings.IndexByte(s, '\n'); i >= 0 && i < n/2 {
		s = s[i+1:]
	}
	return "…" + s
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
