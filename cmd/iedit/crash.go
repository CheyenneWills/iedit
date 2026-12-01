// What happens when the editor cannot go on: a run-time error (a panic)
// that nothing recovers from, the terminal going away, SIGHUP or SIGTERM.
// The journals are written out (each attention's changes are in them
// already), a file with changes and no journal (SET JOURNAL OFF) is
// written to $XDG_STATE_HOME/iedit/emergency, the terminal is restored,
// and a report with the stack goes to $XDG_STATE_HOME/iedit/crash.  A
// run-time error inside a command is recovered (protect) and only
// reported.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "fmt"
    "os"
    "os/signal"
    "runtime/debug"
    "sync"
    "sync/atomic"
    "syscall"
    "time"
)

var (
    emergencyOnce sync.Once
    termCh        = make(chan os.Signal, 1) // SIGHUP and SIGTERM
    exitAsked     = make(chan exitReq)      // to the main loop (keysWait, macroRead)
    exitOffMain   atomic.Bool               // the exit is being made by another goroutine
)

// exitReq is an emergency exit asked for by another goroutine: why, and
// the stack of a run-time error (nil for a signal).
type exitReq struct {
    why   string
    stack []byte
}

// exitFromGoroutine: an emergency exit asked for by a goroutine other
// than the main one.  The editor's state is the main goroutine's, so it
// is handed there, to be made where the main loop waits (for a key, for
// a macro); if the main goroutine has not taken it in 3 seconds -- busy,
// or stuck -- it is made here, as carefully as can be (exitOffMain).
func exitFromGoroutine(why string, stack []byte) {
    select {
    case exitAsked <- exitReq{why, stack}:
        select {} // (the main goroutine ends the program)
    case <-time.After(3 * time.Second):
    }
    exitOffMain.Store(true)
    emergencyExit(why, stack)
}

// crashLog writes a report of error e (with stack, if not nil) to the
// state directory; its path, or "" if it could not be written.
func crashLog(e string, stack []byte) string {
    d, ok := stateDir()
    if !ok {
        return ""
    }
    d += "/iedit/crash"
    if !makeDirs(d) {
        return ""
    }
    p := d + "/" + time.Now().Format("20060102-150405") + "-" + itoa(os.Getpid()) + ".txt"
    text := "iedit " + ieditVersion() + "\n" + e + "\n\n" + string(stack)
    if os.WriteFile(p, []byte(text), 0600) != nil {
        return ""
    }
    return p
}

// emergencyExit ends the editor when it cannot go on (why says why;
// stack, if not nil, is where it was): what it can save, it saves.
func emergencyExit(why string, stack []byte) {
    emergencyOnce.Do(func() {
        // restore the terminal first so raw mode is left even if a file
        // recovery step faults (especially when off the main goroutine)
        func() {
            defer func() { recover() }()
            scrClose()
        }()
        var saved []string
        journaled := false
        for _, v := range ring {
            // (each one on its own: one failing must not stop the rest)
            func() {
                defer func() { recover() }()
                journalFlush(v)
                if v.fd.alt > 0 && journalKeeps(v) {
                    journaled = true
                }
                if p := emergencyCopy(v); p != "" {
                    saved = append(saved, p)
                }
            }()
        }
        report := ""
        if stack != nil {
            report = crashLog(why, stack)
        }
        fmt.Fprintln(os.Stderr, "iedit: "+why)
        if journaled {
            fmt.Fprintln(os.Stderr, "iedit: the journals have the changes not saved (JOURNAL RECOVER)")
        }
        for _, p := range saved {
            fmt.Fprintln(os.Stderr, "iedit: written to "+p)
        }
        if report != "" {
            fmt.Fprintln(os.Stderr, "iedit: report in "+report)
        }
        os.Exit(2)
    })
}

// journalKeeps: does a journal keep view v's file's changes -- JOURNAL
// ON, one not refused (another editor's), written (once flushed)?
func journalKeeps(v *View) bool {
    j := v.fd.journal
    return v.fd.journalOn && j != nil && !j.off && !j.gap && len(j.pend) == 0 && j.file != nil
}

// emergencyCopy writes view v's file, if it has changes no journal keeps,
// to the emergency directory; its path, or "".
func emergencyCopy(v *View) string {
    if v.fd.alt == 0 || journalKeeps(v) {
        return ""
    }
    d, ok := stateDir()
    if !ok {
        return ""
    }
    d += "/iedit/emergency"
    if !makeDirs(d) {
        return ""
    }
    p := d + "/" + pathFileName(canonical(v.fname))
    f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
    if err != nil {
        return ""
    }
    if writeAndClose(v, f) != nil {
        return ""
    }
    return p
}

// crashGuard, deferred at the top of a goroutine, turns a run-time error
// there into an emergency exit (otherwise it would end the program with
// the terminal left raw).
func crashGuard() {
    if e := recover(); e != nil {
        exitFromGoroutine("internal error: "+fmt.Sprint(e), debug.Stack())
    }
}

// termStart catches SIGHUP and SIGTERM, which end the editor through the
// main loop (exitFromGoroutine).
func termStart() {
    signal.Notify(termCh, syscall.SIGHUP, syscall.SIGTERM)
    go func() {
        defer crashGuard()
        sig := <-termCh
        exitFromGoroutine("ended by "+signalName(sig.(syscall.Signal)), nil)
    }()
}
