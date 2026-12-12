package ui

import "github.com/a-h/templ"

// TaskInspector is one saved task's full detail, patched in when the task is opened.
func TaskInspector(t TaskView) templ.Component {
	return taskInspector(t)
}
