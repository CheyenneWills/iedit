// Watching for changes made outside the editor: to the files being
// edited, and to their git repositories (a commit, git add).  How the
// system is asked is in watch_linux.go (inotify) and watch_kqueue.go
// (macOS and the BSDs); where there is no way yet (watch_other.go),
// and for changes the system does not tell of (made from another machine
// on NFS or AFS), the files are looked at every DISK_POLL while waiting
// for a key.
//
// The directories of the files in the ring, and each repository's git
// directory, are watched for the names that matter (a file is watched in
// its directory, so that another program saving it by renaming a new copy
// over it is seen too).  A goroutine reads the events and wakes the main
// loop, as a language server's message does; the screen is then brought
// up to date if nothing has been typed on it (else at the next
// attention).  Nothing is decided from the events themselves: the layout
// looks at the git stamp as before (git.go), and diskCheck at each file's
// size and time, so an event missed or one too many does no harm.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "os"
    "path/filepath"
    "strconv"
    "sync"
    "time"
)

// watcher is what the file watcher keeps: the main loop's wake-up when a
// file changes; under mu, whether watching has started and goes on; and
// fsFilePaths's answers, by file name (fsSync runs at every wait for a
// key, and a link seldom changes).
var watcher = struct {
    wake      chan struct{}
    mu        sync.Mutex
    on        bool
    pathCache map[string]fsPaths
}{wake: make(chan struct{}, 1), pathCache: map[string]fsPaths{}}

// fsStopped: the watching has ended (an error reading its events): the
// files are then only polled (diskNews), as where there is no watching.
func fsStopped() {
    watcher.mu.Lock()
    watcher.on = false
    watcher.mu.Unlock()
}

// fsWakeUp wakes the main loop (from the watching goroutine).
func fsWakeUp() {
    select {
    case watcher.wake <- struct{}{}:
    default:
    }
}

// fsSync watches what the ring needs now, and stops watching what it does
// not (before each wait for a key).
func fsSync() {
    watcher.mu.Lock()
    on := watcher.on
    watcher.mu.Unlock()
    if !on {
        return
    }
    want := map[string]map[string]bool{}
    add := func(dir, name string) {
        if want[dir] == nil {
            want[dir] = map[string]bool{}
        }
        want[dir][name] = true
    }
    addPath := func(p string) {
        d := dirPart(p)
        if d == "" {
            d = "./"
        }
        add(d, basePart(p))
    }
    kept := map[string]fsPaths{}
    for _, v := range ring {
        if v.fd.memory {
            continue
        }
        for _, p := range fsFilePaths(v.fname) {
            addPath(p)
        }
        kept[v.fname] = watcher.pathCache[v.fname]
        if g := v.fd.git; g != nil && g.hasDir {
            add(g.gitdir+"/", "index")
            add(g.gitdir+"/", "HEAD")
            add(g.gitdir+"/logs/", "HEAD")
        }
    }
    watcher.pathCache = kept // (the files no longer in the ring forgotten)
    fsWatchDirs(want)
}

// fsPaths is a file's paths to watch, and when they were worked out.
type fsPaths struct {
    at    time.Time
    paths []string
}

// fsFilePaths is where file name is to be watched: the file through
// its directory's links, and what it is a link to (worked out again
// after FS_PATHS_FOR).
func fsFilePaths(name string) []string {
    if c, ok := watcher.pathCache[name]; ok && time.Since(c.at) < FS_PATHS_FOR {
        return c.paths
    }
    abs := name
    if !filepath.IsAbs(abs) {
        if wd, err := os.Getwd(); err == nil {
            abs = filepath.Join(wd, abs)
        }
    }
    linkPath := filepath.Join(pathResolve(filepath.Dir(abs)), filepath.Base(abs))
    paths := []string{linkPath}
    if target, err := linkTarget(linkPath); err == nil {
        paths = append(paths, pathResolve(target))
    }
    watcher.pathCache[name] = fsPaths{time.Now(), paths}
    return paths
}

// FS_PATHS_FOR is how long fsFilePaths's answer is kept.
const FS_PATHS_FOR = 2 * time.Second

// diskNews: has a file in the ring changed on disk in a way diskCheck has
// not yet said?  (Asked every DISK_POLL while waiting for a key: a change
// the watching does not see -- made from another machine on NFS or AFS,
// or where there is no watching -- is still said without a key.)
func diskNews() bool {
    for _, v := range ring {
        if diskStamp(v) != "" {
            return true
        }
    }
    return false
}

// DISK_POLL is how often the files are looked at while waiting for a key.
const DISK_POLL = 2 * time.Second

// diskStamp is file v's size and time on disk ("gone" if it is not
// there) when that is a change diskCheck has not said, else "".
func diskStamp(v *View) string {
    fd := v.fd
    if fd.memory || !fd.diskKnown || !fd.timecheck {
        return ""
    }
    st, ok := fileStat(v.fname)
    if ok && st.mtimeNs == fd.diskMtime && st.size == fd.diskSize {
        fd.diskNoted = ""
        return ""
    }
    stamp := "gone"
    if ok {
        stamp = strconv.FormatInt(st.mtimeNs, 10) + "." + itoa(int(st.size))
    }
    if stamp == fd.diskNoted {
        return ""
    }
    return stamp
}

// diskCheck: say so, once, when a file in the ring has been changed on
// disk by something else since it was read or saved (with TIMECHECK ON,
// as SAVE then will not overwrite it without being told twice).
func diskCheck() {
    for _, v := range ring {
        stamp := diskStamp(v)
        if stamp == "" {
            continue
        }
        v.fd.diskNoted = stamp
        if stamp == "gone" {
            msgUTF8(v, "'"+v.fname+"' has been deleted or renamed on disk")
        } else {
            msgUTF8(v, "'"+v.fname+"' has changed on disk: RELOAD reads it again")
        }
    }
}
