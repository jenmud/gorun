package ui

import "time"

// Formats for a <time> the time zone script rewrites. Each has a server side layout, shown in
// the server's zone until the script runs, and the same layout in the zone picked in the header.
const (
	timeShort    = "short"    // Mon 2 Jan 15:04
	timeDateTime = "datetime" // 2006-01-02 15:04
	timeSeconds  = "seconds"  // 2006-01-02 15:04:05
	timeZoned    = "zone"     // 2006-01-02 15:04 MST
)

var timeLayouts = map[string]string{
	timeShort:    "Mon 2 Jan 15:04",
	timeDateTime: "2006-01-02 15:04",
	timeSeconds:  "2006-01-02 15:04:05",
	timeZoned:    "2006-01-02 15:04 MST",
}

// timeUTC is an instant as the RFC 3339 UTC text the script reads.
func timeUTC(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// timeFallback is an instant in the server's zone, shown before the script runs or without it.
func timeFallback(t time.Time, format string) string {
	layout, ok := timeLayouts[format]
	if !ok {
		layout = timeLayouts[timeDateTime]
	}
	return t.Local().Format(layout)
}
