//go:build darwin

package main

import "golang.org/x/sys/unix"

// termiosGet is the ioctl that reads the terminal attributes.
const termiosGet = unix.TIOCGETA
