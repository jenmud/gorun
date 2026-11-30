package websrv

import (
	"encoding/json"
	"net/http"
)

// activeRuns is what the header's run indicator shows: the runs going, and their tasks.
type activeRuns struct {
	Runs  int `json:"runs"`
	Done  int `json:"done"`
	Total int `json:"total"`
}

// activeRunsHandler reports the runs that haven't finished, for the indicator every page shows.
func (a *app) activeRunsHandler(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	runs, done, total := a.dash.Active()
	a.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(activeRuns{Runs: runs, Done: done, Total: total})
}
