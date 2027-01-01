// Files and processes: listing a directory, a path's directory, whether
// a file is there, a signal's name.

package utils

import (
    "os"
    "strings"
    "syscall"
)

// DirFiles is the names of the files in directory d (not . or ..).
func DirFiles(d string) []string {
    es, err := os.ReadDir(d)
    if err != nil {
        return nil
    }
    var r []string
    for _, e := range es {
        r = append(r, e.Name())
    }
    return r
}

// DirOf is the directory part of a path ("." if none).
func DirOf(p string) string {
    k := strings.LastIndex(p, "/")
    if k < 0 {
        return "."
    }
    return p[:k]
}

// SignalName is the name of signal s (SIGTERM ...), or its number.
func SignalName(s syscall.Signal) string {
    switch s {
    case syscall.SIGTERM:
        return "SIGTERM"
    case syscall.SIGKILL:
        return "SIGKILL"
    case syscall.SIGINT:
        return "SIGINT"
    case syscall.SIGSEGV:
        return "SIGSEGV"
    case syscall.SIGPIPE:
        return "SIGPIPE"
    case syscall.SIGHUP:
        return "SIGHUP"
    case syscall.SIGQUIT:
        return "SIGQUIT"
    case syscall.SIGABRT:
        return "SIGABRT"
    }
    return s.String()
}

func FileExists(name string) bool {
    _, err := os.Stat(name)
    return err == nil
}
