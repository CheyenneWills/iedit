package commands_test

// Unit tests from the Icon version's precedence audit and after it: one
// operand where two may be given, HELP entries, SET CMDLINE, ALT through
// UNDO and REDO, the prefix area, numbers too big, file names resolved,
// TRAILING, LEFT and RIGHT -- ported from its unit tests.

import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func TestAudit(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c"})
    _, ok := commands.SetDisplay(v, "2")
    testkit.Check(t, "SET DISPLAY n (one operand)", fmt.Sprint(ok, v.DispLo, v.DispHi), "true 2 2")
    commands.SetDisplay(v, "0 0")
    _, ok = commands.SetVerify(v, "3")
    testkit.Check(t, "SET VERIFY n (one operand)", fmt.Sprint(ok, v.VerifyL, v.VerifyR), "true 3 0")
    commands.SetVerify(v, "1 *")
    screen.KeymapOf(v).Fn["F9"] = "AREANEXT"
    commands.SetKey(v, "f9")
    _, has := screen.KeymapOf(v).Fn["F9"]
    testkit.Check(t, "SET KEY name (one operand) removes it", has, false)
    testkit.Check(t, "~ goes to the terminal as it is", screen.Glyph('~', nil)+screen.Glyph(' ', nil)+screen.Glyph('}', nil), "~ }")
    testkit.Check(t, "DEL does not", screen.Glyph(0x7F, nil) == "\x7F", false)
    // HELP name: one entry of the help file
    b, _ := os.ReadFile("docs/iedit.help")
    l := strings.Split(string(b), "\n")
    for _, x := range [][2]string{{"c", "Change /s1/s2/"}, {"d", "Down [n]"},
        {"finDUP", "Find text / FINDUp / FUp text"}, {"fup", "Find text / FINDUp / FUp text"},
        {"set msgl", "MSGLine ON pos"}, {"query eof", "EOF  TOF"}, {"query tofeof", "TOFeof ON|OFF"},
        {"prefix dd", "D [n]  DD"}, {"prefix i", "A [n]  I [n]"}, {"=", "="},
        {"restore", "PREServe / RESTore"}, {"set pf", "Fn / PFn"}, {"set f", "Fn / PFn"}} {
        w := strings.Fields(x[0])
        sect := ""
        if len(w) > 1 {
            sect = strings.ToUpper(w[0])
        }
        d := "  none"
        if e, ok := commands.HelpEntry(l, w[len(w)-1], sect); ok {
            d = e[0]
        }
        if len(d) >= 2+len(x[1]) {
            d = d[2 : 2+len(x[1])]
        }
        testkit.Check(t, "HELP "+x[0], d, x[1])
    }
    _, ok = commands.HelpEntry(l, "frob", "")
    testkit.Check(t, "HELP of nothing there", ok, false)
    // SET CMDLINE: where the command line is
    v = testkit.Aview(t, []string{"a"})
    testkit.Check(t, "CMDLINE ON at first", testkit.Q(v, "cmdline"), "CMDLINE ON")
    for _, c := range [][3]string{{"SET CMDLINE TOP", "cmdline top", "CMDLINE TOP"},
        {"SET CMDLINE B", "cmdl b", "CMDLINE BOTTOM"}, {"SET CMDLINE OF", "cmdl of", "CMDLINE OFF"},
        {"SET CMDLINE O is ON", "cmdl o", "CMDLINE ON"}} {
        commands.SetCommand(v, c[1])
        testkit.Check(t, c[0], testkit.Q(v, "cmdl"), c[2])
    }
    _, ok = commands.SetCommand(v, "cmdl middle")
    testkit.Check(t, "SET CMDLINE bad", testkit.LastMsg(v, ok), "Invalid operand: middle")
    // ALT after UNDO and REDO: back toward the state saved it goes down
    // (0 there), away from it up
    v = testkit.Aview(t, []string{"a", "b", "c"})
    for i := 0; i < 2; i++ {
        testkit.Step(v, func() { editor.Command(v, "input x", false, "") })
    }
    testkit.Check(t, "ALT: two changes", v.Fd.Alt, 2)
    undo := func() { testkit.Step(v, func() { commands.CmdUndo(v, "") }) }
    redo := func() { testkit.Step(v, func() { commands.CmdRedo(v, "") }) }
    undo()
    testkit.Check(t, "ALT: one undone", v.Fd.Alt, 1)
    undo()
    testkit.Check(t, "ALT: both undone, as saved", v.Fd.Alt, 0)
    redo()
    testkit.Check(t, "ALT: one redone", v.Fd.Alt, 1)
    editor.Saved(v, v.Fname)
    testkit.Check(t, "ALT: saved", v.Fd.Alt, 0)
    undo()
    testkit.Check(t, "ALT: undone past the save", v.Fd.Alt, 1)
    redo()
    testkit.Check(t, "ALT: redone back to the save", v.Fd.Alt, 0)
    undo()
    testkit.Step(v, func() { editor.Command(v, "c/a/y/", false, "") })
    undo()
    testkit.Check(t, "ALT: the saved state can no longer be reached", v.Fd.Alt, 1)
    // what is typed in a prefix area: up to the last character typed
    // (the rest blanked as it is typed), without blanks round it
    f := &editor.Field{Id: editor.FieldID{Kind: "PREFIX", L: 1, Has: 2}, Row: 1, Col: 1, Len: 6, Text: "d9    ", Orig: "000009"}
    testkit.Check(t, "prefix typed: d9 over 000009", commands.PrefixTyped(f), "D9")
    f.Text = "  d   "
    testkit.Check(t, "prefix typed: away from the start", commands.PrefixTyped(f), "D")
    // the prefix area: 5 wide, wider with NUMBER ON when numbers need it
    v = testkit.Aview(t, []string{"a", "b"})
    testkit.Check(t, "prefix width 5", screen.PrefixWidth(v), 5)
    v.Number = true
    testkit.Check(t, "prefix width 5 with NUMBER ON and few lines", screen.PrefixWidth(v), 5)
    v = testkit.Aview(t, testkit.RepeatLines(99999, "x"))
    v.Number = true
    testkit.Check(t, "NUMBER ON: 100000 (End of File) needs 6", screen.PrefixWidth(v), 6)
    testkit.Check(t, "... the numbers fill it", screen.PrefixText(v, 42, screen.PrefixWidth(v)), "000042")
    v.Cur = 50
    fs, _, _ := screen.Layout(v, 1, 1, 12, 40, "draw")
    col := -1
    for _, f := range fs {
        if f.Id.Kind == "DATA" && f.Id.L == 50 {
            col = f.Col
            break
        }
    }
    testkit.Check(t, "... the text starts after it", col, 8)
    v.Number = false
    testkit.Check(t, "NUMBER OFF: 5 again", screen.PrefixWidth(v), 5)
    // numbers too big
    n1, _ := editor.Number("99999999999999999999")
    n2, _ := editor.Number("-99999999999999999999")
    n3, _ := editor.Number("42")
    testkit.Check(t, "number() keeps a big one in range", fmt.Sprint(n1, n2, n3), "2147483647 -2147483647 42")
    v = testkit.Aview(t, []string{"a", "b", "c"})
    testkit.Check(t, "a target too far: End of File", testkit.CmdOK(v, "99999999999999999999", func() string { return "ok" }), "EOF reached")
    v.Cur = 1
    testkit.Check(t, "ADD: at most MAX_ADD lines at once", testkit.CmdOK(v, "add 99999999999999999999", func() string { return "ok" }),
        "Too many lines: 2147483647 (at most 1000000 at once)")
    testkit.Check(t, "DUPLICAT: the copies count", testkit.CmdOK(v, "dup 600000 2", func() string { return "ok" }),
        "Too many lines: 1200000 (at most 1000000 at once)")
    // a column so far that a line padded out to it would be enormous
    for _, c := range []string{"merge 1 :2 90e7", "shift right 2000000", "set tabs 1 5000000", "split 3000000"} {
        testkit.Check(t, c+": too far", strings.HasPrefix(testkit.CmdOK(v, c, func() string { return "ok" }), "Too far: column "), true)
    }
    // file names resolved (as realpath -m): absolute, . and .. gone,
    // links followed, parts that do not exist kept
    d, _ := filepath.EvalSymlinks(t.TempDir())
    os.Mkdir(d+"/a", 0o755)
    os.Symlink("a", d+"/lnk")
    testkit.Check(t, "resolve . and ..", editor.PathResolve(d+"/./a/../a/x"), d+"/a/x")
    testkit.Check(t, "resolve a link", editor.PathResolve(d+"/lnk/y"), d+"/a/y")
    testkit.Check(t, "resolve past the root", editor.PathResolve("/../../tmp"), "/tmp")
    wd, _ := os.Getwd()
    testkit.Check(t, "resolve relative", editor.PathResolve("q"), wd+"/q")
    // TRAILING: a line typed over keeps its trailing blanks (ON, REMOVE)
    v = testkit.Aview(t, []string{"abc   ", "abc   ", "abc   ", "ab"})
    testkit.Check(t, "TRAILING ON at first", testkit.Q(v, "trail"), "TRAILING ON")
    commands.MergeLine(v, 1, "ac    ", 1, nil)
    testkit.Check(t, "typed over, text shorter: as many trailing blanks", fmt.Sprintf("%q", v.Lt(1)), `"ac   "`)
    commands.MergeLine(v, 2, "abc x ", 1, nil)
    testkit.Check(t, "typed into the trailing blanks: as long as it was", fmt.Sprintf("%q", v.Lt(2)), `"abc x "`)
    commands.MergeLine(v, 4, "abcd  ", 1, nil)
    testkit.Check(t, "a line without them gets none", fmt.Sprintf("%q", v.Lt(4)), `"abcd"`)
    commands.SetCommand(v, "trail off")
    commands.MergeLine(v, 3, "abX   ", 1, nil)
    testkit.Check(t, "TRAILING OFF: typed over, they go", fmt.Sprintf("%q", v.Lt(3)), `"abX"`)
    for _, x := range [][2]string{{"on", "abc   |ab|"}, {"off", "abc|ab|"}, {"r", "abc|ab|"}, {"s", "abc |ab | "}, {"e", "abc|ab| "}} {
        w := testkit.Aview(t, []string{"abc   ", "ab", ""})
        commands.SetCommand(w, "trailing "+x[0])
        name := t.TempDir() + "/trail"
        fh, _ := os.Create(name)
        editor.WriteLines(w, fh)
        fh.Close()
        testkit.Check(t, "TRAILING "+x[0]+" written", strings.ReplaceAll(strings.TrimSuffix(testkit.FileText(name), "\n"), "\n", "|"), x[1])
    }
    _, ok = commands.SetCommand(v, "trailing maybe")
    testkit.Check(t, "SET TRAILING bad", testkit.LastMsg(v, ok), "Invalid operand: maybe")
    // LEFT and RIGHT add up; LEFT 0 or RIGHT 0 puts the text back
    v = testkit.Aview(t, []string{"abcdefghij"})
    hs := func() string { return utils.Itoa(v.Hshift) }
    editor.Command(v, "right 3", false, "")
    testkit.Check(t, "RIGHT n adds up", testkit.CmdOK(v, "ri 2", hs), "5")
    testkit.Check(t, "LEFT n takes away", testkit.CmdOK(v, "left 1", hs), "4")
    testkit.Check(t, "RIGHT 0 puts it back", testkit.CmdOK(v, "right 0", hs), "0")
    testkit.Check(t, "LEFT past column 1", testkit.CmdOK(v, "left 4", hs), "-4")
    testkit.Check(t, "QUERY VERSHIFT", testkit.Q(v, "vers"), "VERSHIFT -4")
    v.Colptr = 1
    testkit.Check(t, "the scale dots the columns before 1", screen.ScaleText(v, 8, -2), "...|...+")
    editor.Command(v, "left 0", false, "")
    editor.Command(v, "right 7", false, "")
    testkit.Check(t, "LEFT 0 puts it back", testkit.CmdOK(v, "le 0", hs), "0")
    commands.SetKey(v, "enter return")
    testkit.Check(t, "SET KEY ENTER RETURN", screen.KeymapOf(v).Fn["ENTER"], "RETURN")
    commands.SetKey(v, "enter")
    commands.PrefixSyns["ZZ"] = "D"
    testkit.Check(t, "QUERY PREFIX SYNONYM (no name)", testkit.Q(v, "prefix synonym"), "PREFIX SYNONYM ZZ D")
    name := t.TempDir() + "/get"
    testkit.WriteFile(t, name, "one\ntwo\nthree\n")
    v = testkit.Aview(t, []string{"a", "b"})
    _, ok = commands.CmdGet(v, name+" 2")
    testkit.Check(t, "GET fn first (no count)", testkit.LastMsg(v, ok)+" "+testkit.Joined(v), "ok a|two|three|b")
    v = testkit.Aview(t, []string{"abcdefghij"})
    commands.SetTrunc(v, "5")
    commands.CmdReplace(v, "abcdefgh")
    testkit.Check(t, "REPLACE past TRUNC says Truncated", testkit.MsgOf(v), "Truncated")
    v = testkit.Aview(t, []string{"aaaaa"})
    commands.SetTrunc(v, "5")
    commands.CmdChange(v, "/a/bb/ 1 *")
    testkit.Check(t, "CHANGE past TRUNC says so", testkit.MsgOf(v), "Truncated")
}
