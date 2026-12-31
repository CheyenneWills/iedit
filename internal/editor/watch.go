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

package editor

import (
    "os"
    "path/filepath"
    "strconv"
    "sync"
    "time"

    "iedit/internal/utils"
)

// Watcher is what the file watcher keeps: the main loop's wake-up when a
// file changes; under mu, whether watching has started and goes on; and
// fsFilePaths's answers, by file name (fsSync runs at every wait for a
// key, and a link seldom changes).
var Watcher = struct {
    Wake      chan struct{}
    Mu        sync.Mutex
    On        bool
    PathCache map[string]FsPaths
}{Wake: make(chan struct{}, 1), PathCache: map[string]FsPaths{}}

// fsStopped: the watching has ended (an error reading its events): the
// files are then only polled (diskNews), as where there is no watching.
func fsStopped() {
    Watcher.Mu.Lock()
    Watcher.On = false
    Watcher.Mu.Unlock()
}

// FsWakeUp wakes the main loop (from the watching goroutine).
func FsWakeUp() {
    select {
    case Watcher.Wake <- struct{}{}:
    default:
    }
}

// FsSync watches what the ring needs now, and stops watching what it does
// not (before each wait for a key).
func FsSync() {
    Watcher.Mu.Lock()
    on := Watcher.On
    Watcher.Mu.Unlock()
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
        d := DirPart(p)
        if d == "" {
            d = "./"
        }
        add(d, BasePart(p))
    }
    kept := map[string]FsPaths{}
    for _, v := range Ring {
        if v.Fd.Memory {
            continue
        }
        for _, p := range FsFilePaths(v.Fname) {
            addPath(p)
        }
        kept[v.Fname] = Watcher.PathCache[v.Fname]
        if g := v.Fd.Git; g != nil && g.HasDir {
            add(g.Gitdir+"/", "index")
            add(g.Gitdir+"/", "HEAD")
            add(g.Gitdir+"/logs/", "HEAD")
        }
    }
    Watcher.PathCache = kept // (the files no longer in the ring forgotten)
    FsWatchDirs(want)
}

// FsPaths is a file's paths to watch, and when they were worked out.
type FsPaths struct {
    at    time.Time
    paths []string
}

// FsFilePaths is where file name is to be watched: the file through
// its directory's links, and what it is a link to (worked out again
// after FS_PATHS_FOR).
func FsFilePaths(name string) []string {
    if c, ok := Watcher.PathCache[name]; ok && time.Since(c.at) < FS_PATHS_FOR {
        return c.paths
    }
    abs := name
    if !filepath.IsAbs(abs) {
        if wd, err := os.Getwd(); err == nil {
            abs = filepath.Join(wd, abs)
        }
    }
    linkPath := filepath.Join(PathResolve(filepath.Dir(abs)), filepath.Base(abs))
    paths := []string{linkPath}
    if target, err := linkTarget(linkPath); err == nil {
        paths = append(paths, PathResolve(target))
    }
    Watcher.PathCache[name] = FsPaths{time.Now(), paths}
    return paths
}

// FS_PATHS_FOR is how long fsFilePaths's answer is kept.
const FS_PATHS_FOR = 2 * time.Second

// DiskNews: has a file in the ring changed on disk in a way diskCheck has
// not yet said?  (Asked every DISK_POLL while waiting for a key: a change
// the watching does not see -- made from another machine on NFS or AFS,
// or where there is no watching -- is still said without a key.)
func DiskNews() bool {
    for _, v := range Ring {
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
    fd := v.Fd
    if fd.Memory || !fd.diskKnown || !fd.Timecheck {
        return ""
    }
    st, ok := ReadFileStat(v.Fname)
    if ok && st.MtimeNs == fd.diskMtime && st.Size == fd.diskSize {
        fd.DiskNoted = ""
        return ""
    }
    stamp := "gone"
    if ok {
        stamp = strconv.FormatInt(st.MtimeNs, 10) + "." + utils.Itoa(int(st.Size))
    }
    if stamp == fd.DiskNoted {
        return ""
    }
    return stamp
}

// DiskCheck: say so, once, when a file in the ring has been changed on
// disk by something else since it was read or saved (with TIMECHECK ON,
// as SAVE then will not overwrite it without being told twice).
func DiskCheck() {
    for _, v := range Ring {
        stamp := diskStamp(v)
        if stamp == "" {
            continue
        }
        v.Fd.DiskNoted = stamp
        if stamp == "gone" {
            MsgUTF8(v, "'"+v.Fname+"' has been deleted or renamed on disk")
        } else {
            MsgUTF8(v, "'"+v.Fname+"' has changed on disk: RELOAD reads it again")
        }
    }
}
