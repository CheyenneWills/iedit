// The editor's events: keys, window size changes and news from language
// servers, waited for together in one select instead of being polled.
//
// A goroutine reads the terminal and hands the bytes over on ttyIn.  It
// waits in poll(2) on the terminal and on a pipe, so that SHELL can
// stop it (ttyPause) before giving the terminal to a command, and start
// it again after (ttyResume): otherwise it would take what is typed to
// the command.  Window size changes come as SIGWINCH; the language
// servers' reader goroutines signal lspWake when a message comes.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package screen

import (
    "os"
    "os/signal"
    "syscall"
    "time"

    "golang.org/x/sys/unix"

    "iedit/internal/editor"
)

var (
    TtyIn              = make(chan byte, 4096)
    ttyPauseCh         = make(chan chan struct{}, 1) // (a request waits here until taken)
    ttyResumeCh        = make(chan struct{})
    ttyDone            = make(chan struct{}) // closed when the reader has ended
    ttyWakeR, ttyWakeW *os.File
    TtyStarted         bool

    winchCh = make(chan os.Signal, 1)
    lspWake = make(chan struct{}, 1)
)

// TtyStart starts the goroutine that reads the terminal (once).
func TtyStart() {
    if TtyStarted {
        return
    }
    TtyStarted = true
    var err error
    ttyWakeR, ttyWakeW, err = os.Pipe()
    if err != nil {
        editor.EmergencyExit("cannot make a pipe", nil) // (the terminal put back first)
    }
    signal.Notify(winchCh, syscall.SIGWINCH)
    go ttyReader()
}

// ttyReader reads the terminal, handing its bytes over on ttyIn; ttyIn is
// closed when the terminal goes.
func ttyReader() {
    defer editor.CrashGuard()
    defer close(ttyDone)
    wfd := int(ttyWakeR.Fd())
    buf := make([]byte, 256)
    // pause: stopped until ttyResume (SHELL has the terminal meanwhile)
    pause := func(ack chan struct{}) {
        close(ack)
        <-ttyResumeCh
    }
    for {
        // (poll: no limit on descriptor numbers, as select has)
        fds := []unix.PollFd{{Fd: 0, Events: unix.POLLIN}, {Fd: int32(wfd), Events: unix.POLLIN}}
        if _, err := unix.Poll(fds, -1); err != nil {
            if err == unix.EINTR {
                continue
            }
            close(TtyIn)
            return
        }
        if fds[1].Revents != 0 {
            ttyWakeR.Read(buf[:1])
            // (the request was put before the byte was written)
            select {
            case ack := <-ttyPauseCh:
                pause(ack)
            default:
            }
            continue
        }
        if fds[0].Revents != 0 {
            n, err := syscall.Read(0, buf)
            if err == syscall.EINTR || err == syscall.EAGAIN {
                continue
            }
            if n <= 0 {
                close(TtyIn)
                return
            }
            // (handing them over, a pause asked for meanwhile is taken
            // here: the main loop is not reading them then)
            for i := 0; i < n; {
                select {
                case TtyIn <- buf[i]:
                    i++
                case ack := <-ttyPauseCh:
                    pause(ack)
                }
            }
        }
    }
}

// TtyPause stops the terminal's reader (it has stopped when this
// returns).
func TtyPause() {
    if !TtyStarted {
        return
    }
    // (the request first, then the wake: the reader, woken, finds it; a
    // reader that has ended does not hold this up)
    ack := make(chan struct{})
    select {
    case ttyPauseCh <- ack:
    case <-ttyDone:
        return
    }
    ttyWakeW.Write([]byte{0})
    select {
    case <-ack:
    case <-ttyDone:
    }
}

// TtyResume starts the terminal's reader again.
func TtyResume() {
    if !TtyStarted {
        return
    }
    select {
    case ttyResumeCh <- struct{}{}:
    case <-ttyDone:
    }
}

// TtyGot takes a byte received from ttyIn (ok false: the terminal has
// gone, which ends the editor).
func TtyGot(b byte, ok bool) {
    if !ok {
        editor.EmergencyExit("the terminal has gone", nil)
    }
    TtyBuf = append(TtyBuf, b)
}

// Kbhit: is a byte waiting?
func Kbhit() bool {
    if len(TtyBuf) > 0 {
        return true
    }
    select {
    case b, ok := <-TtyIn:
        if !ok {
            return false
        }
        TtyBuf = append(TtyBuf, b)
        return true
    default:
        return false
    }
}

// getch is the next byte (waiting for it).
func getch() string {
    if len(TtyBuf) == 0 {
        b, ok := <-TtyIn
        TtyGot(b, ok)
    }
    b := TtyBuf[0]
    TtyBuf = TtyBuf[1:]
    return string([]byte{b})
}

// LspNotify says a language server has sent something (from its reader
// goroutine).
func LspNotify() {
    select {
    case lspWake <- struct{}{}:
    default:
    }
}

// keysWait succeeds when a key is available within ms milliseconds.
// Waiting forever (ms < 0) it fails if the window changes size, or if
// kbd.poll says there is news to show (a language server's); kbd.idle is
// called once when no key has come for IDLE_MS.
func keysWait(ms int) bool {
    if Kbhit() {
        return true
    }
    var timeout, idle, poll <-chan time.Time
    var winch <-chan os.Signal
    var wake, fsw, spw, rmw, outw <-chan struct{}
    if ms >= 0 {
        t := time.NewTimer(time.Duration(ms) * time.Millisecond)
        defer t.Stop()
        timeout = t.C
    } else {
        // (only while waiting for a key: a wait for the rest of an escape
        // sequence, a character or a paste is not broken off by them)
        winch = winchCh
        wake = lspWake
        fsw = editor.Watcher.Wake
        spw = editor.SpellWake
        rmw = editor.Remote.Wake
        outw = outWake
        editor.FsSync()
        pt := time.NewTicker(editor.DISK_POLL)
        defer pt.Stop()
        poll = pt.C
        if Kbd.idle != nil {
            t := time.NewTimer(IDLE_MS * time.Millisecond)
            defer t.Stop()
            idle = t.C
        }
        // (news that came while the editor was busy)
        if Kbd.Poll != nil && Kbd.Poll() {
            Kbd.woken = true
            return false
        }
    }
    for {
        select {
        case b, ok := <-TtyIn:
            TtyGot(b, ok)
            return true
        case <-timeout:
            return false
        case <-idle:
            idle = nil
            Kbd.idle()
        case <-winch:
            if scrSizeChanged() {
                return false
            }
        case <-wake:
            if Kbd.Poll != nil && Kbd.Poll() {
                Kbd.woken = true
                return false
            }
        case <-rmw:
            // (files sent by iedit --remote: opened now -- what has been
            // typed is taken, as a language server's news has it, the
            // command line not run)
            Kbd.woken = true
            return false
        case <-outw:
            // (a command's output, SHELL -TERMINAL: shown now, unless
            // something typed is waiting to be entered)
            if !fieldsTyped() {
                Kbd.woken = true
                return false
            }
        case <-spw:
            // (words the speller has checked: marked now, unless
            // something typed is waiting to be entered)
            if !fieldsTyped() {
                Kbd.woken = true
                return false
            }
        case <-poll:
            // (a change the watching did not see)
            if editor.DiskNews() {
                Kbd.woken = true
                return false
            }
        case <-fsw:
            // (a change outside the editor: shown now, what has been typed
            // taken as for iedit --remote)
            Kbd.woken = true
            return false
        case r := <-editor.ExitAsked:
            editor.EmergencyExit(r.Why, r.Stack)
        }
    }
}

// fieldsTyped: has something been typed on the screen and not entered?
func fieldsTyped() bool {
    for _, f := range editor.Scr.Fields {
        if f.Mdt {
            return true
        }
    }
    return false
}
