package main

// Unit tests of CURSOR, SORT, ALTER, MODIFY, MERGE and TYPE, the
// profile's and configuration's names, and macros -- ported from the
// Icon version's unit tests.

import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "testing"
)

func cursorShow(v *View) string {
    c := v.cursor
    if c == nil {
        return "nil"
    }
    if c.kind == "ABS" || c.kind == "SCR" {
        return fmt.Sprintf("%s%d,%d", c.kind, c.row, c.col)
    }
    return fmt.Sprintf("%s%d,%d", c.id.kind, c.id.l, c.off)
}

func TestItem1(t *testing.T) {
    ut(t)
    // CURSOR
    v := aview(t, []string{"abcdef", "xyz"})
    v.colptr = 4
    cmdCursor(v, "cmdline 5")
    check(t, "CURSOR CMDLINE 5", string(v.cursor.id.kind)+itoa(v.cursor.off), "CMD5")
    cmdCursor(v, "column")
    check(t, "CURSOR COLUMN", fmt.Sprintf("%d,%d", cursorLine(v), cursorCol(v)), "1,4")
    cmdCursor(v, "file 2 3")
    check(t, "CURSOR FILE 2 3", fmt.Sprintf("%d,%d", cursorLine(v), cursorCol(v)), "2,3")
    _, ok := cmdCursor(v, "file 9")
    check(t, "CURSOR FILE outside", lastMsg(v, ok), "Line 9 is not in the file")
    cmdCursor(v, "screen 5 10")
    check(t, "CURSOR SCREEN 5 10", cursorShow(v), "SCR5,10")
    v.aidscr = []int{8, 20}
    cmdCursor(v, "screen up")
    check(t, "CURSOR SCREEN UP", cursorShow(v), "ABS7,20")
    cmdCursor(v, "right priority 30")
    check(t, "CURSOR RIGHT (PRIORITY ignored)", v.cursor.col, 21)
    _, ok = cmdCursor(v, "sideways")
    check(t, "CURSOR bad", lastMsg(v, ok), "Invalid operand: SIDEWAYS")
    // SORT
    fruit := []string{"pear 3", "apple 9", "fig 1", "apple 2"}
    for _, c := range []struct {
        desc  string
        lines []string
        s     string
        want  string
    }{
        {"SORT * 1 10", fruit, "* 1 10", "apple 2|apple 9|fig 1|pear 3"},
        {"SORT * D 1 10", fruit, "* d 1 10", "pear 3|fig 1|apple 9|apple 2"},
        {"SORT on column 7 (stable for equal keys)", []string{"pear  3", "apple 9", "fig   1", "kiwi  9"}, "* 7 7",
            "fig   1|pear  3|apple 9|kiwi  9"},
        {"SORT 3 (only those lines)", []string{"c", "b", "a", "z"}, "3 1 1", "a|b|c|z"},
        {"SORT CASE RESPECT", []string{"b", "B", "a", "A"}, "* 1 1", "A|B|a|b"},
    } {
        v = aview(t, c.lines)
        cmdSort(v, c.s)
        check(t, c.desc, joined(v), c.want)
    }
    _, ok = cmdSort(v, "*")
    check(t, "SORT needs a sort list", lastMsg(v, ok), "No sort list given")
    v = aview(t, []string{"b", "B", "a", "A"})
    v.caseIgnore = true
    cmdSort(v, "* 1 1")
    check(t, "SORT CASE IGNORE (stable)", joined(v), "a|A|b|B")
    _, ok = cmdSort(v, "* 1")
    check(t, "SORT odd columns", lastMsg(v, ok), "Columns must be given in pairs")
    v = aview(t, []string{"c", "b", "a", "z"})
    cmdSort(v, "3 1 1")
    check(t, "SORT, STAY OFF: the last line sorted current", v.cur, 3)
    v = aview(t, []string{"c", "b", "a", "z"})
    v.stay = true
    cmdSort(v, "3 1 1")
    check(t, "SORT, STAY ON: the line stays", v.cur, 1)
    // ALTER
    v = aview(t, []string{"a$b$c", "x"})
    v.arbOn = true
    cmdAlter(v, "$ - 1 *")
    check(t, "ALTER $ - (no ARBCHAR)", v.lt(1), "a-b-c")
    cmdAlter(v, "2D 41 1 *")
    check(t, "ALTER in hex", v.lt(1), "aAbAc")
    _, ok = cmdAlter(v, "abc d")
    check(t, "ALTER bad char", lastMsg(v, ok), "Invalid character: abc")
    // MODIFY
    v = aview(t, []string{"a"})
    cmdModify(v, "zone")
    check(t, "MODIFY ZONE", v.cmdtext, "SET ZONE 1 *")
    cmdModify(v, "case")
    check(t, "MODIFY CASE", v.cmdtext, "SET CASE MIXED RESPECT")
    _, ok = cmdModify(v, "size")
    check(t, "MODIFY not a SET option", lastMsg(v, ok), "Invalid SET option: size")
    // MERGE
    v = aview(t, []string{"ab", "cd", "1234", "5678"})
    cmdMerge(v, "2 :3 3")
    check(t, "MERGE 2 :3 3", joined(v), "12ab|56cd")
    check(t, "MERGE: last line merged is current", v.cur, 2)
    v = aview(t, []string{"a_", "1", "2"})
    cmdMerge(v, "1 :2 2")
    check(t, "MERGE: underscore is not special", joined(v), "1a_|2")
    check(t, "MERGE message", msgOf(v), "2 lines merged")
    v = aview(t, []string{"1234", "5678", "x y", "z"})
    v.cur = 3
    cmdMerge(v, "2 :1")
    check(t, "MERGE upward, blanks keep", joined(v), "x2y4|z678")
    check(t, "MERGE upward: current line", v.cur, 2)
    v = aview(t, []string{"a", "b", "c"})
    _, ok = cmdMerge(v, "2 :2")
    check(t, "MERGE overlapping", lastMsg(v, ok), "The lines to merge overlap the destination")
    // TYPE
    v = aview(t, []string{"one", "two", "three"})
    v.msgs = nil
    cmdType(v, "2")
    check(t, "TYPE 2", v.msgs[0]+"/"+v.msgs[1], "one/two")
    check(t, "TYPE: the last line typed current (STAY OFF)", v.cur, 2)
    v.msgs = nil
    v.cur = 1
    cmdType(v, "* 2 3")
    check(t, "TYPE * 2 3", v.msgs[0]+"/"+v.msgs[2], "ne/hr")
    r, _ := cmdCancel(v, "")
    check(t, "CANCEL", r, "CANCEL")
}

func touch(t *testing.T, name string) {
    t.Helper()
    if err := os.WriteFile(name, nil, 0o644); err != nil {
        t.Fatal(err)
    }
}

// The IEDIT name: the command, and the profile names with their XEDIT
// fallbacks.
func TestProfileNames(t *testing.T) {
    ut(t)
    check(t, "IE is IEDIT", cmdName(cmdLookup("ie")), "IEDIT")
    check(t, "I is still INPUT", cmdName(cmdLookup("i")), "INPUT")
    check(t, "X is still XEDIT", cmdName(cmdLookup("x")), "XEDIT")
    check(t, "-p wins", profileName("my.rc"), "my.rc")
    d, _ := filepath.EvalSymlinks(t.TempDir())
    t.Setenv("HOME", d)
    t.Setenv("IEDIT_PROFILE", "")
    t.Setenv("XEDIT_PROFILE", "")
    t.Setenv("IEDIT_CONFIG_PATH", "") // (the default path)
    t.Setenv("IEDIT_PATH", "")
    t.Setenv("XDG_CONFIG_HOME", "")
    check(t, "no profile at all", profileName(""), "")
    // the configuration directory: $XDG_CONFIG_HOME/iedit, ~/.config/iedit
    c, _ := configDir()
    check(t, "configDir", c, d+"/.config/iedit")
    os.MkdirAll(d+"/.config/iedit/macros", 0o755)
    check(t, "its macros come first", macroDirs()[0], d+"/.config/iedit/macros")
    t.Setenv("IEDIT_SYNTAX", "")
    check(t, "its syntax comes first", syntaxDirs()[0], d+"/.config/iedit/syntax")
    t.Setenv("IEDIT_SYNTAX", "syntax")
    touch(t, d+"/.config/iedit/macros/profile.iedit")
    check(t, "PROFILE macro in the config macros", profileName(""), d+"/.config/iedit/macros/profile.iedit")
    check(t, "-p names a macro", profileName("profile"), d+"/.config/iedit/macros/profile.iedit")
    os.RemoveAll(d + "/.config/iedit/macros")
    touch(t, d+"/.ieditrc")
    check(t, "~/.ieditrc is not a profile", profileName(""), "")
    touch(t, d+"/.config/iedit/profile.xedit")
    check(t, "profile.xedit", profileName(""), d+"/.config/iedit/profile.xedit")
    touch(t, d+"/.config/iedit/profile.iedit")
    check(t, "profile.iedit before it", profileName(""), d+"/.config/iedit/profile.iedit")
    t.Setenv("XDG_CONFIG_HOME", d+"/xdg")
    c, _ = configDir()
    check(t, "$XDG_CONFIG_HOME", c, d+"/xdg/iedit")
    t.Setenv("XDG_CONFIG_HOME", "")
    configPathTests(t, d)
    t.Setenv("XEDIT_PROFILE", "x.rc")
    check(t, "$XEDIT_PROFILE", profileName(""), "x.rc")
    t.Setenv("IEDIT_PROFILE", "i.rc")
    check(t, "$IEDIT_PROFILE first", profileName(""), "i.rc")
}

// The configuration search path, with home directory d (which has
// ~/.config/iedit): ./.iedit, the project's .iedit (not the one in the
// home directory), ~/.config/iedit, the editor's directory; a searchpath
// file; $IEDIT_CONFIG_PATH.
func configPathTests(t *testing.T, d string) {
    t.Helper()
    for _, x := range []string{"/.iedit", "/w/.iedit", "/w/a/b/.iedit"} {
        os.MkdirAll(d+x, 0o755)
    }
    t.Chdir(d + "/w/a/b")
    c, _ := os.Getwd()
    p := filepath.Dir(filepath.Dir(c))
    ed := edDir()
    check(t, "config path", strings.Join(configPath(), " "),
        c+"/.iedit "+p+"/.iedit "+d+"/.config/iedit "+ed)
    touch(t, c+"/.iedit/profile.iedit")
    check(t, "the profile in . first", profileName(""), c+"/.iedit/profile.iedit")
    os.Remove(c + "/.iedit/profile.iedit")
    os.WriteFile(c+"/.iedit/searchpath", []byte("# only these\n\n  ../../x\n~/y\n/z\n"), 0o644)
    check(t, "searchpath ends the search", strings.Join(configPath(), " "),
        c+"/.iedit "+c+"/.iedit/../../x "+d+"/y /z "+ed)
    touch(t, c+"/.iedit/searchpath")
    check(t, "an empty searchpath: only .", strings.Join(configPath(), " "), c+"/.iedit "+ed)
    os.RemoveAll(c + "/.iedit")
    check(t, "no ./.iedit: from the project", configPath()[0], p+"/.iedit")
    t.Setenv("IEDIT_CONFIG_PATH", "/p::/q")
    check(t, "$IEDIT_CONFIG_PATH", strings.Join(configPath(), " "), "/p /q "+ed)
    t.Setenv("IEDIT_CONFIG_PATH", "")
}

// mac runs cmd (a macro): "ok" or "failed", then its messages.
func mac(v *View, cmd string) string {
    v.msgs = nil
    r := "failed"
    if _, ok := command(v, cmd, false, ""); ok {
        r = "ok"
    }
    for _, m := range v.msgs {
        r += " | " + m
    }
    return r
}

// Macros: child processes speaking the line protocol (tests/macros).
func TestMacros(t *testing.T) {
    ut(t)
    t.Setenv("IEDIT_PATH", "tests/macros:macros")
    v := aview(t, []string{"line one", "line two", "line three", "line four", "line five"})
    beginStep(v)
    check(t, "macro: CMD, EXTRACT, MSG, return codes", mac(v, "tbasic"),
        "ok | line 3: line three | Unknown command: frobnicate | "+
            "Target not found | Invalid operand: x | TOF reached | "+
            "rcs -3 2 5 0 1 | cmd extract: 0 | Invalid QUERY operand: nosuchitem | "+
            "bad extract: None rc 5 | 5 occurrence(s) changed on 5 line(s) | "+
            "change msgs: 5 occurrence(s) changed on 5 line(s)")
    endStep(v)
    check(t, "macro: its changes", joined(v), "LINE one|LINE two|LINE three|LINE four|LINE five")
    cmdUndo(v, "")
    check(t, "macro: one undo step", joined(v), "line one|line two|line three|line four|line five")
    check(t, "macro: failing, stderr shown", mac(v, "tfail"), "failed | tfail: first problem | tfail: second problem")
    check(t, "macro: changes before failing are kept", v.cur, 2)
    check(t, "macro in sh, with args", mac(v, "tsh x y"), "ok | sh saw: line two (x y)")
    check(t, "macro: nested, rc passed up", mac(v, "tnest"),
        "ok | sh saw: line two (a b) | tfail: first problem | tfail: second problem | nested rc 0, then 4")
    check(t, "macro: arguments (a trailing blank is the string's)", mac(v, "targs  one  two "), "ok | args [one  two ] argv ['one', 'two']")
    mac(v, "tnoread")
    check(t, "macro that does not read its reply", v.cur, 3)
    check(t, "macro: unknown request", mac(v, "macro tbadreq"), "ok | unknown request: RC -1")
    check(t, "macro: not executable", mac(v, "tnoexec"), "failed | Macro is not executable: tests/macros/tnoexec.iedit")
    check(t, "MACRO: not found", mac(v, "macro nosuch"), "failed | Macro not found: nosuch")
    check(t, "unknown command, no macro", mac(v, "nosuch"), "failed | Unknown command: nosuch")
    check(t, "COMMAND: built-ins only", mac(v, "command tsh"), "failed | Unknown command: tsh")
    r, _ := command(v, "tquit", false, "")
    check(t, "macro: QUIT takes effect at the end", r+" "+msgOf(v), "QUIT still running after QQUIT")
    // SET MACRO ON: a macro comes before a built-in command of its name
    top := "tests/macros/top.iedit"
    os.WriteFile(top, []byte("#!/bin/sh\necho 'MSG macro TOP'\nread r\n"), 0o755)
    t.Cleanup(func() { os.Remove(top) })
    check(t, "SET MACRO OFF: built-in first", mac(v, "top"), "ok")
    setCommand(v, "macro on")
    check(t, "SET MACRO ON: macro first", mac(v, "top"), "ok | macro TOP")
    setCommand(v, "macro off")
    // the sample macros
    v.cur = 2
    mac(v, "center")
    check(t, "CENTER", v.lt(2), strings.Repeat(" ", 32)+"line two")
    check(t, "WHERE", mac(v, "where"), "ok | target_test: line 2 of 5, column 1, 1 change(s)")
    // profiles: a plain one that QUITs (the rest is not run), and a macro
    v = aview(t, []string{"a"})
    r, _ = runProfile(v, "tests/quit.ieditrc")
    check(t, "profile QUIT", fmt.Sprintf("%s %v %v", r, v.stay, v.wrap), "QUIT true false")
    v.msgs = nil
    r, _ = runProfileArgs(v, "tests/macros/tprofsh.iedit", "f.txt (noprof")
    check(t, "profile macro", fmt.Sprintf("%q %v %s", r, v.stay, msgOf(v)), `"" true profile args: f.txt (noprof`)
    r, _ = runProfileArgs(v, "tests/macros/tprofsh.iedit", "quitme")
    check(t, "profile macro QUIT", r, "QUIT")
    _, ok := runProfile(v, "tests/nosuch.rc")
    check(t, "no such profile", fmt.Sprint(ok, " ", msgOf(v)), "true Cannot open the profile tests/nosuch.rc")
}

// The status row: the macros running, by name (no directory or .iedit),
// outermost first, after the cursor's place; the innermost end kept when
// the chain is long; nothing when none runs.
func TestMacroStatusName(t *testing.T) {
    ut(t)
    check(t, "a name", macroShortName("pgrep"), "pgrep")
    check(t, "a profile's path", macroShortName("/home/u/.config/iedit/macros/profile.iedit"), "profile")
    check(t, "an XEDIT macro", macroShortName("old.xedit"), "old")
    v := aview(t, []string{"a"})
    stat := func(cols int) string {
        fs, _, _ := layout(v, 1, 1, 12, cols, "draw")
        for _, f := range fs {
            if f.id.kind == "MACRO" {
                return fmt.Sprint(f.col, " ", f.text)
            }
        }
        return "none"
    }
    t.Cleanup(func() { macroNames = nil })
    check(t, "no macro", stat(60), "none")
    macroNames = []string{"outer", "inner"}
    check(t, "two, nested", stat(60), "19 Macro outer > inner")
    macroNames = []string{"outer", "middle", "innermost"}
    check(t, "too long: the outer names left out", stat(60), "19 Macro ... > innermost")
    check(t, "... fewer left out with more room", stat(68), "19 Macro ... > middle > innermost")
    check(t, "... none with room for all", stat(70), "19 Macro outer > middle > innermost")
}
