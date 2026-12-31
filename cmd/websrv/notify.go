package websrv

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/envvars"
	"github.com/jenmud/gorun/internal/store"
)

// Outbound webhooks: gorun posts a run summary to each webhook's URL when a run starts, fails,
// finishes or changes something, as generic JSON or in Slack's, Discord's or Microsoft Teams' shape. A
// webhook's secret signs the body with HMAC-SHA256, as GitHub signs its own webhooks.

// The events a webhook can ask for. A finished run sends one post, named for the most specific
// event that fits it: failed, then changed, then finished.
const (
	notifyStarted  = "started"
	notifyFinished = "finished" // every run that ends
	notifyFailed   = "failed"   // runs that failed
	notifyChanged  = "changed"  // runs where a task changed something
	// notifyOutdated is a regular check that found a server needing a change. It goes to every
	// webhook, as turning on a bundle's watch is what asks for it.
	notifyOutdated = "outdated"
)

// notifyEvents are the events, in the order the page lists them.
var notifyEvents = []string{notifyStarted, notifyFinished, notifyFailed, notifyChanged}

// notifyFormats are the payload shapes a webhook can have.
var notifyFormats = []string{"json", "slack", "discord", "teams"}

const (
	maxFailuresSent = 10
	notifyAttempts  = 3
)

// notifyBackoff is the wait before each retry; a test shortens it.
var notifyBackoff = 2 * time.Second

// notifyClient posts to webhooks. A URL that doesn't answer in time counts as a failed delivery.
var notifyClient = &http.Client{Timeout: 10 * time.Second}

// notifier remembers each running run's start and failures until it finishes, for its summary.
type notifier struct {
	mu   sync.Mutex
	runs map[string]*runNote
	wg   sync.WaitGroup // deliveries in flight, so tests can wait for them
}

type runNote struct {
	start    store.Event
	failures []hookFailure
}

// hookFailure is one task or server that failed.
type hookFailure struct {
	Server string `json:"server"`
	Task   string `json:"task,omitempty"`
	Error  string `json:"error,omitempty"`
}

// hookRun is the run summary every payload carries.
type hookRun struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	URL        string            `json:"url,omitempty"`
	Gorunfile  string            `json:"gorunfile,omitempty"`
	Schedule   string            `json:"schedule,omitempty"`
	Trigger    string            `json:"trigger,omitempty"`
	StartedBy  string            `json:"started_by,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
	Servers    []string          `json:"servers"`
	CheckOnly  bool              `json:"check_only,omitempty"`
	Finished   bool              `json:"finished"`
	Success    bool              `json:"success"`
	Total      int               `json:"total_tasks"`
	Changed    int               `json:"changed"`
	Unchanged  int               `json:"unchanged"`
	Failed     int               `json:"failed"`
	Skipped    int               `json:"skipped"`
	WouldRun   int               `json:"would_run,omitempty"`
	Duration   float64           `json:"duration_seconds"`
	StartedAt  string            `json:"started_at,omitempty"`
	FinishedAt string            `json:"finished_at,omitempty"`
	Failures   []hookFailure     `json:"failures,omitempty"`
	Outdated   []ui.Outdated     `json:"outdated,omitempty"`
	note       string            // what else a regular check's message says
}

// hookPayload is the generic JSON body.
type hookPayload struct {
	Event  string  `json:"event"`
	Text   string  `json:"text"`
	SentAt string  `json:"sent_at"`
	Run    hookRun `json:"run"`
}

// notify notes what a run event says about its run, and posts to the webhooks when it starts
// or finishes. It never blocks the event: the posts go out in the background. A regular check of the
// watched bundles posts only through watchFinished.
func (a *app) notify(ev store.Event) {
	n := &a.notifier
	n.mu.Lock()
	if n.runs == nil {
		n.runs = map[string]*runNote{}
	}
	note := n.runs[ev.GorunUUID]
	switch ev.Type {
	case "process_started":
		n.runs[ev.GorunUUID] = &runNote{start: ev}
		n.mu.Unlock()
		if isWatchRun(ev.Origin) {
			return
		}
		a.deliverAll(notifyStarted, []string{notifyStarted}, summarize(ev, store.Event{}, nil))
		return
	case "task":
		if note != nil && ev.State == int(gorun.TaskFailed) {
			note.failures = append(note.failures, hookFailure{Server: ev.Server, Task: ev.Task, Error: errLine(ev.Error, ev.Stderr)})
		}
	case "server_error":
		if note != nil && ev.Error != "" {
			note.failures = append(note.failures, hookFailure{Server: ev.Server, Error: errLine(ev.Error)})
		}
	case "process_finished":
		delete(n.runs, ev.GorunUUID)
		n.mu.Unlock()
		var start store.Event
		var failures []hookFailure
		if note != nil {
			start, failures = note.start, note.failures
		} else {
			start = a.startFromHistory(ev.GorunUUID)
		}
		if isWatchRun(start.Origin) {
			return
		}
		run := summarize(start, ev, failures)
		event, matches := finishedEvents(run)
		a.deliverAll(event, matches, run)
		return
	}
	n.mu.Unlock()
}

// startFromHistory rebuilds a run's start from the history, for a run that began before this
// gorun web did.
func (a *app) startFromHistory(id string) store.Event {
	ev := store.Event{GorunUUID: id}
	if a.store == nil {
		return ev
	}
	d, err := a.store.GetRun(context.Background(), id)
	if err != nil || d == nil {
		return ev
	}
	ev.Title, ev.Servers, ev.Schedule, ev.CheckOnly, ev.Origin = d.Title, d.Servers, d.Schedule, d.CheckOnly, d.Origin
	ev.StartedAt = d.StartedAt.UTC().Format(time.RFC3339Nano)
	return ev
}

// finishedEvents is the event a finished run's post is named for, and every event that matches it.
func finishedEvents(run hookRun) (string, []string) {
	matches := []string{notifyFinished}
	event := notifyFinished
	if run.Changed > 0 {
		matches, event = append(matches, notifyChanged), notifyChanged
	}
	if !run.Success {
		matches, event = append(matches, notifyFailed), notifyFailed
	}
	return event, matches
}

// summarize is a run's summary from its start event and, once it finished, its finish event.
func summarize(start, fin store.Event, failures []hookFailure) hookRun {
	run := hookRun{
		ID: start.GorunUUID, Title: start.Title, Servers: start.Servers, Schedule: start.Schedule,
		CheckOnly: start.CheckOnly, StartedAt: start.StartedAt,
	}
	if run.ID == "" {
		run.ID = fin.GorunUUID
	}
	if o := start.Origin; o != nil {
		run.Gorunfile, run.Trigger, run.Labels = o.Gorunfile, o.Trigger, o.Labels
		if name, ok := gorun.StoredName(o.Gorunfile); ok {
			run.Gorunfile = name
		}
		run.StartedBy = cmp.Or(o.WebUser, o.CIUser, o.Where())
	}
	if run.Schedule != "" {
		run.Trigger = "schedule"
	}
	if run.Title == "" {
		run.Title = "gorun run"
		if run.Gorunfile != "" {
			run.Title = path.Base(run.Gorunfile)
		}
	}
	if run.Servers == nil {
		run.Servers = []string{}
	}
	if fin.Type != "process_finished" {
		return run
	}
	run.Finished, run.Success = true, fin.Success
	run.Total, run.Unchanged, run.Failed, run.Skipped, run.WouldRun = fin.TotalTasks, fin.Unchanged, fin.Failed, fin.Skipped, fin.WouldRun
	if !run.CheckOnly {
		run.Changed = max(0, fin.TotalTasks-fin.Unchanged-fin.Failed-fin.Skipped)
	}
	run.Duration = time.Duration(fin.Duration).Seconds()
	run.FinishedAt = fin.FinishedAt
	if len(failures) > maxFailuresSent {
		failures = failures[:maxFailuresSent]
	}
	run.Failures = failures
	return run
}

// deliverAll posts the run to every webhook that asked for one of matches, in the background.
func (a *app) deliverAll(event string, matches []string, run hookRun) {
	if a.store == nil {
		return
	}
	a.notifier.wg.Add(1)
	go func() {
		defer a.notifier.wg.Done()
		ctx := context.Background()
		hooks, err := a.store.Webhooks(ctx)
		if err != nil {
			slog.ErrorContext(ctx, "webhooks: read them", "error", err)
			return
		}
		for _, h := range hooks {
			if event != notifyOutdated && !slices.ContainsFunc(h.Events, func(e string) bool { return slices.Contains(matches, e) }) {
				continue
			}
			a.notifier.wg.Add(1)
			go func() {
				defer a.notifier.wg.Done()
				a.deliver(ctx, h, event, run, notifyAttempts)
			}()
		}
	}()
}

// deliver posts one event to one webhook, trying again after a network error or a 5xx or 429
// answer, and notes how it went. It returns the last status and error.
func (a *app) deliver(ctx context.Context, h store.Webhook, event string, run hookRun, attempts int) (int, error) {
	if h.Unreadable != nil {
		slog.ErrorContext(ctx, "webhook not sent", "webhook", h.Name, "error", h.Unreadable)
		if err := a.store.SetWebhookResult(context.Background(), h.ID, time.Now(), 0, h.Unreadable.Error()); err != nil {
			slog.ErrorContext(ctx, "webhooks: note the delivery", "error", err)
		}
		return 0, h.Unreadable
	}
	if base := cmp.Or(strings.TrimRight(envvars.Get("GORUN_PUBLIC_URL"), "/"), h.BaseURL); base != "" && run.ID != "" {
		run.URL = base + "/history/" + run.ID
	}
	body, err := hookBody(h.Format, event, run)
	if err != nil {
		return 0, err
	}
	var status int
	for i := range attempts {
		if i > 0 {
			select {
			case <-ctx.Done():
				return status, ctx.Err()
			case <-time.After(notifyBackoff * time.Duration(i)):
			}
		}
		status, err = post1(ctx, h, event, body)
		if err == nil && status < 300 {
			break
		}
		if err == nil {
			err = fmt.Errorf("answered %d", status)
			if status < 500 && status != http.StatusTooManyRequests {
				break // the URL or the payload is wrong: sending it again won't help
			}
		}
	}
	errText := ""
	if err != nil {
		errText = err.Error()
		slog.WarnContext(ctx, "webhook delivery failed", "webhook", h.Name, "event", event, "run", run.ID, "status", status, "error", err)
	}
	if serr := a.store.SetWebhookResult(context.Background(), h.ID, time.Now(), status, errText); serr != nil {
		slog.ErrorContext(ctx, "webhooks: note the delivery", "error", serr)
	}
	return status, err
}

// withoutURL is err without the URL Go's HTTP client puts in front: a Slack, Discord or Teams URL
// is a secret, and the error is logged, saved and shown.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// post1 sends one signed request, and returns the answer's status.
func post1(ctx context.Context, h store.Webhook, event string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return 0, withoutURL(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "gorun/"+cmp.Or(Version, "dev"))
	req.Header.Set("X-Gorun-Event", event)
	if h.Secret != "" {
		req.Header.Set("X-Gorun-Signature-256", signBody(h.Secret, body))
	}
	resp, err := notifyClient.Do(req)
	if err != nil {
		return 0, withoutURL(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

// signBody is the X-Gorun-Signature-256 header for body: sha256= and the hex HMAC-SHA256 of the
// body with the webhook's secret.
func signBody(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// hookBody is the payload for one event, in the webhook's format.
func hookBody(format, event string, run hookRun) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // Slack's <url|text> links read better unescaped
	if err := enc.Encode(hookValue(format, event, run)); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}

// hookValue is the payload for one event, before it is encoded.
func hookValue(format, event string, run hookRun) any {
	text := summaryText(event, run)
	switch format {
	case "slack":
		msg := text
		if run.URL != "" {
			msg += " <" + run.URL + "|View run>"
		}
		return map[string]any{"text": msg}
	case "discord":
		embed := map[string]any{"title": run.Title, "description": text, "color": eventColor(event)}
		if run.URL != "" {
			embed["url"] = run.URL
		}
		return map[string]any{"content": text, "embeds": []any{embed}}
	case "teams":
		return teamsMessage(event, text, run)
	}
	return hookPayload{Event: event, Text: text, SentAt: time.Now().UTC().Format(time.RFC3339), Run: run}
}

// teamsMessage is the Adaptive Card a Teams workflow posts. Its text is in text runs, as a text
// block reads Markdown and would drop the underscores and stars of a task's name.
func teamsMessage(event, text string, run hookRun) any {
	line := func(run map[string]any) any {
		run["type"] = "TextRun"
		return map[string]any{"type": "RichTextBlock", "inlines": []any{run}}
	}
	card := map[string]any{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
		"type":    "AdaptiveCard",
		"version": "1.2",
		"msteams": map[string]any{"width": "Full"},
		"body": []any{
			line(map[string]any{"text": run.Title, "weight": "Bolder", "size": "Medium", "color": teamsColor(event)}),
			line(map[string]any{"text": text}),
		},
	}
	if run.URL != "" {
		card["actions"] = []any{map[string]any{"type": "Action.OpenUrl", "title": "View run", "url": run.URL}}
	}
	return map[string]any{"type": "message", "attachments": []any{
		map[string]any{"contentType": "application/vnd.microsoft.card.adaptive", "contentUrl": nil, "content": card},
	}}
}

// teamsColor is the colour of a Teams card's title: cards take names, not eventColor's numbers.
func teamsColor(event string) string {
	switch event {
	case notifyFailed:
		return "Attention"
	case notifyChanged, notifyOutdated:
		return "Warning"
	case notifyStarted:
		return "Accent"
	}
	return "Good"
}

// retiredTeamsHost says whether host served Teams' old incoming webhooks, the Office 365
// connectors Microsoft turned off in May 2026.
func retiredTeamsHost(host string) bool {
	host = strings.ToLower(host)
	return host == "outlook.office.com" || host == "webhook.office.com" || strings.HasSuffix(host, ".webhook.office.com")
}

// eventColor is the colour of a Discord embed for an event.
func eventColor(event string) int {
	switch event {
	case notifyFailed:
		return 0xdc2626
	case notifyChanged, notifyOutdated:
		return 0xd97706
	case notifyStarted:
		return 0x7c3aed
	}
	return 0x16a34a
}

// summaryText is one line that says what happened.
func summaryText(event string, run hookRun) string {
	on := plural(len(run.Servers), "server")
	who := ""
	if run.StartedBy != "" {
		who = " by " + run.StartedBy
	}
	if run.Trigger != "" {
		who += " (" + run.Trigger + ")"
	}
	switch event {
	case notifyStarted:
		return fmt.Sprintf("gorun: %q started on %s%s", run.Title, on, who)
	case notifyOutdated:
		return outdatedText(run)
	case "test":
		return "gorun: a test from the Webhooks page"
	}
	took := (time.Duration(run.Duration * float64(time.Second))).Round(time.Second)
	counts := fmt.Sprintf("%d changed, %d unchanged, %d failed, %d skipped of %s", run.Changed, run.Unchanged, run.Failed, run.Skipped, plural(run.Total, "task"))
	if run.CheckOnly {
		counts = fmt.Sprintf("check only: %d would run, %d unchanged of %s", run.WouldRun, run.Unchanged, plural(run.Total, "task"))
	}
	verb := "finished"
	if !run.Success {
		verb = "FAILED"
	}
	line := fmt.Sprintf("gorun: %q %s on %s in %s: %s", run.Title, verb, on, took, counts)
	if len(run.Failures) > 0 {
		var bits []string
		for _, f := range run.Failures {
			bits = append(bits, strings.Trim(f.Server+" "+f.Task, " "))
		}
		line += " (" + strings.Join(bits, ", ") + ")"
	}
	return line
}

// errLine is the first line of the first non-empty text, cut to 200 bytes.
func errLine(texts ...string) string {
	for _, t := range texts {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		t, _, _ = strings.Cut(t, "\n")
		if len(t) > 200 {
			t = t[:200]
		}
		return t
	}
	return ""
}
