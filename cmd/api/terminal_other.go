//go:build !linux && !darwin

package main

// termios is a placeholder; terminal handling is implemented only for Linux
// and Darwin. Elsewhere every probe fails, so bootstrap-admin fails closed.
type termios struct{}

func probeTerminal(int) (*termios, error) { return nil, errTerminalProbe }

func disableEcho(int, *termios) error { return errTerminalProbe }

func restoreTerminal(int, *termios) error { return errTerminalProbe }
