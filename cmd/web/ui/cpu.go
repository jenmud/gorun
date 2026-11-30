package ui

// CPUData is the Assistant page's switch for running the built-in model on the CPU only.
type CPUData struct {
	On      bool // it runs on the CPU
	FromEnv bool // GORUN_LLM_CPU is set, which the page can't change
	CanSave bool // the history database is open, so the switch survives a restart
}
