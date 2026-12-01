package main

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
)

func TestAudit(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c"})
    _, ok := setDisplay(v, "2")
    check(t, "SET DISPLAY n (one operand)", fmt.Sprint(ok, v.dispLo, v.dispHi), "true 2 2")
    setDisplay(v, "0 0")
    _, ok = setVerify(v, "3")
    check(t, "SET VERIFY n (one operand)", fmt.Sprint(ok, v.verifyL, v.verifyR), "true 3 0")
    setVerify(v, "1 *")
    keymapOf(v).fn["F9"] = "AREANEXT"
    setKey(v, "f9")
    _, has := keymapOf(v).fn["F9"]
    check(t, "SET KEY name (one operand) removes it", has, false)
    check(t, "~ goes to the terminal as it is", scrGlyph('~', nil)+scrGlyph(' ', nil)+scrGlyph('}', nil), "~ }")
    check(t, "DEL does not", scrGlyph(0x7F, nil) == "\x7F", false)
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
        if e, ok := helpEntry(l, w[len(w)-1], sect); ok {
            d = e[0]
        }
        if len(d) >= 2+len(x[1]) {
            d = d[2 : 2+len(x[1])]
        }
        check(t, "HELP "+x[0], d, x[1])
    }
    _, ok = helpEntry(l, "frob", "")
    check(t, "HELP of nothing there", ok, false)
    // SET CMDLINE: where the command line is
    v = aview(t, []string{"a"})
    check(t, "CMDLINE ON at first", q(v, "cmdline"), "CMDLINE ON")
    for _, c := range [][3]string{{"SET CMDLINE TOP", "cmdline top", "CMDLINE TOP"},
        {"SET CMDLINE B", "cmdl b", "CMDLINE BOTTOM"}, {"SET CMDLINE OF", "cmdl of", "CMDLINE OFF"},
        {"SET CMDLINE O is ON", "cmdl o", "CMDLINE ON"}} {
        setCommand(v, c[1])
        check(t, c[0], q(v, "cmdl"), c[2])
    }
    _, ok = setCommand(v, "cmdl middle")
    check(t, "SET CMDLINE bad", lastMsg(v, ok), "Invalid operand: middle")
    // ALT after UNDO and REDO: back toward the state saved it goes down
    // (0 there), away from it up
    v = aview(t, []string{"a", "b", "c"})
    for i := 0; i < 2; i++ {
        step(v, func() { command(v, "input x", false, "") })
    }
    check(t, "ALT: two changes", v.fd.alt, 2)
    undo := func() { step(v, func() { cmdUndo(v, "") }) }
    redo := func() { step(v, func() { cmdRedo(v, "") }) }
    undo()
    check(t, "ALT: one undone", v.fd.alt, 1)
    undo()
    check(t, "ALT: both undone, as saved", v.fd.alt, 0)
    redo()
    check(t, "ALT: one redone", v.fd.alt, 1)
    saved(v, v.fname)
    check(t, "ALT: saved", v.fd.alt, 0)
    undo()
    check(t, "ALT: undone past the save", v.fd.alt, 1)
    redo()
    check(t, "ALT: redone back to the save", v.fd.alt, 0)
    undo()
    step(v, func() { command(v, "c/a/y/", false, "") })
    undo()
    check(t, "ALT: the saved state can no longer be reached", v.fd.alt, 1)
    // what is typed in a prefix area: up to the last character typed
    // (the rest blanked as it is typed), without blanks round it
    f := &Field{id: FieldID{kind: "PREFIX", l: 1, has: 2}, row: 1, col: 1, len: 6, text: "d9    ", orig: "000009"}
    check(t, "prefix typed: d9 over 000009", prefixTyped(f), "D9")
    f.text = "  d   "
    check(t, "prefix typed: away from the start", prefixTyped(f), "D")
    // the prefix area: 5 wide, wider with NUMBER ON when numbers need it
    v = aview(t, []string{"a", "b"})
    check(t, "prefix width 5", prefixWidth(v), 5)
    v.number = true
    check(t, "prefix width 5 with NUMBER ON and few lines", prefixWidth(v), 5)
    v = aview(t, repeatLines(99999, "x"))
    v.number = true
    check(t, "NUMBER ON: 100000 (End of File) needs 6", prefixWidth(v), 6)
    check(t, "... the numbers fill it", prefixText(v, 42, prefixWidth(v)), "000042")
    v.cur = 50
    fs, _, _ := layout(v, 1, 1, 12, 40, "draw")
    col := -1
    for _, f := range fs {
        if f.id.kind == "DATA" && f.id.l == 50 {
            col = f.col
            break
        }
    }
    check(t, "... the text starts after it", col, 8)
    v.number = false
    check(t, "NUMBER OFF: 5 again", prefixWidth(v), 5)
    // numbers too big
    n1, _ := number("99999999999999999999")
    n2, _ := number("-99999999999999999999")
    n3, _ := number("42")
    check(t, "number() keeps a big one in range", fmt.Sprint(n1, n2, n3), "2147483647 -2147483647 42")
    v = aview(t, []string{"a", "b", "c"})
    check(t, "a target too far: End of File", cmdOK(v, "99999999999999999999", func() string { return "ok" }), "EOF reached")
    v.cur = 1
    check(t, "ADD: at most MAX_ADD lines at once", cmdOK(v, "add 99999999999999999999", func() string { return "ok" }),
        "Too many lines: 2147483647 (at most 1000000 at once)")
    check(t, "DUPLICAT: the copies count", cmdOK(v, "dup 600000 2", func() string { return "ok" }),
        "Too many lines: 1200000 (at most 1000000 at once)")
    // a column so far that a line padded out to it would be enormous
    for _, c := range []string{"merge 1 :2 90e7", "shift right 2000000", "set tabs 1 5000000", "split 3000000"} {
        check(t, c+": too far", strings.HasPrefix(cmdOK(v, c, func() string { return "ok" }), "Too far: column "), true)
    }
    // file names resolved (as realpath -m): absolute, . and .. gone,
    // links followed, parts that do not exist kept
    d, _ := filepath.EvalSymlinks(t.TempDir())
    os.Mkdir(d+"/a", 0o755)
    os.Symlink("a", d+"/lnk")
    check(t, "resolve . and ..", pathResolve(d+"/./a/../a/x"), d+"/a/x")
    check(t, "resolve a link", pathResolve(d+"/lnk/y"), d+"/a/y")
    check(t, "resolve past the root", pathResolve("/../../tmp"), "/tmp")
    wd, _ := os.Getwd()
    check(t, "resolve relative", pathResolve("q"), wd+"/q")
    // TRAILING: a line typed over keeps its trailing blanks (ON, REMOVE)
    v = aview(t, []string{"abc   ", "abc   ", "abc   ", "ab"})
    check(t, "TRAILING ON at first", q(v, "trail"), "TRAILING ON")
    mergeLine(v, 1, "ac    ", 1, nil)
    check(t, "typed over, text shorter: as many trailing blanks", fmt.Sprintf("%q", v.lt(1)), `"ac   "`)
    mergeLine(v, 2, "abc x ", 1, nil)
    check(t, "typed into the trailing blanks: as long as it was", fmt.Sprintf("%q", v.lt(2)), `"abc x "`)
    mergeLine(v, 4, "abcd  ", 1, nil)
    check(t, "a line without them gets none", fmt.Sprintf("%q", v.lt(4)), `"abcd"`)
    setCommand(v, "trail off")
    mergeLine(v, 3, "abX   ", 1, nil)
    check(t, "TRAILING OFF: typed over, they go", fmt.Sprintf("%q", v.lt(3)), `"abX"`)
    for _, x := range [][2]string{{"on", "abc   |ab|"}, {"off", "abc|ab|"}, {"r", "abc|ab|"}, {"s", "abc |ab | "}, {"e", "abc|ab| "}} {
        w := aview(t, []string{"abc   ", "ab", ""})
        setCommand(w, "trailing "+x[0])
        name := t.TempDir() + "/trail"
        fh, _ := os.Create(name)
        writeLines(w, fh)
        fh.Close()
        check(t, "TRAILING "+x[0]+" written", strings.ReplaceAll(strings.TrimSuffix(fileText(name), "\n"), "\n", "|"), x[1])
    }
    _, ok = setCommand(v, "trailing maybe")
    check(t, "SET TRAILING bad", lastMsg(v, ok), "Invalid operand: maybe")
    // LEFT and RIGHT add up; LEFT 0 or RIGHT 0 puts the text back
    v = aview(t, []string{"abcdefghij"})
    hs := func() string { return itoa(v.hshift) }
    command(v, "right 3", false, "")
    check(t, "RIGHT n adds up", cmdOK(v, "ri 2", hs), "5")
    check(t, "LEFT n takes away", cmdOK(v, "left 1", hs), "4")
    check(t, "RIGHT 0 puts it back", cmdOK(v, "right 0", hs), "0")
    check(t, "LEFT past column 1", cmdOK(v, "left 4", hs), "-4")
    check(t, "QUERY VERSHIFT", q(v, "vers"), "VERSHIFT -4")
    v.colptr = 1
    check(t, "the scale dots the columns before 1", scaleText(v, 8, -2), "...|...+")
    command(v, "left 0", false, "")
    command(v, "right 7", false, "")
    check(t, "LEFT 0 puts it back", cmdOK(v, "le 0", hs), "0")
    setKey(v, "enter return")
    check(t, "SET KEY ENTER RETURN", keymapOf(v).fn["ENTER"], "RETURN")
    setKey(v, "enter")
    prefixSyns["ZZ"] = "D"
    check(t, "QUERY PREFIX SYNONYM (no name)", q(v, "prefix synonym"), "PREFIX SYNONYM ZZ D")
    name := t.TempDir() + "/get"
    writeFile(t, name, "one\ntwo\nthree\n")
    v = aview(t, []string{"a", "b"})
    _, ok = cmdGet(v, name+" 2")
    check(t, "GET fn first (no count)", lastMsg(v, ok)+" "+joined(v), "ok a|two|three|b")
    v = aview(t, []string{"abcdefghij"})
    setTrunc(v, "5")
    cmdReplace(v, "abcdefgh")
    check(t, "REPLACE past TRUNC says Truncated", msgOf(v), "Truncated")
    v = aview(t, []string{"aaaaa"})
    setTrunc(v, "5")
    cmdChange(v, "/a/bb/ 1 *")
    check(t, "CHANGE past TRUNC says so", msgOf(v), "Truncated")
}
