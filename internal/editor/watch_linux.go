//go:build linux

// Watching with Linux's inotify (watch.go).
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

import (
    "encoding/binary"
    "syscall"
)

// (with the directory's own removal and moving: its watch is then let go,
// and the directory, if made again, watched again)
const fsEvents = syscall.IN_CLOSE_WRITE | syscall.IN_MOVED_TO | syscall.IN_CREATE |
    syscall.IN_DELETE | syscall.IN_MOVED_FROM | syscall.IN_ATTRIB |
    syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF

// FsOS is what inotify's watcher keeps: its descriptor, each directory's
// watch descriptor, the names wanted in each, and whether it has
// started.
var FsOS = struct {
    fd      int
    Watch   map[string]int
    Names   map[int]map[string]bool
    started bool
}{fd: -1, Watch: map[string]int{}, Names: map[int]map[string]bool{}}

// FsStart starts watching (if the system can).
func FsStart() {
    if FsOS.started {
        return
    }
    FsOS.started = true
    fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
    if err != nil {
        return
    }
    FsOS.fd = fd
    Watcher.Mu.Lock()
    Watcher.On = true
    Watcher.Mu.Unlock()
    go fsReader()
}

// fsReader reads inotify events and wakes the main loop for those about
// a name that is wanted.
func fsReader() {
    defer CrashGuard()
    buf := make([]byte, 64*1024)
    for {
        n, err := syscall.Read(FsOS.fd, buf)
        if err != nil {
            if err == syscall.EINTR {
                continue
            }
            fsStopped()
            return
        }
        wake := false
        for off := 0; off+syscall.SizeofInotifyEvent <= n; {
            wd := int(int32(binary.NativeEndian.Uint32(buf[off:])))
            mask := binary.NativeEndian.Uint32(buf[off+4:])
            l := int(binary.NativeEndian.Uint32(buf[off+12:]))
            if l < 0 || off+syscall.SizeofInotifyEvent+l > n {
                break // (not a whole event: the kernel does not do this)
            }
            if fsLost(wd, mask) {
                wake = true
                off += syscall.SizeofInotifyEvent + l
                continue
            }
            name := buf[off+syscall.SizeofInotifyEvent : off+syscall.SizeofInotifyEvent+l]
            for len(name) > 0 && name[len(name)-1] == 0 {
                name = name[:len(name)-1]
            }
            Watcher.Mu.Lock()
            if FsOS.Names[wd][string(name)] {
                wake = true
            }
            Watcher.Mu.Unlock()
            off += syscall.SizeofInotifyEvent + l
        }
        if wake {
            FsWakeUp()
        }
    }
}

// fsLost: whether an event with mask on watch wd says events may have
// been lost -- the queue overflowed (everything is looked at again), or
// the directory itself went (removed or moved: its watch is let go, so
// the next fsWatchDirs watches the name again, if it is there).
func fsLost(wd int, mask uint32) bool {
    if mask&syscall.IN_Q_OVERFLOW != 0 {
        return true
    }
    if mask&(syscall.IN_IGNORED|syscall.IN_DELETE_SELF|syscall.IN_MOVE_SELF) == 0 {
        return false
    }
    Watcher.Mu.Lock()
    defer Watcher.Mu.Unlock()
    // (every name the directory is watched by)
    found := false
    for d, w := range FsOS.Watch {
        if w == wd {
            delete(FsOS.Watch, d)
            found = true
        }
    }
    if found {
        if mask&syscall.IN_IGNORED == 0 {
            syscall.InotifyRmWatch(FsOS.fd, uint32(wd))
        }
        delete(FsOS.Names, wd)
        return true
    }
    return mask&syscall.IN_IGNORED == 0
}

// FsWatchDirs watches the directories in want for the names given (and
// no others).
func FsWatchDirs(want map[string]map[string]bool) {
    Watcher.Mu.Lock()
    defer Watcher.Mu.Unlock()
    // (one directory by two names -- a link, a git directory -- is one
    // watch: its names merged, and it removed only when neither is left)
    for d, wd := range FsOS.Watch {
        if want[d] == nil {
            delete(FsOS.Watch, d)
            still := false
            for _, w := range FsOS.Watch {
                still = still || w == wd
            }
            if !still {
                syscall.InotifyRmWatch(FsOS.fd, uint32(wd))
                delete(FsOS.Names, wd)
            }
        }
    }
    merged := map[int]map[string]bool{}
    for d, names := range want {
        wd, ok := FsOS.Watch[d]
        if !ok {
            w, err := syscall.InotifyAddWatch(FsOS.fd, d, fsEvents)
            if err != nil {
                continue
            }
            wd = w
            FsOS.Watch[d] = wd
        }
        if merged[wd] == nil {
            merged[wd] = map[string]bool{}
        }
        for n := range names {
            merged[wd][n] = true
        }
        FsOS.Names[wd] = merged[wd]
    }
}
