package gorun

// StartNATS does nothing in a browser, which can't reach a NATS server. Leaving the NATS client
// out, and the assistant's Claude client (claude.go), makes the WebAssembly build much smaller.
func StartNATS() {}

func publish([]byte) {}

func publishing() bool { return false }
