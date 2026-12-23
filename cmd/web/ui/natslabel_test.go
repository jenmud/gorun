package ui

import "testing"

func TestNATSModeLabelNamesTheCommand(t *testing.T) {
	if got, want := natsModeLabel("embedded"), "embedded, started by gorun web"; got != want {
		t.Errorf("natsModeLabel(embedded) = %q, want %q", got, want)
	}
}
