// IEDIT and the ring of files being edited.

package commands

import (
    "strings"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// IEDIT -- the ring of files being edited

// CmdIedit: IEdit [fileid [(options]] (XEDIT is another name for it), as
// typed: the file's name in view v's character set.
func CmdIedit(v *editor.View, s string) (string, bool) {
    return ieditArgs(v, s, true)
}

// IeditPath is IEDIT with a file name the editor has (a path, in UTF-8,
// quoted with fileidQuote): from the pick list, or a language server.
func IeditPath(v *editor.View, s string) (string, bool) {
    return ieditArgs(v, s, false)
}

func setSwitchPos(nv *editor.View, line, col int) {
    screen.RingSwitchPos = []int{line, col}
    if len(editor.Screens) == 0 || !screen.ShownElsewhere(nv, screen.CurScr) {
        screen.GotoFilePos(nv, line, col)
    }
}

// ieditArgs: IEDIT fileid [(options] -- the file named opened (or switched
// to) in the ring, with the options; typed: the name was typed in v's
// character set (not already UTF-8).
func ieditArgs(v *editor.View, s string, typed bool) (string, bool) {
    sc := utils.Scan(s)
    name, ok := editor.FileidArgStop(sc, utils.Cs("("))
    if !ok {
        return editor.NoCloseQuote(v)
    }
    if typed {
        name = editor.TypedName(v, name)
    }
    sc.Blanks()
    opts := ""
    if sc.Match("(") {
        // (a closing parenthesis allowed: IEDIT f (READONLY))
        opts = strings.TrimSuffix(utils.TrimBoth(sc.TabEnd()), ")")
    } else if !sc.AtEnd() {
        return editor.BadOperand(v, sc.TabEnd())
    }
    prof := editor.ProfOpt
    ws := editor.WordList(opts)
    var rest []string
    np, ns, mem, pick, ro := false, false, false, false, false
    for len(ws) > 0 {
        w := utils.Upper(ws[0])
        ws = ws[1:]
        if utils.Abbrev(w, "PICK", 4) {
            pick = true
            continue
        }
        rest = append(rest, w)
        if utils.Abbrev(w, "NOPROFILE", 6) {
            np = true
        } else if utils.Abbrev(w, "NOSYS", 5) {
            ns = true
        } else if utils.Abbrev(w, "READONLY", 5) {
            ro = true
        } else if utils.Abbrev(w, "MEMORY", 3) {
            mem = true
        } else if utils.Abbrev(w, "PROFILE", 4) {
            if len(ws) == 0 {
                return editor.MissingOperand(v)
            }
            prof = config.HomePath(editor.TypedName(v, ws[0]))
            ws = ws[1:]
            rest = append(rest, prof)
        } else {
            return editor.Emsg(v, "Invalid option: "+w)
        }
    }
    pos := editor.FileSpec{Name: name}
    if !pick && !mem && name != "" {
        pos = screen.SplitFileLineCol(name)
    }
    RoOpen = ro
    r, ok := IeditOpenSpec(v, pos, utils.TrimBoth(s), prof, rest, np, ns, mem, pick)
    // ((READONLY: the file opened, or switched to, not to be changed --
    // one picked too)
    if ok && ro && screen.RingSwitch != nil {
        screen.RingSwitch.Fd.Readonly = true
    }
    return r, ok
}

// RoOpen: the file IEDIT opens is READONLY (before its profile runs: it
// sees, and keeps to, that).
var RoOpen bool

// IeditOpenSpec opens file pos (its name, and the line and column to go
// to) into the ring for IEDIT: orig is the name as given, prof the
// profile; np NOPROFILE, ns NOSYS, mem MEMORY (a file only in memory),
// pick the pick list instead.
func IeditOpenSpec(v *editor.View, pos editor.FileSpec, orig, prof string, rest []string, np, ns, mem, pick bool) (string, bool) {
    ro := RoOpen
    RoOpen = false // (not for files its profile opens)
    name := pos.Name
    if pick {
        if mem {
            return editor.Emsg(v, "PICK and MEMORY cannot go together")
        }
        if name != "" && config.IsDir(name) {
            return FuzzyFiles(v, "", strings.Join(rest, " "), name)
        }
        return FuzzyFiles(v, name, strings.Join(rest, " "), "")
    }
    if !mem && name != "" && config.IsDir(name) {
        return FuzzyFiles(v, "", strings.Join(rest, " "), name)
    }
    if mem && name == "" {
        return editor.MissingOperand(v)
    }
    if name == "" {
        if len(editor.Ring) > 1 {
            screen.RingSwitch = ringAfter(v)
        }
        return editor.Succeed()
    }
    var nv *editor.View
    if mem {
        nv = ringFindMemory(name)
    } else {
        nv = editor.RingFind(name)
    }
    if nv != nil {
        screen.RingSwitch = nv
        if pos.HasPos {
            setSwitchPos(nv, pos.Line, pos.Col)
        }
        return editor.Succeed()
    }
    nv = editor.LoadFile(name, mem)
    if ro {
        nv.Fd.Readonly = true
    }
    at := len(editor.Ring)
    if i := editor.RingIndex(v); i >= 0 {
        at = i + 1
    }
    editor.Ring = append(editor.Ring[:at], append([]*editor.View{nv}, editor.Ring[at:]...)...)
    res := ""
    if !editor.Noprof && !np {
        // ((NOSYS: the profile not from /etc/iedit)
        pn := ""
        if ns && !config.Nosys {
            config.Nosys = true
            pn = ProfileName(prof)
            config.Nosys = false
        } else {
            pn = ProfileName(prof)
        }
        res, _ = RunProfileArgs(nv, pn, orig)
    }
    if res == "QUIT" {
        RingRemove(nv)
        return editor.Succeed()
    }
    if res == "CANCEL" {
        return res, true
    }
    screen.RingSwitch = nv
    if pos.HasPos {
        setSwitchPos(nv, pos.Line, pos.Col)
    }
    return editor.Succeed()
}

// FileidQuote is file name p as a fileid operand.
func FileidQuote(p string) string {
    var o strings.Builder
    for i := 0; i < len(p); i++ {
        if strings.IndexByte(" '\"(\\", p[i]) >= 0 {
            o.WriteByte('\\')
        }
        o.WriteByte(p[i])
    }
    return o.String()
}

// ringAfter is the view in the ring after v.
func ringAfter(v *editor.View) *editor.View {
    if i := editor.RingIndex(v); i >= 0 {
        return editor.Ring[(i+1)%len(editor.Ring)]
    }
    return nil
}

// ringFindMemory is the view of the memory-only file called name.
func ringFindMemory(name string) *editor.View {
    for _, v := range editor.Ring {
        if v.Fd.Memory && v.Fname == name {
            return v
        }
    }
    return nil
}

// RingRemove removes v from the ring after QUIT or FILE; returns the view
// to go on with.
func RingRemove(v *editor.View) (*editor.View, bool) {
    editor.JournalEnd(v)
    BlockForget(v.Fd)
    i := editor.RingIndex(v)
    if i < 0 {
        for k, w := range editor.Ring {
            if w.Fd == v.Fd {
                i = k
                break
            }
        }
    }
    if i < 0 {
        i = len(editor.Ring)
    } else {
        editor.Ring = append(editor.Ring[:i:i], editor.Ring[i+1:]...)
    }
    RemoteClosed(v.Fd)     // (iedit --remote --wait: told when its files have gone)
    screen.OutClosed(v.Fd) // (SHELL -TERMINAL: its command stopped)
    if len(editor.Ring) == 0 {
        return nil, false
    }
    return editor.Ring[i%len(editor.Ring)], true
}
