//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

// Where the system gives no way to watch yet (watch.go), nothing is
// watched: a file changed on disk is seen by looking at it every
// DISK_POLL (events.go), a commit at the next key.  (Linux has
// watch_linux.go, macOS and the BSDs watch_kqueue.go.)
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

func FsStart() {}

func FsWatchDirs(want map[string]map[string]bool) {}
