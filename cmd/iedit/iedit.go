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
)

var (
    profOpt string
    noprof  bool
    nosys   bool // -nosys: /etc/iedit is not looked in
)

// main starts the editor: the command line read, the files opened, then
// the main loop -- the screen read, the attention handled -- until the
// last file is closed.
func main() {
    // (a run-time error nothing else recovers from: save what can be)
    defer func() {
        if e := recover(); e != nil {
            emergencyExit("internal error: "+fmt.Sprint(e), debug.Stack())
        }
    }()
    co, ok := parseCLIArgs(os.Args[1:])
    if !ok {
        fmt.Fprintln(os.Stderr, "iedit: "+co.bad)
        usage()
    }
    // (-help: the options, briefly, with no terminal touched)
    if co.help {
        fmt.Print(cliHelp)
        os.Exit(0)
    }
    // (-version: as QUERY VERSION says it, with no terminal touched)
    if co.ver {
        fmt.Println("IEDIT " + ieditVersion())
        os.Exit(0)
    }
    // (--remote: the files sent to an editor running, if there is one --
    // before the terminal is touched)
    if co.remote {
        if rc, done := remoteClient(co); done {
            os.Exit(rc)
        }
    }
    termStart()
    profOpt, noprof, nosys = co.prof, co.noprof, co.nosys
    specs := co.specs
    configTrustAsk()
    edInit()
    scrOpen()
    fsStart()
    remoteListen()
    scr.idle = screenIdle
    scr.cursorHook = func() { bracketHook(); blameHook() }
    scr.overlayHelp = overlayHelp
    scr.overlayRuns = helpLineRuns
    scr.completeHook = completeWanted
    mem := false
    // (STAYOPEN: ON when the editor starts with the pick list -- no file
    // named, -pick, or only directories -- OFF when it starts with
    // files; the profile may say otherwise)
    stayOpen = co.pick || len(specs) == 0
    if !stayOpen {
        stayOpen = true
        for _, sp := range specs {
            if !isDir(sp.name) {
                stayOpen = false
                break
            }
        }
    }
    if co.pick || len(specs) == 0 {
        pats, root := "", ""
        if co.pick {
            if len(specs) > 0 && isDir(specs[0].name) {
                root, specs = specs[0].name, specs[1:]
            }
            // (a pattern is a word: one with a blank in it cannot be given)
            var ps []string
            for _, sp := range specs {
                ps = append(ps, sp.name)
            }
            pats = strings.Join(ps, " ")
            specs = nil
        }
        fname, dropped, ok := fuzzyStart(pats, root, true)
        if !ok {
            scrClose()
            return
        }
        if len(dropped) > 0 {
            specs = dropped
        } else {
            if fname == "" {
                mem = true
                fname = "UNNAMED"
            }
            specs = append(specs, fileSpec{name: fname})
        }
    }
    if co.pend != nil && len(specs) == 1 && !specs[0].hasPos {
        specs[0].line, specs[0].col, specs[0].hasPos = co.pend.line, co.pend.col, true
    }
    openSpecs(specs, mem, co.ro)
    // (started by iedit --remote --wait in a terminal of its own: its
    // files are waited for)
    remoteWaitStart()
    if len(ring) == 0 && !reopenRing(co.ro) {
        lspShutdown()
        spellShutdown()
        remoteShutdown()
        outShutdown()
        scrClose()
        quitExit()
        return
    }
    screensInit(ring[0])
    for _, m := range synErrors {
        msg(ring[0], m)
    }
    for {
        a := screenAttention()
        v := screens[curScr-1].view

        // (taken before what was typed in the other screens is applied:
        // a read-only file changed there is refused as here)
        snap := roSnapshot()
        roRefused = false
        applyOtherScreens(a)
        ringSwitch, ringSwitchPos = nil, nil
        screenMove = 0
        beginStep(v)
        res, errText := protect(func() string {
            r, _ := handleAid(v, a)
            // (what SOS PFn stacked, read as commands)
            if !endsEditing(r) && len(consoleStack) > 0 {
                if s := consoleRun(v); s != "" {
                    r = s
                }
            }
            // (a prefix command or the like changing a read-only file)
            if roRefused {
                roRefused = false
                roRestore(snap)
                msg(v, roMessage)
            }
            // (files sent by iedit --remote: opened now)
            if r != "QUIT" && r != "CANCEL" && remotePending() {
                remoteService(v)
            }
            // (SHELL -TERMINAL: the output come since, shown)
            if outPending() {
                outService()
            }
            return r
        })
        endStep(v)
        for _, w := range ring {
            journalFlush(w)
        }
        for _, w := range ring {
            autosaveCheck(w)
        }
        if errText != "" {
            msg(v, "Internal error: "+errText)
        }

        if res == "CANCEL" {
            if !cancelFiles() && !reopenRing(co.ro) {
                break
            }
        } else if res == "QUIT" {
            if !quitInScreen(curScr, v) && !reopenRing(co.ro) {
                break
            }
        } else if ringSwitch != nil {
            showInScreen(curScr, ringSwitch)
            if ringSwitchPos != nil {
                gotoFilePos(screens[curScr-1].view, ringSwitchPos[0], ringSwitchPos[1])
            }
        }
        if screenMove != 0 {
            // (round, however far: SOS TABCMDB 5 with two screens)
            k := len(screens)
            curScr = ((curScr-1+screenMove)%k+k)%k + 1
        }
        remotePublish()
    }
    lspShutdown()
    spellShutdown()
    remoteShutdown()
    outShutdown()
    scrClose()
    quitExit()
}

// openSpecs edits the files specs names (a directory: the pick list of
// the files below it), each with the profile run for it; mem: only in
// memory (UNNAMED); ro: read-only.
func openSpecs(specs []fileSpec, mem, ro bool) {
    var l []fileSpec
    for _, sp := range specs {
        if !mem && isDir(sp.name) {
            if f, dropped, ok := fuzzyStart("", sp.name, false); ok {
                if len(dropped) > 0 {
                    for _, dp := range dropped {
                        if !isDir(dp.name) || len(dropped) == 1 {
                            l = append(l, dp)
                        }
                    }
                } else {
                    sp.name = f
                    l = append(l, sp)
                }
            }
        } else {
            l = append(l, sp)
        }
    }
    specs = l
    ring = []*View{}
    for _, sp := range specs {
        v := loadFile(sp.name, mem)
        v.fd.readonly = ro
        ring = append(ring, v)
        screensInit(v)
        res := ""
        if !noprof {
            res, _ = runProfile(v, profileName(profOpt))
        }
        if res == "QUIT" {
            // (as QUIT does: its journal and block go with it)
            ringRemove(v)
        } else if res == "CANCEL" {
            cancelFiles()
            break
        } else if sp.hasPos {
            gotoFilePos(v, sp.line, sp.col)
        }
    }
}

// stayOpen: SET STAYOPEN ON -- when the last file is closed, the pick
// list of files to edit instead of the editor ending.
var stayOpen bool

func setStayopen(v *View, s string) (string, bool) { return setOnoff(v, s, &stayOpen, 0) }

func qStayopen(v *View, a string) (*QRes, bool) { return qr("STAYOPEN", onOff(stayOpen)) }

// reopenRing: no file is left -- with SET STAYOPEN ON, the pick list
// again, as at a start with no file named, and the files chosen edited;
// false with STAYOPEN OFF, or when the pick list is left with Esc.
func reopenRing(ro bool) bool {
    for stayOpen {
        // (on a clear screen, as at the start)
        scrInvalidate()
        scr.clearPending = true
        fname, dropped, ok := fuzzyStart("", "", true)
        if !ok {
            return false
        }
        specs, mem := dropped, false
        if len(specs) == 0 {
            if fname == "" {
                mem, fname = true, "UNNAMED"
            }
            specs = []fileSpec{{name: fname}}
        }
        openSpecs(specs, mem, ro)
        if len(ring) > 0 {
            screensInit(ring[0])
            return true
        }
    }
    return false
}

// quitExit ends the program with the status the last QUIT gave (as 0 to
// 255: -1 is 255), if it gave one.
func quitExit() {
    if exitRC != 0 {
        os.Exit(exitRC & 255)
    }
}

// protect runs f, turning a run-time error into a message (as Icon's
// &error does).
func protect(f func() string) (r string, errText string) {
    defer func() {
        if e := recover(); e != nil {
            errText = fmt.Sprint(e)
            if p := crashLog(errText, debug.Stack()); p != "" {
                errText += " (report in " + p + ")"
            }
        }
    }()
    return f(), ""
}

// screenAttention lays out every logical screen, shows the messages that
// do not fit the message lines, and reads one attention.
func screenAttention() *Aid {
    for {
        lspService()
        diskCheck()
        lspLineMsgs(screens[curScr-1].view)
        synLineMsgs(screens[curScr-1].view)
        screensShow()
        if showOverflow(screens[curScr-1].view) {
            continue
        }
        a := scrRead()
        if a.key == "RESIZE" {
            screensGeometry()
        }
        if a.fld != nil && a.fld.scr != 0 {
            curScr = a.fld.scr
        } else if s := screenAt(a.row, a.col); s != 0 {
            curScr = s
        }
        return a
    }
}

// screensShow lays out every logical screen and puts the fields on the
// terminal's screen (painted by the next scrPaint or scrRead).
func screensShow() {
    var fl []*Field
    geo := make([]*ScrGeo, len(screens))
    var order []int
    for i := 1; i <= len(screens); i++ {
        if i != curScr {
            order = append(order, i)
        }
    }
    order = append(order, curScr)
    crsR, crsC := 1, 1
    for _, i := range order {
        s := screens[i-1]
        ensureCurrent(s.view)
        lay, r, c := layout(s.view, s.top, s.left, s.rows, s.cols, s.status)
        for _, f := range lay {
            f.scr = i
            if f.cs == nil {
                f.cs = s.view.codec
            }
            fl = append(fl, f)
        }
        if i == curScr {
            crsR, crsC = r, c
        }
        geo[i-1] = &ScrGeo{s.top, s.left, s.rows, s.cols, scr.faTop, scr.faBot, scr.currow,
            scr.cmdrow, scr.canleft, scr.textwrap, scr.tabcols, scr.autoindent}
    }
    // (the divider between screens: the current screen's color)
    if v := curView(); scrKind == "V" && colorsOf(v)["DIVIDER"] != nil {
        for _, s := range screens[1:] {
            for i := 1; i <= s.rows; i++ {
                fl = append(fl, field(fid(fkDivider), i, s.left-1, 1, true, areaAttr(v, "DIVIDER", true), " "))
            }
        }
    }
    scr.curscr = curScr
    scr.geo = geo
    titleUpdate(curView()) // (the terminal's title: the current file)
    scrSet(fl, crsR, crsC)
    curposShow()
}

// applyOtherScreens applies what was typed in the screens other than the
// current one, and leaves in a only the current screen's changes.
func applyOtherScreens(a *Aid) {
    for i := 1; i <= len(screens); i++ {
        if i == curScr {
            continue
        }
        var mine []*Field
        for _, f := range a.changed {
            if f.scr == i {
                mine = append(mine, f)
            }
        }
        if len(mine) == 0 {
            continue
        }
        v := screens[i-1].view
        beginStep(v)
        otherScreenChanges(v, mine, a.key)
        endStep(v)
    }
    var cur []*Field
    for _, f := range a.changed {
        if f.scr == curScr {
            cur = append(cur, f)
        }
    }
    a.changed = cur
}

// otherScreenChanges: changes typed in a screen other than the current
// one.
func otherScreenChanges(v *View, changed []*Field, key string) {
    v.msgs = nil
    v.prefixIn = nil
    applyChanges(v, changed)
    run := true
    switch key {
    case "RESIZE", "LSP", "SCROLLUP", "SCROLLDOWN", "SCROLLLEFT", "SCROLLRIGHT", "CLEAR", "RESETALL":
        run = false
    }
    prefixInput(v, v.prefixIn, run)
}

// quitInScreen: QUIT or FILE in screen i, showing view v: the file
// leaves the ring, and every screen showing it shows the next file in
// the ring instead (the screens stay as they are).  False when nothing is
// left to edit.
func quitInScreen(i int, v *View) bool {
    fd := v.fd
    nv, ok := ringRemove(v)
    if !ok {
        return false
    }
    // (this screen first: it gets the ring's view of the next file, unless
    // another screen shows it already)
    order := []int{i}
    for j := 1; j <= len(screens); j++ {
        if j != i {
            order = append(order, j)
        }
    }
    for _, j := range order {
        if screens[j-1].view.fd != fd {
            continue
        }
        if shownElsewhere(nv, j) {
            screens[j-1].view = makeSibling(nv)
        } else {
            screens[j-1].view = nv
        }
    }
    return true
}

// cancelFiles: CANCEL: QUIT every file that has not been changed.  False
// if none are left.
func cancelFiles() bool {
    exitRC = 0
    var keep []*View
    for _, w := range ring {
        if w.fd.alt > 0 {
            keep = append(keep, w)
        }
    }
    // (those dropped: unchanged, as QUIT drops them -- a changed file
    // only in memory kept too)
    var dropped []*FData
    for _, w := range ring {
        if w.fd.alt == 0 {
            journalEnd(w)
            blockForget(w.fd)
            dropped = append(dropped, w.fd)
        }
    }
    n := len(ring) - len(keep)
    ring = keep
    for _, fd := range dropped {
        remoteClosed(fd) // (an iedit --remote --wait waiting for it)
        outClosed(fd)    // (SHELL -TERMINAL's command stopped)
    }
    if len(ring) == 0 {
        return false
    }
    for i := 1; i <= len(screens); i++ {
        in := false
        for _, w := range ring {
            if screens[i-1].view.fd == w.fd {
                in = true
                break
            }
        }
        if !in {
            screens[i-1].view = ring[0]
            if shownElsewhere(ring[0], i) {
                screens[i-1].view = makeSibling(ring[0])
            }
        }
    }
    msg(screens[curScr-1].view, itoa(len(ring))+" file(s) have been changed and were not quit; "+itoa(n)+" quit")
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
    curposIdle()
    i := scrCurfield()
    if i == 0 {
        return
    }
    f := scr.fields[i-1]
    if f.id.kind != fkData || f.scr < 1 || f.scr > len(screens) {
        return
    }
    v := screens[f.scr-1].view
    c := v.verifyL + v.hshift
    if f.id.has >= 3 {
        c = f.id.col
    }
    lspOccAsk(v, f.id.l, c+scr.ccol-f.col)
}
