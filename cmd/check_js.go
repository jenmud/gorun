package main

import (
	"encoding/json"
	"os"
	"strings"
	"syscall/js"

	"github.com/jenmud/gorun"
)

// pageCheck is what a page's editor shows about a Gorunfile: Error when it can't be loaded, or
// what it holds and what gorun's lint found.
type pageCheck struct {
	Error    string        `json:"error,omitempty"`
	Servers  int           `json:"servers"`
	Tasks    int           `json:"tasks"` // task runs, over every server
	Findings []pageFinding `json:"findings"`
}

type pageFinding struct {
	Severity gorun.Severity `json:"severity"`
	Kind     string         `json:"kind"`
	Name     string         `json:"name"`
	Message  string         `json:"message"`
}

// Started as `gorun page-check`, gorun runs nothing and stays, to check the page's Gorunfile each
// time it changes: gorunCheck(path, done) calls done with a pageCheck as JSON. The page is told
// that it is there by a call to gorunCheckReady. A page starts this in a worker, beside the gorun
// that a visitor uses.
func init() {
	if len(os.Args) != 2 || os.Args[1] != "page-check" {
		return
	}
	js.Global().Set("gorunCheck", js.FuncOf(func(_ js.Value, args []js.Value) any {
		path, done := args[0].String(), args[1]
		go func() { // reading a file waits for the page, which waits for this function
			b, _ := json.Marshal(checkForPage(path)) // text and numbers always marshal
			done.Invoke(string(b))
		}()
		return nil
	}))
	js.Global().Call("gorunCheckReady")
	select {}
}

func checkForPage(path string) pageCheck {
	var cfg gorun.Config
	if err := cfg.LoadFile(path); err != nil {
		return pageCheck{Error: strings.TrimPrefix(err.Error(), "error with loading config: ")}
	}
	c := pageCheck{Servers: len(cfg.Servers), Findings: []pageFinding{}}
	for _, s := range cfg.Servers {
		resolved, err := cfg.ServerPipeline(s)
		if err != nil {
			return pageCheck{Error: err.Error()}
		}
		c.Tasks += len(resolved.Tasks)
	}
	for _, f := range cfg.Lint() {
		c.Findings = append(c.Findings, pageFinding{f.Severity, f.Kind, f.Name, shortFinding(f)})
	}
	return c
}
