// IEDIT, a full-screen editor driven by commands and prefix commands.
//
//	usage: iedit [options] [+line[:col]] [--] [file[:line[:col]] ...]
//	       iedit [options] -pick [directory] [pattern ...]
//	       iedit --remote [--wait] [+line[:col]] file[:line[:col]] ...  (remote.go)
//	       iedit -version | -help
//
// (each option also with two dashes: --pick; iedit -help lists them, and
// HELP STARTING in the editor says more)
//
// With no file named, the file is chosen from a pick list of those below
// the current directory, which also offers a new file with no name.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "fmt"
    "os"
    "runtime/debug"
    "strings"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/fuzzy"
    "iedit/internal/git"
    "iedit/internal/lsp"
    "iedit/internal/macro"
    "iedit/internal/remote"
    "iedit/internal/screen"
    "iedit/internal/spell"
    "iedit/internal/syntax"
    "iedit/internal/tables"
    "iedit/internal/utils"
)

// main starts the editor: the command line read, the files opened, then
// the main loop -- the screen read, the attention handled -- until the
// last file is closed.
func main() {
    // (a run-time error nothing else recovers from: save what can be)
    defer func() {
        if e := recover(); e != nil {
            editor.EmergencyExit("internal error: "+fmt.Sprint(e), debug.Stack())
        }
    }()
    co := cliFirst()
    editor.TermStart()
    editor.ProfOpt, editor.Noprof, config.Nosys = co.Prof, co.Noprof, co.Nosys
    config.ConfigTrustAsk()
    tables.Init()
    screen.Open()
    editor.FsStart()
    remote.Listen()
    editor.Scr.Idle = screenIdle
    editor.Scr.CursorHook = func() { syntax.BracketHook(); git.BlameHook() }
    editor.Scr.OverlayHelp = commands.OverlayHelp
    editor.Scr.OverlayRuns = commands.HelpLineRuns
    editor.Scr.CompleteHook = commands.CompleteWanted
    editor.StayOpen = stayOpenAtStart(co)
    specs, mem, ok := startFiles(co)
    if !ok {
        shutdown()
        return
    }
    openSpecs(specs, mem, co.Ro)
    // (started by iedit --remote --wait in a terminal of its own: its
    // files are waited for)
    screen.RemoteWaitStart()
    if len(editor.Ring) == 0 && !reopenRing(co.Ro) {
        shutdown()
        quitExit()
        return
    }
    screen.ScreensInit(editor.Ring[0])
    for _, m := range syntax.Errors {
        editor.Msg(editor.Ring[0], m)
    }
    for {
        res, quitV := attention()
        if !afterAttention(res, quitV, co.Ro) {
            break
        }
    }
    shutdown()
    quitExit()
}

// cliFirst is the command line's options, after what is done before
// the terminal is touched: -help, -version, a bad option (usage), and
// --remote's files sent to an editor running, if there is one.
func cliFirst() screen.CliOpts {
    co, ok := screen.ParseCLIArgs(os.Args[1:])
    if !ok {
        fmt.Fprintln(os.Stderr, "iedit: "+co.Bad)
        usage()
    }
    if co.Help {
        fmt.Print(cliHelp)
        os.Exit(0)
    }
    // (as QUERY VERSION says it)
    if co.Ver {
        fmt.Println("IEDIT " + config.IeditVersion())
        os.Exit(0)
    }
    if co.Remote {
        if rc, done := remote.Client(co); done {
            os.Exit(rc)
        }
    }
    return co
}

// stayOpenAtStart is STAYOPEN to start with: ON when the editor starts
// with the pick list -- no file named, -pick, or only directories --
// OFF when it starts with files; the profile may say otherwise.
func stayOpenAtStart(co screen.CliOpts) bool {
    if co.Pick || len(co.Specs) == 0 {
        return true
    }
    for _, sp := range co.Specs {
        if !config.IsDir(sp.Name) {
            return false
        }
    }
    return true
}

// startFiles is the files to open first: those named, or (with -pick,
// or none named) what the pick list gives -- one picked, those dropped
// on it, or UNNAMED in memory (mem); with -pend's place for one.  False
// if the pick list was left without one.
func startFiles(co screen.CliOpts) ([]editor.FileSpec, bool, bool) {
    specs, mem := co.Specs, false
    if co.Pick || len(specs) == 0 {
        pats, root := "", ""
        if co.Pick {
            if len(specs) > 0 && config.IsDir(specs[0].Name) {
                root, specs = specs[0].Name, specs[1:]
            }
            // (a pattern is a word: one with a blank in it cannot be given)
            var ps []string
            for _, sp := range specs {
                ps = append(ps, sp.Name)
            }
            pats = strings.Join(ps, " ")
            specs = nil
        }
        fname, dropped, ok := fuzzy.Start(pats, root, true)
        if !ok {
            return nil, false, false
        }
        if len(dropped) > 0 {
            specs = dropped
        } else {
            if fname == "" {
                mem = true
                fname = "UNNAMED"
            }
            specs = append(specs, editor.FileSpec{Name: fname})
        }
    }
    if co.Pend != nil && len(specs) == 1 && !specs[0].HasPos {
        specs[0].Line, specs[0].Col, specs[0].HasPos = co.Pend.Line, co.Pend.Col, true
    }
    return specs, mem, true
}

// attention waits for the next attention (a key, a click, news ...) and
// does it, as one step for UNDO: its result (QUIT, CANCEL or "") and the
// view QUIT is for (another, after stacked keys switched).
func attention() (string, *editor.View) {
    a := screen.ScreenAttention()
    v := editor.Screens[screen.CurScr-1].View
    // (taken before what was typed in the other screens is applied: a
    // read-only file changed there is refused as here)
    snap := editor.RoSnapshot()
    editor.RoRefused = false
    quitV := v
    commands.ApplyOtherScreens(a)
    screen.RingSwitch, screen.RingSwitchPos = nil, nil
    screen.ScreenMove = 0
    editor.BeginStep(v)
    res, errText := protect(func() string {
        r, _ := commands.HandleAid(v, a)
        // (what SOS PFn stacked, read as commands)
        if !editor.EndsEditing(r) && len(commands.ConsoleStack) > 0 {
            if s, w := commands.ConsoleRun(v); s != "" {
                r, quitV = s, w
            }
        }
        // (a prefix command or the like changing a read-only file)
        if editor.RoRefused {
            editor.RoRefused = false
            editor.RoRestore(snap)
            editor.Msg(v, editor.RoMessage)
        }
        // (files sent by iedit --remote: opened now)
        if r != "QUIT" && r != "CANCEL" && remote.Pending() {
            remote.Service(v)
        }
        // (SHELL -TERMINAL: the output come since, shown)
        if screen.OutPending() {
            screen.OutService()
        }
        return r
    })
    editor.EndStep(v)
    for _, w := range editor.Ring {
        editor.JournalFlush(w)
    }
    for _, w := range editor.Ring {
        editor.AutosaveCheck(w)
    }
    if errText != "" {
        editor.Msg(v, "Internal error: "+errText)
    }
    return res, quitV
}

// afterAttention does what an attention's result asks: files closed
// (CANCEL, QUIT), another file shown, another screen made current;
// false if the editor is to end (no file left, none reopened).
func afterAttention(res string, quitV *editor.View, ro bool) bool {
    switch {
    case res == "CANCEL":
        if !cancelFiles() && !reopenRing(ro) {
            return false
        }
    case res == "QUIT":
        if !quitInScreen(screen.CurScr, quitV) && !reopenRing(ro) {
            return false
        }
    case screen.RingSwitch != nil:
        screen.ShowInScreen(screen.CurScr, screen.RingSwitch)
        if screen.RingSwitchPos != nil {
            screen.GotoFilePos(editor.Screens[screen.CurScr-1].View, screen.RingSwitchPos[0], screen.RingSwitchPos[1])
        }
    }
    if screen.ScreenMove != 0 {
        // (round, however far: SOS TABCMDB 5 with two screens)
        k := len(editor.Screens)
        screen.CurScr = ((screen.CurScr-1+screen.ScreenMove)%k+k)%k + 1
    }
    remote.Publish()
    return true
}

// shutdown ends what the editor started -- language servers, spellers,
// the --remote socket, commands still running -- and gives the terminal
// back.
func shutdown() {
    lsp.Shutdown()
    spell.Shutdown()
    remote.Shutdown()
    screen.OutShutdown()
    screen.Close()
}

// openSpecs edits the files specs names (a directory: the pick list of
// the files below it), each with the profile run for it; mem: only in
// memory (UNNAMED); ro: read-only.
func openSpecs(specs []editor.FileSpec, mem, ro bool) {
    var l []editor.FileSpec
    for _, sp := range specs {
        if !mem && config.IsDir(sp.Name) {
            if f, dropped, ok := fuzzy.Start("", sp.Name, false); ok {
                if len(dropped) > 0 {
                    for _, dp := range dropped {
                        if !config.IsDir(dp.Name) || len(dropped) == 1 {
                            l = append(l, dp)
                        }
                    }
                } else {
                    sp.Name = f
                    l = append(l, sp)
                }
            }
        } else {
            l = append(l, sp)
        }
    }
    specs = l
    editor.Ring = []*editor.View{}
    for _, sp := range specs {
        v := editor.LoadFile(sp.Name, mem)
        v.Fd.Readonly = ro
        editor.Ring = append(editor.Ring, v)
        screen.ScreensInit(v)
        res := ""
        if !editor.Noprof {
            res, _ = macro.RunProfile(v, macro.ProfileName(editor.ProfOpt))
        }
        if res == "QUIT" {
            // (as QUIT does: its journal and block go with it)
            commands.RingRemove(v)
        } else if res == "CANCEL" {
            cancelFiles()
            break
        } else if sp.HasPos {
            screen.GotoFilePos(v, sp.Line, sp.Col)
        }
    }
}

// reopenRing: no file is left -- with SET STAYOPEN ON, the pick list
// again, as at a start with no file named, and the files chosen edited;
// false with STAYOPEN OFF, or when the pick list is left with Esc.
func reopenRing(ro bool) bool {
    for editor.StayOpen {
        // (on a clear screen, as at the start)
        screen.Invalidate()
        editor.Scr.ClearPending = true
        fname, dropped, ok := fuzzy.Start("", "", true)
        if !ok {
            return false
        }
        specs, mem := dropped, false
        if len(specs) == 0 {
            if fname == "" {
                mem, fname = true, "UNNAMED"
            }
            specs = []editor.FileSpec{{Name: fname}}
        }
        openSpecs(specs, mem, ro)
        if len(editor.Ring) > 0 {
            screen.ScreensInit(editor.Ring[0])
            return true
        }
    }
    return false
}

// quitExit ends the program with the status the last QUIT gave (as 0 to
// 255: -1 is 255), if it gave one.
func quitExit() {
    if editor.ExitRC != 0 {
        os.Exit(editor.ExitRC & 255)
    }
}

// protect runs f, turning a run-time error into a message (as Icon's
// &error does).
func protect(f func() string) (r string, errText string) {
    defer func() {
        if e := recover(); e != nil {
            errText = fmt.Sprint(e)
            if p := editor.CrashLog(errText, debug.Stack()); p != "" {
                errText += " (report in " + p + ")"
            }
        }
    }()
    return f(), ""
}

// quitInScreen: QUIT or FILE in screen i, showing view v: the file
// leaves the ring, and every screen showing it shows the next file in
// the ring instead (the screens stay as they are).  False when nothing is
// left to edit.
func quitInScreen(i int, v *editor.View) bool {
    fd := v.Fd
    nv, ok := commands.RingRemove(v)
    if !ok {
        return false
    }
    // (this screen first: it gets the ring's view of the next file, unless
    // another screen shows it already)
    order := []int{i}
    for j := 1; j <= len(editor.Screens); j++ {
        if j != i {
            order = append(order, j)
        }
    }
    for _, j := range order {
        if editor.Screens[j-1].View.Fd != fd {
            continue
        }
        if screen.ShownElsewhere(nv, j) {
            editor.Screens[j-1].View = screen.MakeSibling(nv)
        } else {
            editor.Screens[j-1].View = nv
        }
    }
    return true
}

// cancelFiles: CANCEL: QUIT every file that has not been changed.  False
// if none are left.
func cancelFiles() bool {
    editor.ExitRC = 0
    var keep []*editor.View
    for _, w := range editor.Ring {
        if w.Fd.Alt > 0 {
            keep = append(keep, w)
        }
    }
    // (those dropped: unchanged, as QUIT drops them -- a changed file
    // only in memory kept too)
    var dropped []*editor.FData
    for _, w := range editor.Ring {
        if w.Fd.Alt == 0 {
            editor.JournalEnd(w)
            commands.BlockForget(w.Fd)
            dropped = append(dropped, w.Fd)
        }
    }
    n := len(editor.Ring) - len(keep)
    editor.Ring = keep
    for _, fd := range dropped {
        remote.Closed(fd)    // (an iedit --remote --wait waiting for it)
        screen.OutClosed(fd) // (SHELL -TERMINAL's command stopped)
    }
    if len(editor.Ring) == 0 {
        return false
    }
    for i := 1; i <= len(editor.Screens); i++ {
        in := false
        for _, w := range editor.Ring {
            if editor.Screens[i-1].View.Fd == w.Fd {
                in = true
                break
            }
        }
        if !in {
            editor.Screens[i-1].View = editor.Ring[0]
            if screen.ShownElsewhere(editor.Ring[0], i) {
                editor.Screens[i-1].View = screen.MakeSibling(editor.Ring[0])
            }
        }
    }
    editor.Msg(editor.Screens[screen.CurScr-1].View, utils.Itoa(len(editor.Ring))+" file(s) have been changed and were not quit; "+utils.Itoa(n)+" quit")
    return true
}

// cliUsage is how iedit is run; cliHelp, that and each option in brief
// (iedit -help).  HELP STARTING in the editor says more of each.
const cliUsage = `usage: iedit [options] [+line[:col]] [--] [file[:line[:col]] ...]
       iedit [options] -pick [directory] [pattern ...]
       iedit --remote [--wait] [+line[:col]] file[:line[:col]] ...
       iedit -version | -help
`

const cliHelp = cliUsage + `
  -p profile    use this profile (a file, or a macro's name)
  -noprof       use no profile
  -nosys        use nothing from /etc/iedit
  -readonly     open the files read-only (SET READONLY)
  -pick [dir]   choose a file from a pick list of those below dir (or
                the current directory); patterns after it narrow it
  +line[:col]   start at that line (and column) of the file
  file:line:col the same, for one file
  --remote      open the files in the IEDIT already running -- the one
                with their project, if any -- else start one (in a new
                terminal window if there is no terminal: $IEDIT_TERMINAL,
                $TERMINAL, xdg-terminal-exec or x-terminal-emulator);
                not with -pick; exit code 1 if it fails, 2 if no files
  --wait        with --remote: return once the files are closed
  -version      say the version
  -help, -h     say this
  --            the end of the options

Each option may have one dash or two (-pick, --pick).  With no file
named, the pick list.
In the editor, HELP STARTING says more.
`

func usage() {
    fmt.Fprint(os.Stderr, cliUsage)
    fmt.Fprintln(os.Stderr, "iedit -help lists the options.")
    os.Exit(1)
}

// screenIdle: when typing pauses, show where the cursor is, and ask the
// language server where else the name there is.
func screenIdle() {
    screen.CurposIdle()
    i := screen.Curfield()
    if i == 0 {
        return
    }
    f := editor.Scr.Fields[i-1]
    if f.Id.Kind != editor.FkData || f.Scr < 1 || f.Scr > len(editor.Screens) {
        return
    }
    v := editor.Screens[f.Scr-1].View
    c := v.VerifyL + v.Hshift
    if f.Id.Has >= 3 {
        c = f.Id.Col
    }
    lsp.OccAsk(v, f.Id.L, c+editor.Scr.Ccol-f.Col)
}
