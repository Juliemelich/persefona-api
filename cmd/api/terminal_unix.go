//go:build linux || darwin

package main

import (
	"errors"

	"golang.org/x/sys/unix"
)

type termios = unix.Termios

// probeTerminal returns the current terminal mode of fd. errNotTerminal means
// fd is redirected (pipe, file, /dev/null): the kernel reports ENOTTY, or
// ENODEV for Darwin character devices without terminal support. Any other
// error is a probe failure and callers must fail closed.
func probeTerminal(fd int) (*termios, error) {
	saved, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if errors.Is(err, unix.ENOTTY) || errors.Is(err, unix.ENODEV) {
		return nil, errNotTerminal
	}
	if err != nil {
		return nil, errTerminalProbe
	}
	return saved, nil
}

// disableEcho switches fd to canonical, echo-off input based on saved and
// verifies that echo is really off before any secret is read.
func disableEcho(fd int, saved *termios) error {
	mode := *saved
	mode.Lflag &^= unix.ECHO | unix.ECHOE | unix.ECHOK | unix.ECHONL
	mode.Lflag |= unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &mode); err != nil {
		return errTerminalProbe
	}
	current, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil || current.Lflag&unix.ECHO != 0 {
		return errTerminalProbe
	}
	return nil
}

// restoreTerminal reapplies the exact saved mode and discards unread input,
// so leftover secret bytes never reach the shell.
func restoreTerminal(fd int, saved *termios) error {
	return unix.IoctlSetTermios(fd, ioctlSetTermiosFlush, saved)
}
