//go:build darwin

// How kqueue's files are opened on macOS (watch_kqueue.go): for events
// only, so that one watched does not keep its volume from being unmounted.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

import "golang.org/x/sys/unix"

const kqOpenFlags = unix.O_EVTONLY
