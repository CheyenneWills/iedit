//go:build linux

package main

import (
    "os"
    "testing"
    "time"
)

// A watched directory removed and made again is watched again (the
// kernel let its watch go: IN_IGNORED).
func TestWatchRecreatedDir(t *testing.T) {
    fsStart()
    if !watcher.on {
        t.Skip("no inotify")
    }
    d := t.TempDir() + "/sub/"
    want := map[string]map[string]bool{d: {"f": true}}
    drain := func() {
        for {
            select {
            case <-watcher.wake:
            case <-time.After(200 * time.Millisecond):
                return
            }
        }
    }
    woke := func() bool {
        select {
        case <-watcher.wake:
            return true
        case <-time.After(2 * time.Second):
            return false
        }
    }
    t.Cleanup(func() { fsWatchDirs(map[string]map[string]bool{}) })
    os.Mkdir(d, 0o755)
    fsWatchDirs(want)
    drain()
    os.RemoveAll(d)
    check(t, "the directory's removal is seen", woke(), true)
    drain()
    fsWatchDirs(want) // (as fsSync does after the wake: not there now)
    os.Mkdir(d, 0o755)
    fsWatchDirs(want) // (and at the next: there again)
    drain()
    os.WriteFile(d+"f", []byte("x\n"), 0o644)
    check(t, "a file in the directory made again is seen", woke(), true)
}
