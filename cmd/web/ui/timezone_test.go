package ui

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A time is sent as UTC for the page's time zone script, with the server's text until it runs.
func TestWhenRendersUTCForTheZoneScript(t *testing.T) {
	at := time.Date(2026, 12, 13, 22, 35, 59, 0, time.FixedZone("AEDT", 11*3600))
	var b strings.Builder
	if err := when(at, timeSeconds).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{`data-utc="2026-12-13T11:35:59Z"`, `data-fmt="seconds"`, at.Local().Format("2006-01-02 15:04:05")} {
		if !strings.Contains(got, want) {
			t.Errorf("when = %s, want %q in it", got, want)
		}
	}
	b.Reset()
	if err := when(time.Time{}, timeShort).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "<time") || !strings.Contains(b.String(), "—") {
		t.Errorf("a zero time = %s, want a dash", b.String())
	}
}

// The stopped note keeps its words around the times.
func TestStoppedNoteText(t *testing.T) {
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	var b strings.Builder
	r := RunRow{MarkedStoppedBy: "jen", MarkedStoppedAt: at, StartedAt: at.Add(-time.Hour)}
	if err := stoppedNote(r).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Marked stopped by jen on <span><time", "because it stopped reporting without finishing. It last reported on <span><time", "never finished."} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("stoppedNote = %s, want %q in it", b.String(), want)
		}
	}
}
