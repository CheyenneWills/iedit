package macro_test

// Unit tests of CURSOR, SORT, ALTER, MODIFY, MERGE and TYPE, the
// profile's and configuration's names, and macros -- ported from the
// Icon version's unit tests.

import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func cursorShow(v *editor.View) string {
    c := v.Cursor
    if c == nil {
        return "nil"
    }
    if c.Kind == "ABS" || c.Kind == "SCR" {
        return fmt.Sprintf("%s%d,%d", c.Kind, c.Row, c.Col)
    }
    return fmt.Sprintf("%s%d,%d", c.Id.Kind, c.Id.L, c.Off)
}

func TestItem1(t *testing.T) {
    testkit.Ut(t)
    // CURSOR
    v := testkit.Aview(t, []string{"abcdef", "xyz"})
    v.Colptr = 4
    commands.CmdCursor(v, "cmdline 5")
    testkit.Check(t, "CURSOR CMDLINE 5", string(v.Cursor.Id.Kind)+utils.Itoa(v.Cursor.Off), "CMD5")
    commands.CmdCursor(v, "column")
    testkit.Check(t, "CURSOR COLUMN", fmt.Sprintf("%d,%d", testkit.CursorLine(v), testkit.CursorCol(v)), "1,4")
    commands.CmdCursor(v, "file 2 3")
    testkit.Check(t, "CURSOR FILE 2 3", fmt.Sprintf("%d,%d", testkit.CursorLine(v), testkit.CursorCol(v)), "2,3")
    _, ok := commands.CmdCursor(v, "file 9")
    testkit.Check(t, "CURSOR FILE outside", testkit.LastMsg(v, ok), "Line 9 is not in the file")
    commands.CmdCursor(v, "screen 5 10")
    testkit.Check(t, "CURSOR SCREEN 5 10", cursorShow(v), "SCR5,10")
    v.Aidscr = []int{8, 20}
    commands.CmdCursor(v, "screen up")
    testkit.Check(t, "CURSOR SCREEN UP", cursorShow(v), "ABS7,20")
    commands.CmdCursor(v, "right priority 30")
    testkit.Check(t, "CURSOR RIGHT (PRIORITY ignored)", v.Cursor.Col, 21)
    _, ok = commands.CmdCursor(v, "sideways")
    testkit.Check(t, "CURSOR bad", testkit.LastMsg(v, ok), "Invalid operand: SIDEWAYS")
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
        v = testkit.Aview(t, c.lines)
        commands.CmdSort(v, c.s)
        testkit.Check(t, c.desc, testkit.Joined(v), c.want)
    }
    _, ok = commands.CmdSort(v, "*")
    testkit.Check(t, "SORT needs a sort list", testkit.LastMsg(v, ok), "No sort list given")
    v = testkit.Aview(t, []string{"b", "B", "a", "A"})
    v.CaseIgnore = true
    commands.CmdSort(v, "* 1 1")
    testkit.Check(t, "SORT CASE IGNORE (stable)", testkit.Joined(v), "a|A|b|B")
    _, ok = commands.CmdSort(v, "* 1")
    testkit.Check(t, "SORT odd columns", testkit.LastMsg(v, ok), "Columns must be given in pairs")
    v = testkit.Aview(t, []string{"c", "b", "a", "z"})
    commands.CmdSort(v, "3 1 1")
    testkit.Check(t, "SORT, STAY OFF: the last line sorted current", v.Cur, 3)
    v = testkit.Aview(t, []string{"c", "b", "a", "z"})
    v.Stay = true
    commands.CmdSort(v, "3 1 1")
    testkit.Check(t, "SORT, STAY ON: the line stays", v.Cur, 1)
    // ALTER
    v = testkit.Aview(t, []string{"a$b$c", "x"})
    v.ArbOn = true
    commands.CmdAlter(v, "$ - 1 *")
    testkit.Check(t, "ALTER $ - (no ARBCHAR)", v.Lt(1), "a-b-c")
    commands.CmdAlter(v, "2D 41 1 *")
    testkit.Check(t, "ALTER in hex", v.Lt(1), "aAbAc")
    _, ok = commands.CmdAlter(v, "abc d")
    testkit.Check(t, "ALTER bad char", testkit.LastMsg(v, ok), "Invalid character: abc")
    // MODIFY
    v = testkit.Aview(t, []string{"a"})
    commands.CmdModify(v, "zone")
    testkit.Check(t, "MODIFY ZONE", v.Cmdtext, "SET ZONE 1 *")
    commands.CmdModify(v, "case")
    testkit.Check(t, "MODIFY CASE", v.Cmdtext, "SET CASE MIXED RESPECT")
    _, ok = commands.CmdModify(v, "size")
    testkit.Check(t, "MODIFY not a SET option", testkit.LastMsg(v, ok), "Invalid SET option: size")
    // MERGE
    v = testkit.Aview(t, []string{"ab", "cd", "1234", "5678"})
    commands.CmdMerge(v, "2 :3 3")
    testkit.Check(t, "MERGE 2 :3 3", testkit.Joined(v), "12ab|56cd")
    testkit.Check(t, "MERGE: last line merged is current", v.Cur, 2)
    v = testkit.Aview(t, []string{"a_", "1", "2"})
    commands.CmdMerge(v, "1 :2 2")
    testkit.Check(t, "MERGE: underscore is not special", testkit.Joined(v), "1a_|2")
    testkit.Check(t, "MERGE message", testkit.MsgOf(v), "2 lines merged")
    v = testkit.Aview(t, []string{"1234", "5678", "x y", "z"})
    v.Cur = 3
    commands.CmdMerge(v, "2 :1")
    testkit.Check(t, "MERGE upward, blanks keep", testkit.Joined(v), "x2y4|z678")
    testkit.Check(t, "MERGE upward: current line", v.Cur, 2)
    v = testkit.Aview(t, []string{"a", "b", "c"})
    _, ok = commands.CmdMerge(v, "2 :2")
    testkit.Check(t, "MERGE overlapping", testkit.LastMsg(v, ok), "The lines to merge overlap the destination")
    // TYPE
    v = testkit.Aview(t, []string{"one", "two", "three"})
    v.Msgs = nil
    commands.CmdType(v, "2")
    testkit.Check(t, "TYPE 2", v.Msgs[0]+"/"+v.Msgs[1], "one/two")
    testkit.Check(t, "TYPE: the last line typed current (STAY OFF)", v.Cur, 2)
    v.Msgs = nil
    v.Cur = 1
    commands.CmdType(v, "* 2 3")
    testkit.Check(t, "TYPE * 2 3", v.Msgs[0]+"/"+v.Msgs[2], "ne/hr")
    r, _ := commands.CmdCancel(v, "")
    testkit.Check(t, "CANCEL", r, "CANCEL")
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
    testkit.Ut(t)
    testkit.Check(t, "IE is IEDIT", testkit.CmdName(editor.CmdLookup("ie")), "IEDIT")
    testkit.Check(t, "I is still INPUT", testkit.CmdName(editor.CmdLookup("i")), "INPUT")
    testkit.Check(t, "X is still XEDIT", testkit.CmdName(editor.CmdLookup("x")), "XEDIT")
    testkit.Check(t, "-p wins", macro.ProfileName("my.rc"), "my.rc")
    d, _ := filepath.EvalSymlinks(t.TempDir())
    t.Setenv("HOME", d)
    t.Setenv("IEDIT_PROFILE", "")
    t.Setenv("XEDIT_PROFILE", "")
    t.Setenv("IEDIT_CONFIG_PATH", "") // (the default path)
    t.Setenv("IEDIT_PATH", "")
    t.Setenv("XDG_CONFIG_HOME", "")
    testkit.Check(t, "no profile at all", macro.ProfileName(""), "")
    // the configuration directory: $XDG_CONFIG_HOME/iedit, ~/.config/iedit
    c, _ := config.ConfigDir()
    testkit.Check(t, "configDir", c, d+"/.config/iedit")
    os.MkdirAll(d+"/.config/iedit/macros", 0o755)
    testkit.Check(t, "its macros come first", macro.Dirs()[0], d+"/.config/iedit/macros")
    t.Setenv("IEDIT_SYNTAX", "")
    testkit.Check(t, "its syntax comes first", syntax.Dirs()[0], d+"/.config/iedit/syntax")
    t.Setenv("IEDIT_SYNTAX", "syntax")
    touch(t, d+"/.config/iedit/macros/profile.iedit")
    testkit.Check(t, "PROFILE macro in the config macros", macro.ProfileName(""), d+"/.config/iedit/macros/profile.iedit")
    testkit.Check(t, "-p names a macro", macro.ProfileName("profile"), d+"/.config/iedit/macros/profile.iedit")
    os.RemoveAll(d + "/.config/iedit/macros")
    touch(t, d+"/.ieditrc")
    testkit.Check(t, "~/.ieditrc is not a profile", macro.ProfileName(""), "")
    touch(t, d+"/.config/iedit/profile.xedit")
    testkit.Check(t, "profile.xedit", macro.ProfileName(""), d+"/.config/iedit/profile.xedit")
    touch(t, d+"/.config/iedit/profile.iedit")
    testkit.Check(t, "profile.iedit before it", macro.ProfileName(""), d+"/.config/iedit/profile.iedit")
    t.Setenv("XDG_CONFIG_HOME", d+"/xdg")
    c, _ = config.ConfigDir()
    testkit.Check(t, "$XDG_CONFIG_HOME", c, d+"/xdg/iedit")
    t.Setenv("XDG_CONFIG_HOME", "")
    configPathTests(t, d)
    t.Setenv("XEDIT_PROFILE", "x.rc")
    testkit.Check(t, "$XEDIT_PROFILE", macro.ProfileName(""), "x.rc")
    t.Setenv("IEDIT_PROFILE", "i.rc")
    testkit.Check(t, "$IEDIT_PROFILE first", macro.ProfileName(""), "i.rc")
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
    ed := config.EdDir()
    testkit.Check(t, "config path", strings.Join(config.ConfigPath(), " "),
        c+"/.iedit "+p+"/.iedit "+d+"/.config/iedit "+ed)
    touch(t, c+"/.iedit/profile.iedit")
    testkit.Check(t, "the profile in . first", macro.ProfileName(""), c+"/.iedit/profile.iedit")
    os.Remove(c + "/.iedit/profile.iedit")
    os.WriteFile(c+"/.iedit/searchpath", []byte("# only these\n\n  ../../x\n~/y\n/z\n"), 0o644)
    testkit.Check(t, "searchpath ends the search", strings.Join(config.ConfigPath(), " "),
        c+"/.iedit "+c+"/.iedit/../../x "+d+"/y /z "+ed)
    touch(t, c+"/.iedit/searchpath")
    testkit.Check(t, "an empty searchpath: only .", strings.Join(config.ConfigPath(), " "), c+"/.iedit "+ed)
    os.RemoveAll(c + "/.iedit")
    testkit.Check(t, "no ./.iedit: from the project", config.ConfigPath()[0], p+"/.iedit")
    t.Setenv("IEDIT_CONFIG_PATH", "/p::/q")
    testkit.Check(t, "$IEDIT_CONFIG_PATH", strings.Join(config.ConfigPath(), " "), "/p /q "+ed)
    t.Setenv("IEDIT_CONFIG_PATH", "")
}

// mac runs cmd (a macro): "ok" or "failed", then its messages.
func mac(v *editor.View, cmd string) string {
    v.Msgs = nil
    r := "failed"
    if _, ok := editor.Command(v, cmd, false, ""); ok {
        r = "ok"
    }
    for _, m := range v.Msgs {
        r += " | " + m
    }
    return r
}

// Macros: child processes speaking the line protocol (tests/macros).
func TestMacros(t *testing.T) {
    testkit.Ut(t)
    t.Setenv("IEDIT_PATH", "tests/macros:macros")
    v := testkit.Aview(t, []string{"line one", "line two", "line three", "line four", "line five"})
    editor.BeginStep(v)
    testkit.Check(t, "macro: CMD, EXTRACT, MSG, return codes", mac(v, "tbasic"),
        "ok | line 3: line three | Unknown command: frobnicate | "+
            "Target not found | Invalid operand: x | TOF reached | "+
            "rcs -3 2 5 0 1 | cmd extract: 0 | Invalid QUERY operand: nosuchitem | "+
            "bad extract: None rc 5 | 5 occurrence(s) changed on 5 line(s) | "+
            "change msgs: 5 occurrence(s) changed on 5 line(s)")
    editor.EndStep(v)
    testkit.Check(t, "macro: its changes", testkit.Joined(v), "LINE one|LINE two|LINE three|LINE four|LINE five")
    commands.CmdUndo(v, "")
    testkit.Check(t, "macro: one undo step", testkit.Joined(v), "line one|line two|line three|line four|line five")
    testkit.Check(t, "macro: failing, stderr shown", mac(v, "tfail"), "failed | tfail: first problem | tfail: second problem")
    testkit.Check(t, "macro: changes before failing are kept", v.Cur, 2)
    testkit.Check(t, "macro in sh, with args", mac(v, "tsh x y"), "ok | sh saw: line two (x y)")
    testkit.Check(t, "macro: nested, rc passed up", mac(v, "tnest"),
        "ok | sh saw: line two (a b) | tfail: first problem | tfail: second problem | nested rc 0, then 4")
    testkit.Check(t, "macro: arguments (a trailing blank is the string's)", mac(v, "targs  one  two "), "ok | args [one  two ] argv ['one', 'two']")
    mac(v, "tnoread")
    testkit.Check(t, "macro that does not read its reply", v.Cur, 3)
    testkit.Check(t, "macro: unknown request", mac(v, "macro tbadreq"), "ok | unknown request: RC -1")
    testkit.Check(t, "macro: not executable", mac(v, "tnoexec"), "failed | Macro is not executable: tests/macros/tnoexec.iedit")
    testkit.Check(t, "MACRO: not found", mac(v, "macro nosuch"), "failed | Macro not found: nosuch")
    // a macro that is a list of commands: each line run, comments and
    // blank lines skipped, a failing line said and the rest run
    v.Cur = 1
    editor.BeginStep(v)
    rl := mac(v, "cmdlist")
    editor.EndStep(v)
    testkit.Check(t, "macro: a list of commands", rl+" "+testkit.Q(v, "linend"),
        "failed | cmdlist line 6: Unknown command: NOSUCHCOMMAND LINEND ON ;")
    testkit.Check(t, "macro: the list's changes", v.Lt(2), ">line two")
    commands.CmdUndo(v, "")
    testkit.Check(t, "macro: a list is one undo step", v.Lt(2), "line two")
    commands.SetCommand(v, "linend on #")
    rq, okq := editor.Command(v, "cmdquit", false, "")
    testkit.Check(t, "macro: a list's QUIT ends it", fmt.Sprint(rq, " ", okq, " ", v.Cur), "QUIT true 2")
    testkit.Check(t, "unknown command, no macro", mac(v, "nosuch"), "failed | Unknown command: nosuch")
    testkit.Check(t, "COMMAND: built-ins only", mac(v, "command tsh"), "failed | Unknown command: tsh")
    r, _ := editor.Command(v, "tquit", false, "")
    testkit.Check(t, "macro: QUIT takes effect at the end", r+" "+testkit.MsgOf(v), "QUIT still running after QQUIT")
    // SET MACRO ON: a macro comes before a built-in command of its name
    top := "tests/macros/top.iedit"
    os.WriteFile(top, []byte("#!/bin/sh\necho 'MSG macro TOP'\nread r\n"), 0o755)
    t.Cleanup(func() { os.Remove(top) })
    testkit.Check(t, "SET MACRO OFF: built-in first", mac(v, "top"), "ok")
    commands.SetCommand(v, "macro on")
    testkit.Check(t, "SET MACRO ON: macro first", mac(v, "top"), "ok | macro TOP")
    commands.SetCommand(v, "macro off")
    // the sample macros
    v.Cur = 2
    mac(v, "center")
    testkit.Check(t, "CENTER", v.Lt(2), strings.Repeat(" ", 32)+"line two")
    testkit.Check(t, "WHERE", mac(v, "where"), "ok | target_test: line 2 of 5, column 1, 1 change(s)")
    // profiles: a plain one that QUITs (the rest is not run), and a macro
    v = testkit.Aview(t, []string{"a"})
    r, _ = macro.RunProfile(v, "tests/quit.ieditrc")
    testkit.Check(t, "profile QUIT", fmt.Sprintf("%s %v %v", r, v.Stay, v.Wrap), "QUIT true false")
    v.Msgs = nil
    r, _ = macro.RunProfileArgs(v, "tests/macros/tprofsh.iedit", "f.txt (noprof")
    testkit.Check(t, "profile macro", fmt.Sprintf("%q %v %s", r, v.Stay, testkit.MsgOf(v)), `"" true profile args: f.txt (noprof`)
    r, _ = macro.RunProfileArgs(v, "tests/macros/tprofsh.iedit", "quitme")
    testkit.Check(t, "profile macro QUIT", r, "QUIT")
    _, ok := macro.RunProfile(v, "tests/nosuch.rc")
    testkit.Check(t, "no such profile", fmt.Sprint(ok, " ", testkit.MsgOf(v)), "true Cannot open the profile tests/nosuch.rc")
}

// The status row: the macros running, by name (no directory or .iedit),
// outermost first, after the cursor's place; the innermost end kept when
// the chain is long; nothing when none runs.
func TestMacroStatusName(t *testing.T) {
    testkit.Ut(t)
    testkit.Check(t, "a name", macro.ShortName("pgrep"), "pgrep")
    testkit.Check(t, "a profile's path", macro.ShortName("/home/u/.config/iedit/macros/profile.iedit"), "profile")
    testkit.Check(t, "an XEDIT macro", macro.ShortName("old.xedit"), "old")
    v := testkit.Aview(t, []string{"a"})
    stat := func(cols int) string {
        fs, _, _ := screen.Layout(v, 1, 1, 12, cols, "draw")
        for _, f := range fs {
            if f.Id.Kind == "MACRO" {
                return fmt.Sprint(f.Col, " ", f.Text)
            }
        }
        return "none"
    }
    t.Cleanup(func() { editor.MacroNames = nil })
    testkit.Check(t, "no macro", stat(60), "none")
    editor.MacroNames = []string{"outer", "inner"}
    testkit.Check(t, "two, nested", stat(60), "19 Macro outer > inner")
    editor.MacroNames = []string{"outer", "middle", "innermost"}
    testkit.Check(t, "too long: the outer names left out", stat(60), "19 Macro ... > innermost")
    testkit.Check(t, "... fewer left out with more room", stat(68), "19 Macro ... > middle > innermost")
    testkit.Check(t, "... none with room for all", stat(70), "19 Macro outer > middle > innermost")
}

// A Python macro finds iedit.py, the editor's own, whatever the macro
// path is: IEDIT_PATH or SET MACROPATH without the editor's macros.
func TestMacroPyPathOwn(t *testing.T) {
    testkit.Ut(t)
    testkit.HelpHere(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/pyhi.iedit", "#!/usr/bin/env python3\nimport iedit\n"+
        "v = iedit.extract(\"/size/\")\niedit.msg(\"py size \" + v[\"size\"][0])\n")
    os.Chmod(d+"/pyhi.iedit", 0o755)
    t.Setenv("IEDIT_PATH", d)
    v := testkit.Aview(t, []string{"a", "b"})
    testkit.Check(t, "IEDIT_PATH alone: iedit.py found", mac(v, "pyhi"), "ok | py size 2")
    t.Setenv("IEDIT_PATH", "")
    commands.SetCommand(v, "macropath "+d)
    t.Cleanup(func() { macro.Path = nil })
    testkit.Check(t, "SET MACROPATH without *: iedit.py found", mac(v, "pyhi"), "ok | py size 2")
    n := 0
    for _, x := range macro.PyPath() {
        if strings.HasSuffix(x, "/macros") && config.IsDir(x) && x != d {
            n++
        }
    }
    testkit.Check(t, "the editor's macros on PYTHONPATH once", n, 1)
}

// A macro that is a list of commands takes a profile's sections as
// conditions on the file: [all], [file], [syntax], [dir] (a relative one
// the macro's directory); [startup] and INHERIT are said, and skipped.
func TestMacroListSections(t *testing.T) {
    testkit.Ut(t)
    testkit.HelpHere(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/x.go", "package x\n")
    testkit.WriteFile(t, d+"/secs.iedit", `# sections
SET LINEND ON !
[file *.txt]
SET LINEND ON @
[file *.go]
SET WRAP ON
[syntax go]
SET STAY ON
[syntax python]
SET VARBLANK ON
[dir .]
SET HEX ON
[startup]
SET NUMBER ON
[all]
INHERIT
SET SPILL ON
`)
    t.Setenv("IEDIT_PATH", d)
    v := editor.LoadFile(d+"/x.go", false)
    r := mac(v, "secs")
    got := []string{r}
    for _, i := range []string{"linend", "wrap", "stay", "varblank", "hex", "number", "spill"} {
        got = append(got, testkit.Q(v, i))
    }
    testkit.Check(t, "sections in a macro", strings.Join(got, " | "),
        "failed | secs line 13: [startup] is a profile's, not a macro's: its lines are skipped | "+
            "secs line 16: INHERIT is a profile's, not a macro's | "+
            "LINEND ON ! | WRAP ON | STAY ON | VARBLANK OFF | HEX OFF | NUMBER OFF | SPILL ON")
    // [dir .]: the macro's own directory, the editor's current one here
    wd, _ := os.Getwd()
    os.Chdir(d)
    defer os.Chdir(wd)
    mac(v, "secs")
    testkit.Check(t, "[dir .] in a macro: its own directory", testkit.Q(v, "hex"), "HEX ON")
}

// A macro's CMD whose command takes away the messages shown (a macro it
// runs doing READ) gives the messages there are, not a run-time error.
func TestMacroCmdMessagesGone(t *testing.T) {
    testkit.Ut(t)
    old := editor.Commands
    t.Cleanup(func() { editor.Commands = old })
    editor.Commands = append(append([]editor.CmdEntry(nil), editor.Commands...), editor.CmdEntry{Name: "ZZCLEAR", Min: 7, Fn: func(v *editor.View, s string) (string, bool) {
        v.Msgs = nil
        editor.Msg(v, "after")
        return editor.Succeed()
    }})
    v := testkit.Aview(t, []string{"a"})
    v.Msgs = []string{"one", "two", "three"}
    m := &macro.Run{Cv: v}
    rep := &macro.Reply{}
    m.Cmd("zzclear", rep)
    testkit.Check(t, "the messages there are", strings.Join(rep.Msgs, "|"), "after")
}
