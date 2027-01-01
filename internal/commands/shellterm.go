// SHELL -TERMINAL: a command run in a terminal of its own.

package commands

import (
    "iedit/internal/editor"
    "iedit/internal/screen"
)

// CmdShellTerminal: SHELL -TERMINAL command (or !command).
func CmdShellTerminal(v *editor.View, command string) (string, bool) {
    if command == "" {
        return editor.Emsg(v, "SHELL -TERMINAL needs a command")
    }
    // (run in a command's output: this one's output goes on after it)
    if screen.OutFile(v) {
        return screen.OutAppend(v, command)
    }
    // (the file !command, kept in memory: IEDIT switches to it, a new
    // one or the one there)
    screen.RingSwitch = nil
    if r, ok := screen.Command0(v, "IEDIT "+FileidQuote("!"+command)+" (MEMORY"); !ok {
        return r, ok
    }
    w := screen.RingSwitch
    if w == nil || !w.Fd.Memory {
        return editor.Emsg(v, "SHELL -TERMINAL: cannot make the file !"+command)
    }
    // (the same command again: started again, in the same file)
    if j := screen.OutJobs[w.Fd]; j != nil {
        j.Stop()
        delete(screen.OutJobs, w.Fd)
    }
    w.Fd.Lines = nil
    for _, x := range w.Fd.Views {
        x.Cur = 0
    }
    w.Fd.Readonly = true
    // (its own colors, not a grammar's: !make.sh is not a shell script)
    screen.Command0(w, "SET SYNTAX OFF")
    j := &screen.OutJob{Fd: w.Fd, Command: editor.ToUTF8(v, command)}
    if err := j.Start(); err != nil {
        j.Ended, j.Rc = true, 127
        j.Lines = append(j.Lines, screen.OutText("cannot run it: "+err.Error()))
    }
    screen.OutJobs[w.Fd] = j
    screen.OutStatus(j)
    return editor.Succeed()
}

// cmdShellStop: SHELL -STOP: the command of the file shown stopped.
func cmdShellStop(v *editor.View) (string, bool) {
    j := screen.OutJobs[v.Fd]
    if j == nil {
        return editor.Emsg(v, "SHELL -STOP: this file is not a command's output")
    }
    j.Mu.Lock()
    ended := j.Ended
    j.Mu.Unlock()
    if ended {
        return editor.Emsg(v, "SHELL -STOP: it has ended")
    }
    j.Stop()
    return editor.Succeed()
}

func init() { editor.CmdShellTerminal = CmdShellTerminal }
