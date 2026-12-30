package commands_test

// Unit tests of SET options from the profile, of saving files, and of
// the defaults profile -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "os"
    "strings"
    "syscall"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func TestProfileSet(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"one two three", "four", "five"})
    ok1 := func(desc string, r string, ok bool, want any) {
        t.Helper()
        if !ok {
            t.Errorf("%s: failed: %s", desc, testkit.MsgOf(v))
            return
        }
        testkit.Check(t, desc, r, want)
    }
    bad := func(desc string, ok bool, want string) {
        t.Helper()
        testkit.Check(t, desc, testkit.LastMsg(v, ok), want)
    }
    _, ok := commands.SetCommand(v, "curline on 2")
    ok1("curline on 2", v.Curline, ok, "2")
    _, ok = commands.SetCurline(v, "m+3")
    ok1("curline m+3", v.Curline, ok, "M+3")
    _, ok = commands.SetCurline(v, "x")
    bad("curline bad", ok, "Invalid operand: x")
    _, ok = commands.SetMsgline(v, "ON 2 7 OVERLAY")
    ok1("msgline on 2 7 overlay", fmt.Sprint(v.Msgline, v.Msgoverlay), ok, "7 true")
    _, ok = commands.SetMsgline(v, "2 3")
    ok1("msgline 2 3", fmt.Sprint(v.Msgline, v.Msgoverlay), ok, "3 false")
    _, ok = commands.SetMsgline(v, "on 5")
    ok1("msgline on 5 (one row)", testkit.Q(v, "msgl"), ok, "MSGLINE ON 5 1")
    _, ok = commands.SetMsgline(v, "-3 2 o")
    ok1("msgline -3 2 o", testkit.Q(v, "msgl"), ok, "MSGLINE ON -3 2 OVERLAY")
    _, ok = commands.SetMsgline(v, "on m+2 3")
    ok1("msgline m+2 3", testkit.Q(v, "msgl"), ok, "MSGLINE ON M+2 3")
    _, ok = commands.SetMsgline(v, "off")
    ok1("msgline off", testkit.Q(v, "msgl"), ok, "MSGLINE OFF M+2 3")
    _, ok = commands.SetMsgline(v, "on x")
    bad("msgline bad row", ok, "Invalid operand: X")
    commands.SetMsgline(v, "on 2 2")
    commands.SetMsgmode(v, "off")
    testkit.Check(t, "msgmode off", v.Msgmode, false)
    commands.SetMsgmode(v, "on long")
    _, ok = commands.SetNondisp(v, "?")
    ok1("nondisp", editor.NondispChar, ok, "?")
    _, ok = commands.SetTabs(v, "1 5 10 50")
    ok1("tabs", utils.Itoa(v.Tabs[2]), ok, "10")
    _, ok = commands.SetTabs(v, "1 5 3")
    bad("tabs not ascending", ok, "Invalid operand: 3")
    _, ok = commands.SetLinend(v, "on `")
    ok1("linend on `", v.Linend, ok, "`")
    _, ok = commands.SetLinend(v, "off")
    ok1("linend off", v.Linend, ok, "")
    _, ok = commands.SetLinend(v, "on")
    ok1("linend on", v.Linend, ok, "#")
    _, ok = commands.SetTrunc(v, "71")
    ok1("trunc 71", utils.Itoa(v.Trunc), ok, "71")
    _, ok = commands.SetTrunc(v, "*")
    ok1("trunc *", utils.Itoa(v.Trunc), ok, "0")
    _, ok = commands.SetSpill(v, "word")
    ok1("spill word", v.Spill, ok, "WORD")
    col := func(s string) string { _, ok := commands.SetColor(v, s); return fmt.Sprint(ok) }
    attr := func(area string, prot bool) string { return editor.ColorAttr(editor.ColorsOf(v)[area], prot) }
    testkit.Check(t, "color id blue", col("id blue")+" "+editor.ColorsOf(v)["IDLINE"].Name, "true BLUE")
    testkit.Check(t, "color arrow blue rev", col("arrow blue rev")+" "+editor.ColorsOf(v)["ARROW"].Name+editor.ColorsOf(v)["ARROW"].Ext, "true BLUEREVVIDEO")
    testkit.Check(t, "color keeps what is not given", col("arrow high")+" "+editor.ColorsOf(v)["ARROW"].Name+fmt.Sprint(editor.ColorsOf(v)["ARROW"].High), "true BLUEtrue")
    testkit.Check(t, "color curline yellow", col("CURLINE YELLOW")+" "+attr("CURLINE", false), "true 1;33")
    _, ok = commands.SetColor(v, "frob red")
    bad("color bad area", ok, "Invalid operand: FROB")
    _, ok = commands.SetColor(v, "id plaid")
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
        testkit.Check(t, c[0], col(c[1])+" "+attr(area, prot), "true "+c[3])
    }
    testkit.Check(t, "color GRE is GREEN", col("id gre")+" "+editor.ColorsOf(v)["IDLINE"].Name, "true GREEN")
    col("id rgb:ff8000 on RGB:000080")
    _, ok = commands.SetColor(v, "id 256")
    bad("color 256 bad", ok, "Invalid operand: 256")
    _, ok = commands.SetColor(v, "id rgb:12345")
    bad("color RGB: bad", ok, "Invalid operand: rgb:12345")
    testkit.Check(t, "Q COLOR RGB", testkit.Q(v, "color id"), "COLOR IDLINE   RGB:FF8000 ON RGB:000080 NONE HIGH PS0")
    _, ok = commands.SetReserved(v, "3 red 1 of 3")
    ok1("reserved: no color numbers", v.Reserved["3"].Text, ok, "1 of 3")
    testkit.Check(t, "color bright", col("id red on default nohigh bright")+" "+attr("IDLINE", true), "true 1;31")
    testkit.Check(t, "color bold rev", col("id nobold bold rev")+" "+attr("IDLINE", true), "true 1;31;7")
    testkit.Check(t, "color DEFAULT with bg", col("prefix default on blue")+" "+attr("PREFIX", false), "true 32;44")
    _, ok = commands.SetColor(v, "id on")
    bad("color ON alone", ok, "Invalid operand: on")
    testkit.Check(t, "color new areas", col("ctofeof red")+col("div on blue")+col("gap on blue")+col("highlight red")+
        col("cblock red")+" "+editor.ColorsOf(v)["DIVIDER"].Bg+editor.ColorsOf(v)["GAP"].Bg, "truetruetruetruetrue BLUEBLUE")
    testkit.Check(t, "Q COLOR with bg", testkit.Q(v, "color prefix"), "COLOR PREFIX   DEFAULT ON BLUE NONE NOHIGH PS0")
    _, ok = commands.SetReserved(v, "3 red on white Hello")
    ok1("reserved color on bg", editor.ColorAttr(v.Reserved["3"].C, true)+" "+v.Reserved["3"].Text, ok, "31;47 Hello")
    for _, k := range []string{"CTOFEOF", "DIVIDER", "GAP", "HIGHLIGHT", "CBLOCK"} {
        delete(editor.ColorsOf(v), k)
    }
    _, ok = commands.SetReserved(v, "M High *____+|____")
    ok1("reserved", v.Reserved["M"].Text+" "+fmt.Sprint(v.Reserved["M"].C.High), ok, "*____+|____ true")
    _, ok = commands.SetReserved(v, "m off")
    _, has := v.Reserved["M"]
    ok1("reserved off", fmt.Sprint(has), ok, "false")
    _, ok = commands.SetCommand(v, "remote on")
    ok1("no-effect option (the ring's, as in XEDIT)", commands.RingMisc["REMOTE"], ok, "ON")
    _, ok = editor.Command(v, "SERIAL ALL 10000 10000", false, "")
    ok1("implicit no-effect", v.Misc["SERIAL"], ok, "ALL 10000 10000")
    // SYNONYM
    editor.Synonyms = nil
    _, ok = commands.SetSynonym(v, "FORWARD 1 FORWARD")
    s := editor.SynonymLookup("FORWARD")
    ok1("synonym", fmt.Sprint(s != nil && s.Min == 1), ok, "true")
    cmd := func(desc, c string, cur int, want any) {
        t.Helper()
        v.Cur = cur
        _, ok := editor.Command(v, c, false, "")
        ok1(desc, utils.Itoa(v.Cur), ok, fmt.Sprint(want))
    }
    cmd("synonym F is FORWARD (not FIND)", "f", 1, 4)
    commands.SetSynonym(v, "TOEND 3 BOTTOM")
    cmd("synonym to another command", "toe", 1, 3)
    // (the Icon test had LINEND / -- which splits c/one/1/ too, so the
    // command failed, and the check was skipped)
    commands.SetSynonym(v, "LINEND # TWO :1#c/one/1/")
    v.Cur = 3
    _, ok = editor.Command(v, "two", false, "")
    ok1("synonym with LINEND", v.Lt(1), ok, "1 two three")
    commands.SetSynonym(v, "UP2 3 UP")
    cmd("synonym operands added", "up2 2", 3, 1)
    cmd("COMMAND bypasses synonyms", "command f four", 1, 2)
    commands.SetSynonym(v, "off")
    cmd("SYNONYM OFF", "f five", 1, 3)
    v.SynonymOff = false
    editor.Synonyms = nil
    // LINEND on the command line
    v = testkit.Aview(t, []string{"a", "b", "c"})
    v.Linend = "#"
    _, ok = editor.RunCmdline(v, ":1#c/a/A/#:3")
    ok1("LINEND splits", v.Lt(1)+utils.Itoa(v.Cur), ok, "A3")
    testkit.Check(t, "LINEND: remembered whole", v.Fd.History[0], ":1#c/a/A/#:3")
    v.Linend = ""
    // with LINEND OFF, :1#:2 is LOCATE :1 with the subcommand #:2
    _, ok = editor.RunCmdline(v, ":1#:2")
    bad("LINEND OFF", ok, "Unknown command: #:2")
    // PRESERVE / RESTORE
    v = testkit.Aview(t, []string{"a"})
    commands.CmdPreserve(v, "")
    commands.SetZone(v, "3 9")
    commands.SetCase(v, "m i")
    v.Tabs = []int{1, 2}
    commands.CmdRestore(v, "")
    testkit.Check(t, "RESTORE", fmt.Sprint(v.ZoneL, v.CaseIgnore, len(v.Tabs)), "1 false 25")
    // TRUNC and SPILL with CHANGE
    v = testkit.Aview(t, []string{"aaa bbb ccc"})
    v.Trunc = 10
    testkit.Chg(v, "/a/AAAA/")
    testkit.Check(t, "TRUNC: text past it lost", v.Lt(1)+" "+testkit.MsgOf(v), "AAAAaa bbb Truncated")
    v = testkit.Aview(t, []string{"aaa bbb ccc", "next"})
    v.Trunc, v.Spill = 10, "ON"
    testkit.Chg(v, "/a/AAAA/")
    testkit.Check(t, "SPILL ON", testkit.Joined(v), "AAAAaa bbb|ccc|next")
    v = testkit.Aview(t, []string{"aaa bbb ccc", "next"})
    v.Trunc, v.Spill = 12, "WORD"
    testkit.Chg(v, "/a/AAAA/ * *")
    testkit.Check(t, "SPILL WORD", testkit.Joined(v), "AAAAAAAAAAAA|bbb ccc|next")
    v = testkit.Aview(t, []string{"abc", "defgh"})
    v.Trunc = 6
    commands.CmdJoin(v, "")
    testkit.Check(t, "JOIN past TRUNC spills (never truncates)", testkit.Joined(v), "abc de|fgh")
    _, ok = editor.Command(v, "macro pput", false, "")
    bad("MACRO", ok, "Macro not found: pput")
}

// saveText saves v (to its own file): the file's text, or the message.
func saveText(v *editor.View, name string) string {
    if _, ok := editor.SaveFile(v, ""); !ok {
        return testkit.MsgOf(v)
    }
    return testkit.FileText(name)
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
    testkit.Ut(t)
    d := t.TempDir() + "/"
    // permissions kept, no temporary file left
    os.WriteFile(d+"a.txt", []byte("one\ntwo\n"), 0o640)
    os.Chmod(d+"a.txt", 0o640)
    v := editor.LoadFile(d+"a.txt", false)
    editor.ReplaceLine(v, 1, "ONE")
    testkit.Check(t, "save", saveText(v, d+"a.txt"), "ONE\ntwo\n")
    fi, _ := os.Stat(d + "a.txt")
    testkit.Check(t, "save keeps the mode", fi.Mode().String(), "-rw-r-----")
    ents, _ := os.ReadDir(d)
    var tmp []string
    for _, e := range ents {
        if strings.HasPrefix(e.Name(), ".~") {
            tmp = append(tmp, e.Name())
        }
    }
    testkit.Check(t, "no temporary file left", strings.Join(tmp, " "), "")
    // through a symbolic link: the file it names is written, the link stays
    os.Symlink("a.txt", d+"link.txt")
    v = editor.LoadFile(d+"link.txt", false)
    editor.ReplaceLine(v, 2, "TWO")
    editor.SaveFile(v, "")
    testkit.Check(t, "save through a symlink", testkit.FileText(d+"a.txt"), "ONE\nTWO\n")
    li, _ := os.Lstat(d + "link.txt")
    testkit.Check(t, "the symlink stays a link", li.Mode()&os.ModeSymlink != 0, true)
    // a hard link: written in place, so both names see it
    os.Link(d+"a.txt", d+"hard.txt")
    v = editor.LoadFile(d+"a.txt", false)
    editor.ReplaceLine(v, 1, "one again")
    editor.SaveFile(v, "")
    testkit.Check(t, "hard link: written in place", testkit.FileText(d+"hard.txt"), "one again\nTWO\n")
    // BACKUP: the file as first read, once
    os.WriteFile(d+"b.txt", []byte("original\n"), 0o644)
    v = editor.LoadFile(d+"b.txt", false)
    commands.SetBackup(v, "on")
    editor.ReplaceLine(v, 1, "first")
    editor.SaveFile(v, "")
    editor.ReplaceLine(v, 1, "second")
    editor.SaveFile(v, "")
    testkit.Check(t, "backup holds the file as read", testkit.FileText(d+"b.txt.bak"), "original\n")
    testkit.Check(t, "and the file is saved", testkit.FileText(d+"b.txt"), "second\n")
    // TIMECHECK: refuse once if the file changed on disk, then overwrite
    os.WriteFile(d+"c.txt", []byte("mine\n"), 0o644)
    v = editor.LoadFile(d+"c.txt", false)
    os.WriteFile(d+"c.txt", []byte("someone else's change\n"), 0o644)
    editor.ReplaceLine(v, 1, "mine, changed")
    testkit.Check(t, "timecheck refuses", saveText(v, d+"c.txt"),
        "'"+d+"c.txt' has changed on disk since it was read; save again to overwrite it")
    testkit.Check(t, "the other change is still there", testkit.FileText(d+"c.txt"), "someone else's change\n")
    testkit.Check(t, "save again overwrites", saveText(v, d+"c.txt"), "mine, changed\n")
    editor.ReplaceLine(v, 1, "x")
    testkit.Check(t, "after saving there is no complaint", saveText(v, d+"c.txt"), "x\n")
    v.Fd.Timecheck = false
    os.WriteFile(d+"c.txt", []byte("changed again\n"), 0o644)
    testkit.Check(t, "timecheck off", saveText(v, d+"c.txt"), "x\n")
    // SAVE to another file that exists: refused; SSAVE overwrites
    os.WriteFile(d+"other.txt", []byte("keep me\n"), 0o644)
    v.Msgs = nil
    _, ok := commands.CmdSave(v, d+"other.txt", false)
    testkit.Check(t, "SAVE over another file", testkit.LastMsg(v, ok), "'"+d+"other.txt' already exists; use FFILE or SSAVE")
    commands.CmdSsave(v, d+"other.txt")
    testkit.Check(t, "SSAVE", testkit.FileText(d+"other.txt"), "x\n")
    commands.CmdSave(v, d+"new.txt", false)
    testkit.Check(t, "SAVE to a new name", testkit.FileText(d+"new.txt"), "x\n")
    // someone else's file is written in place (a new file would be ours)
    st, _ := editor.ReadFileStat("/etc/passwd")
    testkit.Check(t, "someone else's file: in place", editor.SaveInPlace(st), true)
    st, _ = editor.ReadFileStat(d + "c.txt")
    testkit.Check(t, "one's own file: renamed", editor.SaveInPlace(st), false)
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
        v = editor.LoadFile(d+"g.txt", false)
        editor.ReplaceLine(v, 1, "group kept")
        editor.SaveFile(v, "")
        fi, _ := os.Stat(d + "g.txt")
        testkit.Check(t, "save keeps the group", fi.Sys().(*syscall.Stat_t).Gid, g)
        testkit.Check(t, "and still renames", ino() != before, true)
    }
    // tabs and UTF-8 come back exactly
    os.WriteFile(d+"t.txt", []byte("\tcaf\xC3\xA9\tx\n"), 0o644)
    v = editor.LoadFile(d+"t.txt", false)
    editor.ReplaceLine(v, 1, v.Lt(1)+"!")
    editor.SaveFile(v, "")
    testkit.Check(t, "tabs and UTF-8 round trip", testkit.FileText(d+"t.txt"), "\tcaf\xC3\xA9\tx!\n")
}

// docs/profile.sample sets everything as the editor has it to begin
// with: it runs without a message, and STATUS is the same after it.
func TestDefaultsProfile(t *testing.T) {
    testkit.Ut(t)
    screen.ScrKeysInit()
    editor.Scr.Mouse = true
    v := testkit.Aview(t, []string{"a", "b"})
    w := testkit.Aview(t, []string{"a", "b"})
    before := commands.StatusLines(v)
    w.Msgs = nil
    screen.ScreensInit(w)
    macro.RunProfile(w, "docs/profile.sample")
    testkit.Check(t, "the defaults profile runs cleanly", strings.Join(w.Msgs, " | "), "")
    sa, sb := map[string]bool{}, map[string]bool{}
    after := commands.StatusLines(w)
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
    testkit.Check(t, "the defaults profile changes nothing in STATUS", strings.Join(diff, " | "), "")
    editor.Scr.Aidkeys, editor.Scr.Keyfunc, editor.Scr.Keycmd, editor.Scr.Mouse, editor.Screens, screen.BaseKeys = nil, nil, nil, false, nil, nil
}

// SET RANGE on an empty file: the whole file (XEDITLOOK's RANGE -* *),
// and still the whole file as lines are added.
func TestRangeEmptyFile(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{})
    _, ok := editor.Command(v, "set range -* *", false, "")
    testkit.Check(t, "RANGE -* * on an empty file", ok, true)
    _, ok = editor.Command(v, "set range :1 :3", false, "")
    testkit.Check(t, "RANGE :1 :3 on an empty file", ok, true)
    _, ok = editor.Command(v, "set range :0 :0", false, "")
    testkit.Check(t, "RANGE :0 :0 (Top of File only) refused", ok, false)
    testkit.Bc(v, "input one")
    testkit.Bc(v, "input two")
    testkit.Check(t, "the range grows with the file", testkit.Q(v, "range"), "RANGE 1 2")
}
