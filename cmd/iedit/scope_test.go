package main

// Which SET options are a view's, a file's (all its views), or the
// ring's (every file); the
// profile run for each file; what PRESERVE saves.

import (
    "testing"
)

// twoFiles is views of two files, and another view of the first.
func twoFiles(t *testing.T) (v, sib, w *View) {
    t.Helper()
    d := t.TempDir()
    writeFile(t, d+"/a.txt", "x\n")
    writeFile(t, d+"/b.txt", "y\n")
    v = loadFile(d+"/a.txt", false)
    w = loadFile(d+"/b.txt", false)
    sib = makeSibling(v)
    return v, sib, w
}

// PFn, PAn and ENTER, RESERVED: the file's settings -- the same in each
// of its views, and no other file's.
func TestScopeFile(t *testing.T) {
    ut(t)
    v, sib, w := twoFiles(t)
    setPf(v, "5 top")
    check(t, "SET PF5: the file", pfshow(v, "PF5"), "BEFORE top")
    check(t, "... its other views", pfshow(sib, "PF5"), "BEFORE top")
    check(t, "... not another file", pfshow(w, "PF5"), "BEFORE SCHANGE 6")
    check(t, "... QUERY PF5 there", q(w, "pf5"), "PF5 BEFORE SCHANGE 6")
    setPa(v, "1 bottom")
    check(t, "SET PA1: the file", q(sib, "pa1")+" | "+q(w, "pa1"), "PA1 BEFORE bottom | PA1 UNDEFINED")
    v.msgs = nil
    cmdExtract(v, "/pa1/")
    check(t, "EXTRACT /PA1/", msgOf(v), "pa1.0=2 pa1.1=BEFORE pa1.2=bottom")
    setCommand(v, "enter only top")
    check(t, "SET ENTER: the file", q(sib, "enter")+" | "+q(w, "enter"), "ENTER ONLY top | ENTER UNDEFINED")
    setPf(w, "4 nullkey")
    check(t, "a key acting without an attention: the file's", localPf(v, "PF4")+" "+localPf(w, "PF4"), "TABKEY NULLKEY")
    v.cur, w.cur = 1, 1
    check(t, "PF5 pressed in each", press(v, "PF5", "")+" "+press(w, "PF5", ""), "0| 1|")
    setReserved(v, "3 red note")
    _, onSib := sib.reserved["3"]
    _, onW := w.reserved["3"]
    check(t, "SET RESERVED: the file's views, not another file", onSib && !onW, true)
    setCommand(v, "recfm f")
    check(t, "RECFM: the file", miscOf(sib, "RECFM")["RECFM"]+" "+miscOf(w, "RECFM")["RECFM"], "f ")
}

// IEDIT's own options about how a file is read, saved and journalled
// are the file's too: TABSIN, TRAILING, BACKUP, TIMECHECK, JOURNAL.
func TestScopeFileOwn(t *testing.T) {
    ut(t)
    v, sib, w := twoFiles(t)
    for _, c := range [][3]string{
        {"tabsin on 4", "tabsin", "TABSIN ON 4 | TABSIN ON 8"},
        {"trailing remove", "trailing", "TRAILING REMOVE | TRAILING ON"},
        {"backup on .old", "backup", "BACKUP ON .old | BACKUP OFF .bak"},
        {"timecheck off", "timecheck", "TIMECHECK OFF | TIMECHECK ON"},
    } {
        if _, ok := setCommand(v, c[0]); !ok {
            t.Fatalf("SET %s: %s", c[0], msgOf(v))
        }
        check(t, "SET "+c[0]+": the file's views, not another file", q(sib, c[1])+" | "+q(w, c[1]), c[2])
    }
    setCommand(v, "journal off")
    check(t, "SET JOURNAL OFF: the file's", v.fd.journalOn || sib.fd.journalOn || !w.fd.journalOn, false)
    // (PRESERVE saves a view's settings: not these)
    cmdPreserve(sib, "")
    setCommand(sib, "tabsin on 2")
    cmdRestore(sib, "")
    check(t, "RESTORE leaves TABSIN alone", q(v, "tabsin"), "TABSIN ON 2")
}

// SET KEY and KEYDEF are the file's too, as its PF keys are: what a key
// does, it does in the file it is pressed in.
func TestScopeKeys(t *testing.T) {
    ut(t)
    v, sib, w := twoFiles(t)
    setKey(v, "c-t command top")
    setKeydef(v, "c-b ; bottom;top")
    check(t, "SET KEY: the file", keymapOf(sib).cmd["C-T"]+" | "+keymapOf(w).cmd["C-T"], "top | ")
    check(t, "SET KEYDEF: the file", keymapOf(sib).cmd["C-B"]+" | "+keymapOf(w).cmd["C-B"], "bottom;top | ")
    setKey(w, "tab areanext")
    check(t, "SET KEY TAB: the file", keymapOf(v).fn["TAB"]+" | "+keymapOf(w).fn["TAB"], "FIELDNEXT | AREANEXT")
    check(t, "QUERY KEY in each", q(v, "key c-t")+" | "+q(w, "key c-t"), "KEY C-T COMMAND top | KEY C-T (none)")
    check(t, "a key pressed runs its file's command", press(v, "KEY:C-T", "")+" "+itoa(w.cur), "0| 0")
    check(t, "the initial keys are left alone", baseKeys.cmd["C-T"]+baseKeys.fn["TAB"], "FIELDNEXT")
}

// COLOR and SYNONYM ON|OFF: the view's own settings -- the file's other
// views keep theirs.
func TestScopeView(t *testing.T) {
    ut(t)
    v, sib, w := twoFiles(t)
    setColor(v, "idline red")
    check(t, "SET COLOR: the view", colorsOf(v)["IDLINE"].name, "RED")
    check(t, "... not its other views", colorsOf(sib)["IDLINE"].name, "DEFAULT")
    check(t, "... nor other files", colorsOf(w)["IDLINE"].name, "DEFAULT")
    check(t, "... nor the initial colors", baseColors["IDLINE"].name, "DEFAULT")
    check(t, "a new view of it starts with its colors", colorsOf(makeSibling(v))["IDLINE"].name, "RED")
    check(t, "QUERY COLOR in each", q(v, "color idline")+" | "+q(w, "color idline"),
        "COLOR IDLINE   RED NONE HIGH PS0 | COLOR IDLINE   DEFAULT NONE HIGH PS0")
    synonyms = nil
    setSynonym(v, "FORWARD 1 FORWARD")
    setSynonym(v, "off")
    check(t, "SET SYNONYM OFF: the view", q(v, "synonym")+" | "+q(sib, "synonym")+" | "+q(w, "synonym"),
        "SYNONYM OFF | SYNONYM ON | SYNONYM ON")
    check(t, "a synonym itself is the ring's", cmdName(cmdLookup("f")) != "" && synonymLookup("F") != nil, true)
    synonyms = nil
}

// PREFIX SYNONYM, NONDISP and APL, ETMODE, FULLREAD, REMOTE, TEXT: one
// setting for every file being edited.
func TestScopeRing(t *testing.T) {
    ut(t)
    v, _, w := twoFiles(t)
    setPrefix(v, "synonym L <")
    check(t, "SET PREFIX SYNONYM: the ring's", q(w, "prefix synonym l"), "PREFIX SYNONYM L <")
    setNondisp(v, "?")
    check(t, "SET NONDISP: the ring's", q(w, "nondisp"), "NONDISP ?")
    setCommand(v, "remote off")
    check(t, "SET REMOTE: the ring's", q(w, "remote"), "REMOTE OFF")
    setCommand(v, "image off")
    check(t, "SET IMAGE: the view's", q(v, "image")+" | "+q(w, "image"), "IMAGE OFF | IMAGE ON")
}

// Each file's keys come from the profile, run for each file opened, or
// the initial ones without it.
func TestProfileEachFile(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/a.txt", "x\n")
    writeFile(t, d+"/b.txt", "y\n")
    writeFile(t, d+"/c.txt", "z\n")
    prof := d + "/prof"
    writeFile(t, prof, "SET PF5 BEFORE BOTTOM\nSET COLOR IDLINE GREEN\n")
    old := ring
    t.Cleanup(func() { ring, ringSwitch = old, nil })
    v := loadFile(d+"/a.txt", false)
    setPf(v, "5 top")
    ring = []*View{v}
    ringSwitch = nil
    command(v, "xedit "+d+"/b.txt (profile "+prof, false, "")
    b := ringSwitch
    if b == nil {
        t.Fatal("b.txt not opened")
    }
    check(t, "a file opened: the profile's keys", pfshow(b, "PF5"), "BEFORE BOTTOM")
    check(t, "... and colors", colorsOf(b)["IDLINE"].name, "GREEN")
    check(t, "... the first file keeps its own", pfshow(v, "PF5")+" "+colorsOf(v)["IDLINE"].name, "BEFORE top DEFAULT")
    ringSwitch = nil
    command(v, "xedit "+d+"/c.txt (noprofile", false, "")
    c := ringSwitch
    if c == nil {
        t.Fatal("c.txt not opened")
    }
    check(t, "no profile: XEDIT's initial keys", pfshow(c, "PF5"), "BEFORE SCHANGE 6")
}

// PRESERVE saves COLOR, SYNONYM, HEX, MASK, ... but
// not MSGLINE or NONDISP.
func TestPreserveList(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    cmdPreserve(v, "")
    for _, c := range []string{"color idline red", "synonym off", "hex on", "mask immed xx", "autosave 5",
        "tabline on 4", "tofeof off", "colptr off", "lastlorc /q/", "cmdline top", "msgline on 3",
        "nondisp ?", "image off"} {
        if _, ok := setCommand(v, c); !ok {
            t.Fatalf("SET %s: %s", c, msgOf(v))
        }
    }
    cmdRestore(v, "")
    for _, c := range [][2]string{{"color idline", "COLOR IDLINE   DEFAULT NONE HIGH PS0"}, {"synonym", "SYNONYM ON"},
        {"hex", "HEX OFF"}, {"mask", "MASK "}, {"autosave", "AUTOSAVE OFF"}, {"tabline", "TABLINE OFF -3"},
        {"tofeof", "TOFEOF ON"}, {"colptr", "COLPTR ON"}, {"cmdline", "CMDLINE ON"}, {"image", "IMAGE ON"},
        {"msgline", "MSGLINE ON 3 1"}, {"nondisp", "NONDISP ?"}} {
        check(t, "RESTORE: QUERY "+c[0], q(v, c[0]), c[1])
    }
    check(t, "RESTORE: LASTLORC", v.lastlorc, "")
}
