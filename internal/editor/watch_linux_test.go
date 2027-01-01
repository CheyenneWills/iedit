//go:build linux

package editor_test

import (
    "os"
    "testing"
    "time"

    "iedit/internal/editor"
    "iedit/internal/testkit"
)

// A watched directory removed and made again is watched again (the
// kernel let its watch go: IN_IGNORED).
func TestWatchRecreatedDir(t *testing.T) {
    editor.FsStart()
    if !editor.Watcher.On {
        t.Skip("no inotify")
    }
    d := t.TempDir() + "/sub/"
    want := map[string]map[string]bool{d: {"f": true}}
    drain := func() {
        for {
            select {
            case <-editor.Watcher.Wake:
            case <-time.After(200 * time.Millisecond):
                return
            }
        }
    }
    woke := func() bool {
        select {
        case <-editor.Watcher.Wake:
            return true
        case <-time.After(2 * time.Second):
            return false
        }
    }
    t.Cleanup(func() { editor.FsWatchDirs(map[string]map[string]bool{}) })
    os.Mkdir(d, 0o755)
    editor.FsWatchDirs(want)
    drain()
    os.RemoveAll(d)
    testkit.Check(t, "the directory's removal is seen", woke(), true)
    drain()
    editor.FsWatchDirs(want) // (as fsSync does after the wake: not there now)
    os.Mkdir(d, 0o755)
    editor.FsWatchDirs(want) // (and at the next: there again)
    drain()
    os.WriteFile(d+"f", []byte("x\n"), 0o644)
    testkit.Check(t, "a file in the directory made again is seen", woke(), true)
}
