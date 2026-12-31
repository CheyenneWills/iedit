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

// One directory by two names (a link to it): its names from both are
// watched, and dropping one name keeps the watch for the other's.
func TestWatchTwoNames(t *testing.T) {
    editor.FsStart()
    if !editor.Watcher.On {
        t.Skip("no inotify")
    }
    base := t.TempDir()
    d := base + "/real/"
    os.Mkdir(d, 0o755)
    os.Symlink("real", base+"/link")
    l := base + "/link/"
    t.Cleanup(func() { editor.FsWatchDirs(map[string]map[string]bool{}) })
    editor.FsWatchDirs(map[string]map[string]bool{d: {"a": true}, l: {"b": true}})
    editor.Watcher.Mu.Lock()
    wd := editor.FsOS.Watch[d]
    both := editor.FsOS.Names[wd]["a"] && editor.FsOS.Names[wd]["b"]
    editor.Watcher.Mu.Unlock()
    testkit.Check(t, "one watch, both names", editor.FsOS.Watch[l] == wd && both, true)
    editor.FsWatchDirs(map[string]map[string]bool{d: {"a": true}})
    editor.Watcher.Mu.Lock()
    kept := editor.FsOS.Names[editor.FsOS.Watch[d]]["a"]
    editor.Watcher.Mu.Unlock()
    testkit.Check(t, "the other name's watch kept", kept, true)
}
