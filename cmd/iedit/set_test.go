package main

// Unit tests of SET options from the profile, of saving files, and of
// the defaults profile -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "os"
    "strings"
    "syscall"
    "testing"
)

func TestProfileSet(t *testing.T) {
    ut(t)
    v := aview(t, []string{"one two three", "four", "five"})
    ok1 := func(desc string, r string, ok bool, want any) {
        t.Helper()
        if !ok {
            t.Errorf("%s: failed: %s", desc, msgOf(v))
            return
        }
        check(t, desc, r, want)
    }
    bad := func(desc string, ok bool, want string) { t.Helper(); check(t, desc, lastMsg(v, ok), want) }
    _, ok := setCommand(v, "curline on 2")
    ok1("curline on 2", v.curline, ok, "2")
    _, ok = setCurline(v, "m+3")
    ok1("curline m+3", v.curline, ok, "M+3")
    _, ok = setCurline(v, "x")
    bad("curline bad", ok, "Invalid operand: x")
    _, ok = setMsgline(v, "ON 2 7 OVERLAY")
    ok1("msgline on 2 7 overlay", fmt.Sprint(v.msgline, v.msgoverlay), ok, "7 true")
    _, ok = setMsgline(v, "2 3")
    ok1("msgline 2 3", fmt.Sprint(v.msgline, v.msgoverlay), ok, "3 false")
    _, ok = setMsgline(v, "on 5")
    ok1("msgline on 5 (one row)", q(v, "msgl"), ok, "MSGLINE ON 5 1")
    _, ok = setMsgline(v, "-3 2 o")
    ok1("msgline -3 2 o", q(v, "msgl"), ok, "MSGLINE ON -3 2 OVERLAY")
    _, ok = setMsgline(v, "on m+2 3")
    ok1("msgline m+2 3", q(v, "msgl"), ok, "MSGLINE ON M+2 3")
    _, ok = setMsgline(v, "off")
    ok1("msgline off", q(v, "msgl"), ok, "MSGLINE OFF M+2 3")
    _, ok = setMsgline(v, "on x")
    bad("msgline bad row", ok, "Invalid operand: X")
    setMsgline(v, "on 2 2")
    setMsgmode(v, "off")
    check(t, "msgmode off", v.msgmode, false)
    setMsgmode(v, "on long")
    _, ok = setNondisp(v, "?")
    ok1("nondisp", nondispChar, ok, "?")
    _, ok = setTabs(v, "1 5 10 50")
    ok1("tabs", itoa(v.tabs[2]), ok, "10")
    _, ok = setTabs(v, "1 5 3")
    bad("tabs not ascending", ok, "Invalid operand: 3")
    _, ok = setLinend(v, "on `")
    ok1("linend on `", v.linend, ok, "`")
    _, ok = setLinend(v, "off")
    ok1("linend off", v.linend, ok, "")
    _, ok = setLinend(v, "on")
    ok1("linend on", v.linend, ok, "#")
    _, ok = setTrunc(v, "71")
    ok1("trunc 71", itoa(v.trunc), ok, "71")
    _, ok = setTrunc(v, "*")
    ok1("trunc *", itoa(v.trunc), ok, "0")
    _, ok = setSpill(v, "word")
    ok1("spill word", v.spill, ok, "WORD")
    col := func(s string) string { _, ok := setColor(v, s); return fmt.Sprint(ok) }
    attr := func(area string, prot bool) string { return colorAttr(colorsOf(v)[area], prot) }
    check(t, "color id blue", col("id blue")+" "+colorsOf(v)["IDLINE"].name, "true BLUE")
    check(t, "color arrow blue rev", col("arrow blue rev")+" "+colorsOf(v)["ARROW"].name+colorsOf(v)["ARROW"].ext, "true BLUEREVVIDEO")
    check(t, "color keeps what is not given", col("arrow high")+" "+colorsOf(v)["ARROW"].name+fmt.Sprint(colorsOf(v)["ARROW"].high), "true BLUEtrue")
    check(t, "color curline yellow", col("CURLINE YELLOW")+" "+attr("CURLINE", false), "true 1;33")
    _, ok = setColor(v, "frob red")
    bad("color bad area", ok, "Invalid operand: FROB")
    _, ok = setColor(v, "id plaid")
    bad("color bad color", ok, "Invalid operand: plaid")
    // extended colors
    for _, c := range [][4]string{
        {"color fg ON bg", "filearea yellow on blue", "FILEAREA", "33;44"},
        {"color ON bg keeps fg", "filearea on cyan", "FILEAREA", "33;46"},
        {"color ON DEFAULT", "filearea on default", "FILEAREA", "33"},
        {"color new names", "id black on white", "IDLINE+", "1;30;47"},
        {"color magenta brown", "id mag on bro", "IDLINE+", "1;35;43"},
        {"color gray", "id gray on gray", "IDLINE+", "1;90;100"},
        {"color n", "id 208 on 017", "IDLINE+", "1;38;5;208;48;5;17"},
        {"color RGB:rrggbb", "id rgb:ff8000 on RGB:000080", "IDLINE+", "1;38;2;255;128;0;48;2;0;0;128"},
    } {
        area, prot := strings.CutSuffix(c[2], "+")
        check(t, c[0], col(c[1])+" "+attr(area, prot), "true "+c[3])
    }
    check(t, "color GRE is GREEN", col("id gre")+" "+colorsOf(v)["IDLINE"].name, "true GREEN")
    col("id rgb:ff8000 on RGB:000080")
    _, ok = setColor(v, "id 256")
    bad("color 256 bad", ok, "Invalid operand: 256")
    _, ok = setColor(v, "id rgb:12345")
    bad("color RGB: bad", ok, "Invalid operand: rgb:12345")
    check(t, "Q COLOR RGB", q(v, "color id"), "COLOR IDLINE   RGB:FF8000 ON RGB:000080 NONE HIGH PS0")
    _, ok = setReserved(v, "3 red 1 of 3")
    ok1("reserved: no color numbers", v.reserved["3"].text, ok, "1 of 3")
    check(t, "color bright", col("id red on default nohigh bright")+" "+attr("IDLINE", true), "true 1;31")
    check(t, "color bold rev", col("id nobold bold rev")+" "+attr("IDLINE", true), "true 1;31;7")
    check(t, "color DEFAULT with bg", col("prefix default on blue")+" "+attr("PREFIX", false), "true 32;44")
    _, ok = setColor(v, "id on")
    bad("color ON alone", ok, "Invalid operand: on")
    check(t, "color new areas", col("ctofeof red")+col("div on blue")+col("gap on blue")+col("highlight red")+
        col("cblock red")+" "+colorsOf(v)["DIVIDER"].bg+colorsOf(v)["GAP"].bg, "truetruetruetruetrue BLUEBLUE")
    check(t, "Q COLOR with bg", q(v, "color prefix"), "COLOR PREFIX   DEFAULT ON BLUE NONE NOHIGH PS0")
    _, ok = setReserved(v, "3 red on white Hello")
    ok1("reserved color on bg", colorAttr(v.reserved["3"].c, true)+" "+v.reserved["3"].text, ok, "31;47 Hello")
    for _, k := range []string{"CTOFEOF", "DIVIDER", "GAP", "HIGHLIGHT", "CBLOCK"} {
        delete(colorsOf(v), k)
    }
    _, ok = setReserved(v, "M High *____+|____")
    ok1("reserved", v.reserved["M"].text+" "+fmt.Sprint(v.reserved["M"].c.high), ok, "*____+|____ true")
    _, ok = setReserved(v, "m off")
    _, has := v.reserved["M"]
    ok1("reserved off", fmt.Sprint(has), ok, "false")
    _, ok = setCommand(v, "remote on")
    ok1("no-effect option (the ring's, as in XEDIT)", ringMisc["REMOTE"], ok, "ON")
    _, ok = command(v, "SERIAL ALL 10000 10000", false, "")
    ok1("implicit no-effect", v.misc["SERIAL"], ok, "ALL 10000 10000")
    // SYNONYM
    synonyms = nil
    _, ok = setSynonym(v, "FORWARD 1 FORWARD")
    s := synonymLookup("FORWARD")
    ok1("synonym", fmt.Sprint(s != nil && s.min == 1), ok, "true")
    cmd := func(desc, c string, cur int, want any) {
        t.Helper()
        v.cur = cur
        _, ok := command(v, c, false, "")
        ok1(desc, itoa(v.cur), ok, fmt.Sprint(want))
    }
    cmd("synonym F is FORWARD (not FIND)", "f", 1, 4)
    setSynonym(v, "TOEND 3 BOTTOM")
    cmd("synonym to another command", "toe", 1, 3)
    // (the Icon test had LINEND / -- which splits c/one/1/ too, so the
    // command failed, and the check was skipped)
    setSynonym(v, "LINEND # TWO :1#c/one/1/")
    v.cur = 3
    _, ok = command(v, "two", false, "")
    ok1("synonym with LINEND", v.lt(1), ok, "1 two three")
    setSynonym(v, "UP2 3 UP")
    cmd("synonym operands added", "up2 2", 3, 1)
    cmd("COMMAND bypasses synonyms", "command f four", 1, 2)
    setSynonym(v, "off")
    cmd("SYNONYM OFF", "f five", 1, 3)
    v.synonymOff = false
    synonyms = nil
    // LINEND on the command line
    v = aview(t, []string{"a", "b", "c"})
    v.linend = "#"
    _, ok = runCmdline(v, ":1#c/a/A/#:3")
    ok1("LINEND splits", v.lt(1)+itoa(v.cur), ok, "A3")
    check(t, "LINEND: remembered whole", v.fd.history[0], ":1#c/a/A/#:3")
    v.linend = ""
    // with LINEND OFF, :1#:2 is LOCATE :1 with the subcommand #:2
    _, ok = runCmdline(v, ":1#:2")
    bad("LINEND OFF", ok, "Unknown command: #:2")
    // PRESERVE / RESTORE
    v = aview(t, []string{"a"})
    cmdPreserve(v, "")
    setZone(v, "3 9")
    setCase(v, "m i")
    v.tabs = []int{1, 2}
    cmdRestore(v, "")
    check(t, "RESTORE", fmt.Sprint(v.zoneL, v.caseIgnore, len(v.tabs)), "1 false 25")
    // TRUNC and SPILL with CHANGE
    v = aview(t, []string{"aaa bbb ccc"})
    v.trunc = 10
    chg(v, "/a/AAAA/")
    check(t, "TRUNC: text past it lost", v.lt(1)+" "+msgOf(v), "AAAAaa bbb Truncated")
    v = aview(t, []string{"aaa bbb ccc", "next"})
    v.trunc, v.spill = 10, "ON"
    chg(v, "/a/AAAA/")
    check(t, "SPILL ON", joined(v), "AAAAaa bbb|ccc|next")
    v = aview(t, []string{"aaa bbb ccc", "next"})
    v.trunc, v.spill = 12, "WORD"
    chg(v, "/a/AAAA/ * *")
    check(t, "SPILL WORD", joined(v), "AAAAAAAAAAAA|bbb ccc|next")
    v = aview(t, []string{"abc", "defgh"})
    v.trunc = 6
    cmdJoin(v, "")
    check(t, "JOIN past TRUNC spills (never truncates)", joined(v), "abc de|fgh")
    _, ok = command(v, "macro pput", false, "")
    bad("MACRO", ok, "Macro not found: pput")
}

func fileText(name string) string {
    b, err := os.ReadFile(name)
    if err != nil {
        return "(missing)"
    }
    return string(b)
}

// saveText saves v (to its own file): the file's text, or the message.
func saveText(v *View, name string) string {
    if _, ok := saveFile(v, ""); !ok {
        return msgOf(v)
    }
    return fileText(name)
}

// otherGroup is a group we are in other than our own, or -1.
func otherGroup() int {
    gs, _ := os.Getgroups()
    for _, g := range gs {
        if g != os.Getegid() {
            return g
        }
    }
    return -1
}

func TestSave(t *testing.T) {
    ut(t)
    d := t.TempDir() + "/"
    // permissions kept, no temporary file left
    os.WriteFile(d+"a.txt", []byte("one\ntwo\n"), 0o640)
    os.Chmod(d+"a.txt", 0o640)
    v := loadFile(d+"a.txt", false)
    replaceLine(v, 1, "ONE")
    check(t, "save", saveText(v, d+"a.txt"), "ONE\ntwo\n")
    fi, _ := os.Stat(d + "a.txt")
    check(t, "save keeps the mode", fi.Mode().String(), "-rw-r-----")
    ents, _ := os.ReadDir(d)
    var tmp []string
    for _, e := range ents {
        if strings.HasPrefix(e.Name(), ".~") {
            tmp = append(tmp, e.Name())
        }
    }
    check(t, "no temporary file left", strings.Join(tmp, " "), "")
    // through a symbolic link: the file it names is written, the link stays
    os.Symlink("a.txt", d+"link.txt")
    v = loadFile(d+"link.txt", false)
    replaceLine(v, 2, "TWO")
    saveFile(v, "")
    check(t, "save through a symlink", fileText(d+"a.txt"), "ONE\nTWO\n")
    li, _ := os.Lstat(d + "link.txt")
    check(t, "the symlink stays a link", li.Mode()&os.ModeSymlink != 0, true)
    // a hard link: written in place, so both names see it
    os.Link(d+"a.txt", d+"hard.txt")
    v = loadFile(d+"a.txt", false)
    replaceLine(v, 1, "one again")
    saveFile(v, "")
    check(t, "hard link: written in place", fileText(d+"hard.txt"), "one again\nTWO\n")
    // BACKUP: the file as first read, once
    os.WriteFile(d+"b.txt", []byte("original\n"), 0o644)
    v = loadFile(d+"b.txt", false)
    setBackup(v, "on")
    replaceLine(v, 1, "first")
    saveFile(v, "")
    replaceLine(v, 1, "second")
    saveFile(v, "")
    check(t, "backup holds the file as read", fileText(d+"b.txt.bak"), "original\n")
    check(t, "and the file is saved", fileText(d+"b.txt"), "second\n")
    // TIMECHECK: refuse once if the file changed on disk, then overwrite
    os.WriteFile(d+"c.txt", []byte("mine\n"), 0o644)
    v = loadFile(d+"c.txt", false)
    os.WriteFile(d+"c.txt", []byte("someone else's change\n"), 0o644)
    replaceLine(v, 1, "mine, changed")
    check(t, "timecheck refuses", saveText(v, d+"c.txt"),
        "'"+d+"c.txt' has changed on disk since it was read; save again to overwrite it")
    check(t, "the other change is still there", fileText(d+"c.txt"), "someone else's change\n")
    check(t, "save again overwrites", saveText(v, d+"c.txt"), "mine, changed\n")
    replaceLine(v, 1, "x")
    check(t, "after saving there is no complaint", saveText(v, d+"c.txt"), "x\n")
    v.fd.timecheck = false
    os.WriteFile(d+"c.txt", []byte("changed again\n"), 0o644)
    check(t, "timecheck off", saveText(v, d+"c.txt"), "x\n")
    // SAVE to another file that exists: refused; SSAVE overwrites
    os.WriteFile(d+"other.txt", []byte("keep me\n"), 0o644)
    v.msgs = nil
    _, ok := cmdSave(v, d+"other.txt", false)
    check(t, "SAVE over another file", lastMsg(v, ok), "'"+d+"other.txt' already exists; use FFILE or SSAVE")
    cmdSsave(v, d+"other.txt")
    check(t, "SSAVE", fileText(d+"other.txt"), "x\n")
    cmdSave(v, d+"new.txt", false)
    check(t, "SAVE to a new name", fileText(d+"new.txt"), "x\n")
    // someone else's file is written in place (a new file would be ours)
    st, _ := fileStat("/etc/passwd")
    check(t, "someone else's file: in place", saveInPlace(st), true)
    st, _ = fileStat(d + "c.txt")
    check(t, "one's own file: renamed", saveInPlace(st), false)
    // its group is kept: given to the new file (for any group of ours),
    // and still renamed into place (a new inode)
    if g := otherGroup(); g >= 0 {
        os.WriteFile(d+"g.txt", []byte("group\n"), 0o644)
        os.Chown(d+"g.txt", os.Geteuid(), g)
        ino := func() uint64 {
            fi, _ := os.Stat(d + "g.txt")
            return fi.Sys().(*syscall.Stat_t).Ino
        }
        before := ino()
        v = loadFile(d+"g.txt", false)
        replaceLine(v, 1, "group kept")
        saveFile(v, "")
        fi, _ := os.Stat(d + "g.txt")
        check(t, "save keeps the group", fi.Sys().(*syscall.Stat_t).Gid, g)
        check(t, "and still renames", ino() != before, true)
    }
    // tabs and UTF-8 come back exactly
    os.WriteFile(d+"t.txt", []byte("\tcaf\xC3\xA9\tx\n"), 0o644)
    v = loadFile(d+"t.txt", false)
    replaceLine(v, 1, v.lt(1)+"!")
    saveFile(v, "")
    check(t, "tabs and UTF-8 round trip", fileText(d+"t.txt"), "\tcaf\xC3\xA9\tx!\n")
}

// docs/profile.sample sets everything as the editor has it to begin
// with: it runs without a message, and STATUS is the same after it.
func TestDefaultsProfile(t *testing.T) {
    ut(t)
    scrKeysInit()
    scr.mouse = true
    v := aview(t, []string{"a", "b"})
    w := aview(t, []string{"a", "b"})
    before := statusLines(v)
    w.msgs = nil
    screensInit(w)
    runProfile(w, "docs/profile.sample")
    check(t, "the defaults profile runs cleanly", strings.Join(w.msgs, " | "), "")
    sa, sb := map[string]bool{}, map[string]bool{}
    after := statusLines(w)
    for _, x := range before {
        sa[x] = true
    }
    for _, x := range after {
        sb[x] = true
    }
    var diff []string
    for _, x := range before {
        if !sb[x] {
            diff = append(diff, "< "+x)
        }
    }
    for _, x := range after {
        if !sa[x] {
            diff = append(diff, "> "+x)
        }
    }
    check(t, "the defaults profile changes nothing in STATUS", strings.Join(diff, " | "), "")
    scr.aidkeys, scr.keyfunc, scr.keycmd, scr.mouse, screens, baseKeys = nil, nil, nil, false, nil, nil
}
