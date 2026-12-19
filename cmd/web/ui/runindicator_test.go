package ui

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// The run indicator's words for wider screens keep their leading space, so it reads
// "1 run running · 2/4 tasks" and not "1 runrunning · 2/4tasks".
func TestRunIndicatorSpaces(t *testing.T) {
	var buf bytes.Buffer
	if err := runIndicator().Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"> running</span>", "> tasks</span>"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("run indicator has no %q:\n%s", want, buf.String())
		}
	}
}
