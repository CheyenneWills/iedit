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

package editor

import (
    "fmt"
    "os"
    "os/signal"
    "runtime/debug"
    "sync"
    "sync/atomic"
    "syscall"
    "time"

    "iedit/internal/config"
    "iedit/internal/utils"
)

var (
    emergencyOnce sync.Once
    termCh        = make(chan os.Signal, 1) // SIGHUP and SIGTERM
    ExitAsked     = make(chan exitReq)      // to the main loop (keysWait, macroRead)
    ExitOffMain   atomic.Bool               // the exit is being made by another goroutine
)

// exitReq is an emergency exit asked for by another goroutine: why, and
// the stack of a run-time error (nil for a signal).
type exitReq struct {
    Why   string
    Stack []byte
}

// exitFromGoroutine: an emergency exit asked for by a goroutine other
// than the main one.  The editor's state is the main goroutine's, so it
// is handed there, to be made where the main loop waits (for a key, for
// a macro); if the main goroutine has not taken it in 3 seconds -- busy,
// or stuck -- it is made here, as carefully as can be (exitOffMain).
func exitFromGoroutine(why string, stack []byte) {
    select {
    case ExitAsked <- exitReq{why, stack}:
        select {} // (the main goroutine ends the program)
    case <-time.After(3 * time.Second):
    }
    ExitOffMain.Store(true)
    EmergencyExit(why, stack)
}

// CrashLog writes a report of error e (with stack, if not nil) to the
// state directory; its path, or "" if it could not be written.
func CrashLog(e string, stack []byte) string {
    d, ok := config.StateDir()
    if !ok {
        return ""
    }
    d += "/iedit/crash"
    if !config.MakeDirs(d) {
        return ""
    }
    p := d + "/" + time.Now().Format("20060102-150405") + "-" + utils.Itoa(os.Getpid()) + ".txt"
    text := "iedit " + config.IeditVersion() + "\n" + e + "\n\n" + string(stack)
    if os.WriteFile(p, []byte(text), 0600) != nil {
        return ""
    }
    return p
}

// EmergencyExit ends the editor when it cannot go on (why says why;
// stack, if not nil, is where it was): what it can save, it saves.
func EmergencyExit(why string, stack []byte) {
    emergencyOnce.Do(func() {
        // restore the terminal first so raw mode is left even if a file
        // recovery step faults (especially when off the main goroutine)
        func() {
            defer func() { recover() }()
            ScrClose()
        }()
        var saved []string
        journaled := false
        for _, v := range Ring {
            // (each one on its own: one failing must not stop the rest)
            func() {
                defer func() { recover() }()
                JournalFlush(v)
                if v.Fd.Alt > 0 && JournalKeeps(v) {
                    journaled = true
                }
                if p := EmergencyCopy(v); p != "" {
                    saved = append(saved, p)
                }
            }()
        }
        report := ""
        if stack != nil {
            report = CrashLog(why, stack)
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
        // (the commands still running stopped, the --remote socket gone)
        func() {
            defer func() { recover() }()
            OutShutdown()
            RemoteShutdown()
        }()
        os.Exit(2)
    })
}

// JournalKeeps: does a journal keep view v's file's changes -- JOURNAL
// ON, one not refused (another editor's), written (once flushed)?
func JournalKeeps(v *View) bool {
    j := v.Fd.Journal
    return v.Fd.JournalOn && j != nil && !j.Off && !j.Gap && len(j.pend) == 0 && j.File != nil
}

// EmergencyCopy writes view v's file, if it has changes no journal keeps,
// to the emergency directory; its path, or "".
func EmergencyCopy(v *View) string {
    if v.Fd.Alt == 0 || JournalKeeps(v) {
        return ""
    }
    d, ok := config.StateDir()
    if !ok {
        return ""
    }
    d += "/iedit/emergency"
    if !config.MakeDirs(d) {
        return ""
    }
    // (written beside, then renamed: an earlier copy is not lost if
    // writing this one fails)
    p := d + "/" + PathFileName(Canonical(v.Fname))
    f, err := os.CreateTemp(d, ".copy-*")
    if err != nil {
        return ""
    }
    if writeAndClose(v, f) != nil || os.Rename(f.Name(), p) != nil {
        os.Remove(f.Name())
        return ""
    }
    return p
}

// CrashGuard, deferred at the top of a goroutine, turns a run-time error
// there into an emergency exit (otherwise it would end the program with
// the terminal left raw).
func CrashGuard() {
    if e := recover(); e != nil {
        exitFromGoroutine("internal error: "+fmt.Sprint(e), debug.Stack())
    }
}

// TermStart catches SIGHUP and SIGTERM, which end the editor through the
// main loop (exitFromGoroutine).
func TermStart() {
    signal.Notify(termCh, syscall.SIGHUP, syscall.SIGTERM)
    go func() {
        defer CrashGuard()
        sig := <-termCh
        exitFromGoroutine("ended by "+utils.SignalName(sig.(syscall.Signal)), nil)
    }()
}
