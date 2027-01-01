package commands_test

// Which SET options are a view's, a file's (all its views), or the
// ring's (every file); the
// profile run for each file; what PRESERVE saves.

import (
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// twoFiles is views of two files, and another view of the first.
func twoFiles(t *testing.T) (v, sib, w *editor.View) {
    t.Helper()
    d := t.TempDir()
    testkit.WriteFile(t, d+"/a.txt", "x\n")
    testkit.WriteFile(t, d+"/b.txt", "y\n")
    v = editor.LoadFile(d+"/a.txt", false)
    w = editor.LoadFile(d+"/b.txt", false)
    sib = screen.MakeSibling(v)
    return v, sib, w
}

// PFn, PAn and ENTER, RESERVED: the file's settings -- the same in each
// of its views, and no other file's.
func TestScopeFile(t *testing.T) {
    testkit.Ut(t)
    v, sib, w := twoFiles(t)
    commands.SetPf(v, "5 top")
    testkit.Check(t, "SET PF5: the file", testkit.Pfshow(v, "PF5"), "BEFORE top")
    testkit.Check(t, "... its other views", testkit.Pfshow(sib, "PF5"), "BEFORE top")
    testkit.Check(t, "... not another file", testkit.Pfshow(w, "PF5"), "BEFORE SCHANGE 6")
    testkit.Check(t, "... QUERY PF5 there", testkit.Q(w, "pf5"), "PF5 BEFORE SCHANGE 6")
    commands.SetPa(v, "1 bottom")
    testkit.Check(t, "SET PA1: the file", testkit.Q(sib, "pa1")+" | "+testkit.Q(w, "pa1"), "PA1 BEFORE bottom | PA1 UNDEFINED")
    v.Msgs = nil
    commands.CmdExtract(v, "/pa1/")
    testkit.Check(t, "EXTRACT /PA1/", testkit.MsgOf(v), "pa1.0=2 pa1.1=BEFORE pa1.2=bottom")
    commands.SetCommand(v, "enter only top")
    testkit.Check(t, "SET ENTER: the file", testkit.Q(sib, "enter")+" | "+testkit.Q(w, "enter"), "ENTER ONLY top | ENTER UNDEFINED")
    commands.SetPf(w, "4 nullkey")
    testkit.Check(t, "a key acting without an attention: the file's", editor.LocalPf(v, "PF4")+" "+editor.LocalPf(w, "PF4"), "TABKEY NULLKEY")
    v.Cur, w.Cur = 1, 1
    testkit.Check(t, "PF5 pressed in each", testkit.Press(v, "PF5", "")+" "+testkit.Press(w, "PF5", ""), "0| 1|")
    commands.SetReserved(v, "3 red note")
    _, onSib := sib.Reserved["3"]
    _, onW := w.Reserved["3"]
    testkit.Check(t, "SET RESERVED: the file's views, not another file", onSib && !onW, true)
    commands.SetCommand(v, "recfm f")
    testkit.Check(t, "RECFM: the file", commands.MiscOf(sib, "RECFM")["RECFM"]+" "+commands.MiscOf(w, "RECFM")["RECFM"], "f ")
}

// IEDIT's own options about how a file is read, saved and journalled
// are the file's too: TABSIN, TRAILING, BACKUP, TIMECHECK, JOURNAL.
func TestScopeFileOwn(t *testing.T) {
    testkit.Ut(t)
    v, sib, w := twoFiles(t)
    for _, c := range [][3]string{
        {"tabsin on 4", "tabsin", "TABSIN ON 4 | TABSIN ON 8"},
        {"trailing remove", "trailing", "TRAILING REMOVE | TRAILING ON"},
        {"backup on .old", "backup", "BACKUP ON .old | BACKUP OFF .bak"},
        {"timecheck off", "timecheck", "TIMECHECK OFF | TIMECHECK ON"},
    } {
        if _, ok := commands.SetCommand(v, c[0]); !ok {
            t.Fatalf("SET %s: %s", c[0], testkit.MsgOf(v))
        }
        testkit.Check(t, "SET "+c[0]+": the file's views, not another file", testkit.Q(sib, c[1])+" | "+testkit.Q(w, c[1]), c[2])
    }
    commands.SetCommand(v, "journal off")
    testkit.Check(t, "SET JOURNAL OFF: the file's", v.Fd.JournalOn || sib.Fd.JournalOn || !w.Fd.JournalOn, false)
    // (PRESERVE saves a view's settings: not these)
    commands.CmdPreserve(sib, "")
    commands.SetCommand(sib, "tabsin on 2")
    commands.CmdRestore(sib, "")
    testkit.Check(t, "RESTORE leaves TABSIN alone", testkit.Q(v, "tabsin"), "TABSIN ON 2")
}

// SET KEY and KEYDEF are the file's too, as its PF keys are: what a key
// does, it does in the file it is pressed in.
func TestScopeKeys(t *testing.T) {
    testkit.Ut(t)
    v, sib, w := twoFiles(t)
    commands.SetKey(v, "c-t command top")
    commands.SetKeydef(v, "c-b ; bottom;top")
    testkit.Check(t, "SET KEY: the file", screen.KeymapOf(sib).Cmd["C-T"]+" | "+screen.KeymapOf(w).Cmd["C-T"], "top | ")
    testkit.Check(t, "SET KEYDEF: the file", screen.KeymapOf(sib).Cmd["C-B"]+" | "+screen.KeymapOf(w).Cmd["C-B"], "bottom;top | ")
    commands.SetKey(w, "tab areanext")
    testkit.Check(t, "SET KEY TAB: the file", screen.KeymapOf(v).Fn["TAB"]+" | "+screen.KeymapOf(w).Fn["TAB"], "FIELDNEXT | AREANEXT")
    testkit.Check(t, "QUERY KEY in each", testkit.Q(v, "key c-t")+" | "+testkit.Q(w, "key c-t"), "KEY C-T COMMAND top | KEY C-T (none)")
    testkit.Check(t, "a key pressed runs its file's command", testkit.Press(v, "KEY:C-T", "")+" "+utils.Itoa(w.Cur), "0| 0")
    testkit.Check(t, "the initial keys are left alone", screen.BaseKeys.Cmd["C-T"]+screen.BaseKeys.Fn["TAB"], "FIELDNEXT")
}

// COLOR and SYNONYM ON|OFF: the view's own settings -- the file's other
// views keep theirs.
func TestScopeView(t *testing.T) {
    testkit.Ut(t)
    v, sib, w := twoFiles(t)
    commands.SetColor(v, "idline red")
    testkit.Check(t, "SET COLOR: the view", editor.ColorsOf(v)["IDLINE"].Name, "RED")
    testkit.Check(t, "... not its other views", editor.ColorsOf(sib)["IDLINE"].Name, "DEFAULT")
    testkit.Check(t, "... nor other files", editor.ColorsOf(w)["IDLINE"].Name, "DEFAULT")
    testkit.Check(t, "... nor the initial colors", editor.BaseColors["IDLINE"].Name, "DEFAULT")
    testkit.Check(t, "a new view of it starts with its colors", editor.ColorsOf(screen.MakeSibling(v))["IDLINE"].Name, "RED")
    testkit.Check(t, "QUERY COLOR in each", testkit.Q(v, "color idline")+" | "+testkit.Q(w, "color idline"),
        "COLOR IDLINE   RED NONE HIGH PS0 | COLOR IDLINE   DEFAULT NONE HIGH PS0")
    editor.Synonyms = nil
    commands.SetSynonym(v, "FORWARD 1 FORWARD")
    commands.SetSynonym(v, "off")
    testkit.Check(t, "SET SYNONYM OFF: the view", testkit.Q(v, "synonym")+" | "+testkit.Q(sib, "synonym")+" | "+testkit.Q(w, "synonym"),
        "SYNONYM OFF | SYNONYM ON | SYNONYM ON")
    testkit.Check(t, "a synonym itself is the ring's", testkit.CmdName(editor.CmdLookup("f")) != "" && editor.SynonymLookup("F") != nil, true)
    editor.Synonyms = nil
}

// PREFIX SYNONYM, NONDISP and APL, ETMODE, FULLREAD, REMOTE, TEXT: one
// setting for every file being edited.
func TestScopeRing(t *testing.T) {
    testkit.Ut(t)
    v, _, w := twoFiles(t)
    commands.SetPrefix(v, "synonym L <")
    testkit.Check(t, "SET PREFIX SYNONYM: the ring's", testkit.Q(w, "prefix synonym l"), "PREFIX SYNONYM L <")
    commands.SetNondisp(v, "?")
    testkit.Check(t, "SET NONDISP: the ring's", testkit.Q(w, "nondisp"), "NONDISP ?")
    commands.SetCommand(v, "remote off")
    testkit.Check(t, "SET REMOTE: the ring's", testkit.Q(w, "remote"), "REMOTE OFF")
    commands.SetCommand(v, "image off")
    testkit.Check(t, "SET IMAGE: the view's", testkit.Q(v, "image")+" | "+testkit.Q(w, "image"), "IMAGE OFF | IMAGE ON")
}

// Each file's keys come from the profile, run for each file opened, or
// the initial ones without it.
func TestProfileEachFile(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/a.txt", "x\n")
    testkit.WriteFile(t, d+"/b.txt", "y\n")
    testkit.WriteFile(t, d+"/c.txt", "z\n")
    prof := d + "/prof"
    testkit.WriteFile(t, prof, "SET PF5 BEFORE BOTTOM\nSET COLOR IDLINE GREEN\n")
    old := editor.Ring
    t.Cleanup(func() { editor.Ring, screen.RingSwitch = old, nil })
    v := editor.LoadFile(d+"/a.txt", false)
    commands.SetPf(v, "5 top")
    editor.Ring = []*editor.View{v}
    screen.RingSwitch = nil
    editor.Command(v, "xedit "+d+"/b.txt (profile "+prof, false, "")
    b := screen.RingSwitch
    if b == nil {
        t.Fatal("b.txt not opened")
    }
    testkit.Check(t, "a file opened: the profile's keys", testkit.Pfshow(b, "PF5"), "BEFORE BOTTOM")
    testkit.Check(t, "... and colors", editor.ColorsOf(b)["IDLINE"].Name, "GREEN")
    testkit.Check(t, "... the first file keeps its own", testkit.Pfshow(v, "PF5")+" "+editor.ColorsOf(v)["IDLINE"].Name, "BEFORE top DEFAULT")
    screen.RingSwitch = nil
    editor.Command(v, "xedit "+d+"/c.txt (noprofile", false, "")
    c := screen.RingSwitch
    if c == nil {
        t.Fatal("c.txt not opened")
    }
    testkit.Check(t, "no profile: XEDIT's initial keys", testkit.Pfshow(c, "PF5"), "BEFORE SCHANGE 6")
}

// PRESERVE saves COLOR, SYNONYM, HEX, MASK, ... but
// not MSGLINE or NONDISP.
func TestPreserveList(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    commands.CmdPreserve(v, "")
    for _, c := range []string{"color idline red", "synonym off", "hex on", "mask immed xx", "autosave 5",
        "tabline on 4", "tofeof off", "colptr off", "lastlorc /q/", "cmdline top", "msgline on 3",
        "nondisp ?", "image off"} {
        if _, ok := commands.SetCommand(v, c); !ok {
            t.Fatalf("SET %s: %s", c, testkit.MsgOf(v))
        }
    }
    commands.CmdRestore(v, "")
    for _, c := range [][2]string{{"color idline", "COLOR IDLINE   DEFAULT NONE HIGH PS0"}, {"synonym", "SYNONYM ON"},
        {"hex", "HEX OFF"}, {"mask", "MASK "}, {"autosave", "AUTOSAVE OFF"}, {"tabline", "TABLINE OFF -3"},
        {"tofeof", "TOFEOF ON"}, {"colptr", "COLPTR ON"}, {"cmdline", "CMDLINE ON"}, {"image", "IMAGE ON"},
        {"msgline", "MSGLINE ON 3 1"}, {"nondisp", "NONDISP ?"}} {
        testkit.Check(t, "RESTORE: QUERY "+c[0], testkit.Q(v, c[0]), c[1])
    }
    testkit.Check(t, "RESTORE: LASTLORC", v.Lastlorc, "")
}
