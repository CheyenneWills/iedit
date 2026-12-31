// Commands and settings about the file: SET FNAME, FTYPE, FMODE,
// BFSLINE, STREAM and FILLER, SET CURDIR, SET READONLY, RELOAD and
// JOURNAL.

package commands

import (
    "os"
    "path/filepath"
    "strings"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// SetCurdir: SET CURDIR dir|~|- -- the editor's current directory (see the
// top of the file).
func SetCurdir(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    d, ok := editor.FileidArg(sc)
    if !ok {
        return editor.NoCloseQuote(v)
    }
    // (a quoted name is all there is: "/tmp" junk is not a directory)
    sc.Blanks()
    if !sc.AtEnd() {
        return editor.BadOperand(v, sc.TabEnd())
    }
    if d == "" {
        return editor.MissingOperand(v)
    }
    old, err := os.Getwd()
    if err != nil {
        return editor.EmsgUTF8(v, "The current directory is not known: "+err.Error())
    }
    if d == "-" {
        if editor.CurdirPrev == "" {
            return editor.Emsg(v, "No directory before this one")
        }
        d = editor.CurdirPrev
    } else {
        d = editor.TypedName(v, d)
    }
    // (the names of the files being edited, absolute while the
    // directory changes)
    abs := map[*editor.View]string{}
    for _, w := range editor.Ring {
        for _, x := range w.Fd.Views {
            if x.Fd.Memory {
                continue
            }
            if a, err := filepath.Abs(x.Fname); err == nil {
                abs[x] = a
            }
        }
    }
    if err := os.Chdir(d); err != nil {
        return editor.EmsgUTF8(v, "Directory not changed: "+editor.ChdirWhy(d, err))
    }
    now, err := os.Getwd()
    if err != nil {
        now = d
    }
    for x, a := range abs {
        if r, err := filepath.Rel(now, a); err == nil && r != ".." && !strings.HasPrefix(r, "../") {
            x.Fname = r
        } else {
            x.Fname = a
        }
    }
    if old != now {
        editor.CurdirPrev = old
    }
    // (what was worked out from the old directory)
    editor.CanonCache = map[string]string{}
    editor.Watcher.PathCache = map[string]editor.FsPaths{}
    editor.Remote.Start = now
    return editor.Succeed()
}

func QCurdir(v *editor.View, a string) (*editor.QRes, bool) {
    d, err := os.Getwd()
    if err != nil {
        d = "?"
    }
    return editor.Qr("CURDIR", d)
}

// SetFname: FName fn -- the file's new name (its extension kept).
func SetFname(v *editor.View, s string) (string, bool) {
    n := utils.TrimBoth(s)
    if n == "" {
        return editor.MissingOperand(v)
    }
    if strings.ContainsAny(n, "/\x00") {
        return editor.BadOperand(v, n)
    }
    mode, _, typ := editor.FileParts(v.Fname)
    return editor.RenameFile(v, editor.FilePath(mode, editor.TypedName(v, n), typ))
}

// SetFtype: FType ft -- the file's new extension.
func SetFtype(v *editor.View, s string) (string, bool) {
    t := utils.TrimBoth(s)
    if t == "" {
        return editor.MissingOperand(v)
    }
    if strings.ContainsAny(t, "/\x00") {
        return editor.BadOperand(v, t)
    }
    mode, name, _ := editor.FileParts(v.Fname)
    return editor.RenameFile(v, editor.FilePath(mode, name, editor.TypedName(v, t)))
}

// SetFmode: FMode directory -- the directory the file is to go in.
func SetFmode(v *editor.View, s string) (string, bool) {
    d := utils.TrimBoth(s)
    if d == "" {
        return editor.MissingOperand(v)
    }
    d = config.HomePath(editor.TypedName(v, d))
    if !config.IsDir(d) {
        return editor.EmsgUTF8(v, "No such directory: "+d)
    }
    if !strings.HasSuffix(d, "/") {
        d += "/"
    }
    _, name, typ := editor.FileParts(v.Fname)
    return editor.RenameFile(v, editor.FilePath(d, name, typ))
}

// SetBfsline: BFSline NL|CRLF|CRNL|/string/ -- what ends the file's lines
// when it is written: LF, CR LF, or one or two characters given (as
// /x'0D'/ in hexadecimal).
func SetBfsline(v *editor.View, s string) (string, bool) {
    a := utils.TrimBoth(s)
    switch utils.Upper(a) {
    case "":
        return editor.MissingOperand(v)
    case "NL":
        v.Fd.Eol = "\n"
    case "CRLF", "CRNL":
        v.Fd.Eol = "\r\n"
    default:
        if len(a) < 3 || a[0] != '/' || a[len(a)-1] != '/' {
            return editor.BadOperand(v, a)
        }
        e, ok := a[1:len(a)-1], true
        if h := e; len(h) > 3 && (h[0] == 'x' || h[0] == 'X') && h[1] == '\'' && h[len(h)-1] == '\'' {
            e, ok = editor.HexDecode(h[2 : len(h)-1])
        }
        if !ok || len(e) < 1 || len(e) > 2 || strings.Contains(e, "/") {
            return editor.BadOperand(v, a)
        }
        v.Fd.Eol = e
    }
    return editor.Succeed()
}

func QBfsline(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("BFSLINE", editor.EolName(v.Fd.Eol))
}

// SetStream: STReam ON|OFF -- whether a column target's string is looked
// for past the current line, to the end (or top) of the file.
func SetStream(v *editor.View, s string) (string, bool) { return editor.SetOnoff(v, s, &v.Stream, 0) }

func QStream(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("STREAM", editor.OnOff(v.Stream))
}

// SetFiller: FILler c -- what EXPAND puts for a tab's blanks (with HEX
// ON, x'nn' too).
func SetFiller(v *editor.View, s string) (string, bool) {
    a := s
    if utils.TrimBoth(a) != "" {
        a = utils.TrimBoth(a)
    }
    if a == "" {
        a = " " // (no operand: a blank)
    }
    c, ok := editor.HexOperand(a)
    if !ok || len(c) != 1 {
        return editor.BadOperand(v, a)
    }
    v.Filler = c
    return editor.Succeed()
}

func QFiller(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("FILLER", editor.ToUTF8(v, v.Filler))
}

// CmdJournal: JOURNAL [STATUS] | RECOVER | DISCARD | ON | OFF | LIST |
// CLEAN [days|*].
func CmdJournal(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    a := "STATUS"
    if len(w) > 0 {
        a = utils.Upper(w[0])
    }
    if utils.Abbrev(a, "CLEAN", 1) && len(w) <= 2 {
        d := ""
        if len(w) == 2 {
            d = w[1]
        }
        return editor.JournalClean(v, d)
    }
    if len(w) > 1 {
        return editor.BadOperand(v, w[1])
    }
    if utils.Abbrev(a, "LIST", 1) {
        return editor.JournalList(v)
    }
    if a == "ON" || a == "OFF" {
        return SetJournal(v, s)
    }
    j, ok := editor.JournalOf(v)
    if !ok {
        return editor.Emsg(v, "No journal directory")
    }
    if utils.Abbrev(a, "STATUS", 1) {
        m := "JOURNAL " + editor.OnOff(v.Fd.JournalOn)
        if j.Off {
            m += " (another editor has the file)"
        }
        m += ": " + j.Path
        if j.Recover != "" {
            m += "; an earlier session's changes can be recovered"
        }
        editor.MsgUTF8(v, m)
        return editor.Succeed()
    }
    if !utils.Abbrev(a, "DISCARD", 1) && !utils.Abbrev(a, "RECOVER", 1) {
        return editor.BadOperand(v, s)
    }
    if j.Recover == "" {
        return editor.Emsg(v, "Nothing to recover")
    }
    if utils.Abbrev(a, "DISCARD", 1) {
        os.Remove(j.Recover)
        editor.Msg(v, "The earlier session's changes are forgotten")
        editor.JournalOffer(v, j) // (another's, if more were kept)
        return editor.Succeed()
    }
    if utils.Abbrev(a, "RECOVER", 1) {
        return editor.JournalRecover(v, j)
    }
    return editor.BadOperand(v, s)
}

// SetJournal: JOURNAL ON|OFF.
func SetJournal(v *editor.View, s string) (string, bool) {
    if _, ok := editor.SetOnoff(v, s, &v.Fd.JournalOn, 0); !ok {
        return editor.Failed()
    }
    if !v.Fd.JournalOn {
        editor.JournalEnd(v)
        // (changes not saved: the journal begun again begins with the
        // whole text, not changes to a file on disk without them)
        if j := v.Fd.Journal; j != nil && (v.Fd.Alt > 0 || v.Fd.Upos > 0) {
            j.Gap = true
        }
    }
    return editor.Succeed()
}

func QJournal(v *editor.View, a string) (*editor.QRes, bool) {
    p := "(none)"
    if v.Fd.Journal != nil {
        p = v.Fd.Journal.Path
    }
    return editor.Qr("JOURNAL", editor.OnOff(v.Fd.JournalOn), p)
}

func SetReadonly(v *editor.View, s string) (string, bool) {
    return editor.SetOnoff(v, s, &v.Fd.Readonly, 0)
}

func QReadonly(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("READONLY", editor.OnOff(v.Fd.Readonly))
}

// CmdReload: RELOAD [FORCE].
func CmdReload(v *editor.View, s string) (string, bool) {
    force := false
    switch w := utils.Upper(utils.TrimBoth(s)); {
    case w == "":
    case utils.Abbrev(w, "FORCE", 1):
        force = true
    default:
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    if v.Fd.Memory {
        return editor.Emsg(v, "This file is only in memory: there is nothing to read again")
    }
    if v.Fd.Alt > 0 && !force {
        return editor.Emsg(v, "File has been changed; type RELOAD FORCE to read it again anyway")
    }
    raws, noeol, ok := editor.ReadLines(v.Fname)
    if !ok {
        return editor.EmsgUTF8(v, "Cannot read '"+v.Fname+"'"+editor.LastErrText)
    }
    raws, eol, noeol := editor.LineEnds(raws, noeol)
    fd := v.Fd
    // (a read-only file is read again all the same: that is not a change
    // to its text)
    if fd.Readonly {
        fd.Readonly = false
        defer func() { fd.Readonly = true }()
    }

    // the lines as the editor holds them: in the file's character set
    // as it is, if the file is still of that kind and every line fits it
    // without loss
    var nw []string
    same := editor.CodecFor(raws).Kind == v.Codec.Kind
    // (byte FF in it now, with TABSIN on: as when the file is first read,
    // a character -- TABSIN OFF -- not a tab's filler to drop)
    if same && v.Codec.Kind != "UTF8" && fd.Tabsin != 0 && strings.Contains(strings.Join(raws, ""), editor.TAB_FILL) {
        same = false
    }
    if same {
        nw, same = editor.ReloadDecode(v, v.Codec, raws)
    }
    if !same {
        c := editor.CodecFor(raws)
        if c.Kind != "UTF8" && strings.Contains(strings.Join(raws, ""), editor.TAB_FILL) {
            fd.Tabsin = 0
        }
        c.Ff = fd.Tabsin == 0
        for _, w := range fd.Views {
            w.Codec = c
        }
        nw, _ = editor.ReloadDecode(v, c, raws)
    }

    // (where each view of the file was, kept as far as the file reaches)
    cur := map[*editor.View]int{}
    for _, w := range fd.Views {
        cur[w] = w.Cur
    }
    step := v.Step
    if !same {
        // (not an undo step: the old lines are in the old character set)
        v.Step = nil
    }
    if n := v.Nl(); n > 0 {
        editor.DeleteLines(v, 1, n)
    }
    if len(nw) > 0 {
        editor.InsertLines(v, 0, nw, nil)
    }
    v.Step = step
    for w, c := range cur {
        w.Cur = utils.Imin(c, v.Nl())
    }
    fd.Eol, fd.Noeol = eol, noeol
    fd.Noread = false
    if !same {
        fd.Undo, fd.Redo = nil, nil
        fd.Stepalt = map[*editor.Step]int{}
        fd.Upos, fd.Savepos = 0, 0
    }
    editor.Saved(v, v.Fname)
    fd.DiskNoted = ""
    editor.GitChanged(v)
    editor.MsgUTF8(v, "'"+v.Fname+"' read again: "+utils.Itoa(len(nw))+" line(s)")
    if !same {
        editor.Msg(v, "Its characters are not as they were: UNDO cannot take this back")
        switch v.Codec.Kind {
        case "LATIN1":
            editor.Msg(v, "Not UTF-8: shown as Latin-1")
        case "BYTES":
            editor.Msg(v, "More than 127 different non-ASCII characters: they are shown as "+editor.NondispChar)
        }
    }
    return editor.Succeed()
}
