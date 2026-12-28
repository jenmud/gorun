//go:build windows || js

package main

// drainTerminalInput does nothing on Windows or in a web page.
func drainTerminalInput() {}
