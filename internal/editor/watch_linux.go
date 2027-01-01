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

// fsOS is what inotify's watcher keeps: its descriptor, each directory's
// watch descriptor, the names wanted in each, and whether it has
// started.
var fsOS = struct {
    fd      int
    watch   map[string]int
    names   map[int]map[string]bool
    started bool
}{fd: -1, watch: map[string]int{}, names: map[int]map[string]bool{}}

// FsStart starts watching (if the system can).
func FsStart() {
    if fsOS.started {
        return
    }
    fsOS.started = true
    fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
    if err != nil {
        return
    }
    fsOS.fd = fd
    Watcher.mu.Lock()
    Watcher.On = true
    Watcher.mu.Unlock()
    go fsReader()
}

// fsReader reads inotify events and wakes the main loop for those about
// a name that is wanted.
func fsReader() {
    defer CrashGuard()
    buf := make([]byte, 64*1024)
    for {
        n, err := syscall.Read(fsOS.fd, buf)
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
            Watcher.mu.Lock()
            if fsOS.names[wd][string(name)] {
                wake = true
            }
            Watcher.mu.Unlock()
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
    Watcher.mu.Lock()
    defer Watcher.mu.Unlock()
    for d, w := range fsOS.watch {
        if w == wd {
            if mask&syscall.IN_IGNORED == 0 {
                syscall.InotifyRmWatch(fsOS.fd, uint32(wd))
            }
            delete(fsOS.watch, d)
            delete(fsOS.names, wd)
            return true
        }
    }
    return mask&syscall.IN_IGNORED == 0
}

// FsWatchDirs watches the directories in want for the names given (and
// no others).
func FsWatchDirs(want map[string]map[string]bool) {
    Watcher.mu.Lock()
    defer Watcher.mu.Unlock()
    for d, wd := range fsOS.watch {
        if want[d] == nil {
            syscall.InotifyRmWatch(fsOS.fd, uint32(wd))
            delete(fsOS.watch, d)
            delete(fsOS.names, wd)
        }
    }
    for d, names := range want {
        wd, ok := fsOS.watch[d]
        if !ok {
            w, err := syscall.InotifyAddWatch(fsOS.fd, d, fsEvents)
            if err != nil {
                continue
            }
            wd = w
            fsOS.watch[d] = wd
        }
        fsOS.names[wd] = names
    }
}
