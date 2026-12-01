//go:build darwin || freebsd || netbsd || openbsd || dragonfly

// Watching with kqueue, on macOS and the BSDs (watch.go).
//
// kqueue watches files that are open, not names: each directory watched
// is opened (a name in it made, removed or renamed is a write to it), and
// so is each file wanted in it (written, its attributes changed, removed
// or renamed).  It does not say which name in a directory changed, so any
// change there wakes the main loop, which looks for itself (watch.go).  A
// file replaced by another (saved by renaming a new copy over it) is
// opened again at the next fsWatchDirs, which comes before each wait for
// a key.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "golang.org/x/sys/unix"
)

const (
    kqDirNotes  = unix.NOTE_WRITE | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_REVOKE
    kqFileNotes = unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_DELETE |
        unix.NOTE_RENAME | unix.NOTE_REVOKE
)

// kqOpen is a file kqueue watches: its descriptor, and what it was when
// opened (to see that the name is still that file).
type kqOpen struct {
    fd       int
    dev, ino uint64
}

// fsOS is what kqueue's watcher keeps: its descriptor, the files open
// for it (by path; a directory's ends in /), and whether it has started.
var fsOS = struct {
    fd      int
    files   map[string]*kqOpen
    started bool
}{fd: -1, files: map[string]*kqOpen{}}

// fsStart starts watching (if the system can).
func fsStart() {
    if fsOS.started {
        return
    }
    fsOS.started = true
    fd, err := unix.Kqueue()
    if err != nil {
        return
    }
    unix.CloseOnExec(fd)
    fsOS.fd = fd
    watcher.mu.Lock()
    watcher.on = true
    watcher.mu.Unlock()
    go fsReader()
}

// fsReader waits for kqueue's events and wakes the main loop.
func fsReader() {
    defer crashGuard()
    events := make([]unix.Kevent_t, 64)
    for {
        n, err := unix.Kevent(fsOS.fd, nil, events, nil)
        if err != nil {
            if err == unix.EINTR {
                continue
            }
            fsStopped()
            return
        }
        if n > 0 {
            fsWakeUp()
        }
    }
}

// kqWatch watches path (opened if it is not yet, or again if the name is
// now another file) for notes; whether it is watched.
func kqWatch(path string, notes uint32) bool {
    var st unix.Stat_t
    if err := unix.Stat(path, &st); err != nil {
        kqForget(path)
        return false
    }
    if o := fsOS.files[path]; o != nil {
        if o.dev == uint64(st.Dev) && o.ino == uint64(st.Ino) {
            return true
        }
        kqForget(path)
    }
    // (kqOpenFlags: on macOS, opened for events only -- the file does not
    // keep its volume from being unmounted; elsewhere, read only)
    fd, err := unix.Open(path, kqOpenFlags|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
    if err != nil {
        return false
    }
    // (what was opened is what is recorded: the name may have been given
    // to another file since the Stat)
    if err := unix.Fstat(fd, &st); err != nil {
        unix.Close(fd)
        return false
    }
    var ev unix.Kevent_t
    unix.SetKevent(&ev, fd, unix.EVFILT_VNODE, unix.EV_ADD|unix.EV_ENABLE|unix.EV_CLEAR)
    ev.Fflags = notes
    for {
        // (a signal -- a resize -- can interrupt it: asked again)
        _, err = unix.Kevent(fsOS.fd, []unix.Kevent_t{ev}, nil, nil)
        if err != unix.EINTR {
            break
        }
    }
    if err != nil {
        unix.Close(fd)
        return false
    }
    fsOS.files[path] = &kqOpen{fd, uint64(st.Dev), uint64(st.Ino)}
    return true
}

// kqForget stops watching path (closing it takes its event away).
func kqForget(path string) {
    if o := fsOS.files[path]; o != nil {
        unix.Close(o.fd)
        delete(fsOS.files, path)
    }
}

// fsWatchDirs watches the directories in want, and the names given in
// them (and no others).
func fsWatchDirs(want map[string]map[string]bool) {
    watcher.mu.Lock()
    defer watcher.mu.Unlock()
    if fsOS.fd < 0 {
        return
    }
    keep := map[string]bool{}
    for d, names := range want {
        dir := d
        if dir == "" || dir[len(dir)-1] != '/' {
            dir += "/"
        }
        if kqWatch(dir, kqDirNotes) {
            keep[dir] = true
        }
        for n := range names {
            if kqWatch(dir+n, kqFileNotes) {
                keep[dir+n] = true
            }
        }
    }
    for p := range fsOS.files {
        if !keep[p] {
            kqForget(p)
        }
    }
}
