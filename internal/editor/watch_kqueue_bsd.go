//go:build freebsd || netbsd || openbsd || dragonfly

// How kqueue's files are opened on the BSDs (watch_kqueue.go): read only.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

import "golang.org/x/sys/unix"

const kqOpenFlags = unix.O_RDONLY
