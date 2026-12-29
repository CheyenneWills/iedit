package commands_test

import (
    "fmt"
    "os"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/lsp"
    "iedit/internal/macro"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// COPY, MOVE and DUPLICATE take the lines in the scope only: with
// SCOPE DISPLAY (ALL), the lines shown.
func TestScopeCopyMove(t *testing.T) {
    testkit.Ut(t)
    lines := []string{"a1", "b1", "a2", "b2", "a3", "a4"}
    v := testkit.Aview(t, lines)
    testkit.Bc(v, "all /a/")
    v.Cur = 1
    testkit.Check(t, "COPY 2", testkit.Bc(v, "copy 2 :6"), "a1|b1|a2|b2|a3|a4|a1|a2")
    testkit.Check(t, "COPY message", testkit.MsgOf(v), "2 line(s) copied")

    v = testkit.Aview(t, lines)
    testkit.Bc(v, "all /a/")
    v.Cur = 1
    testkit.Check(t, "MOVE 2", testkit.Bc(v, "move 2 :6"), "b1|b2|a3|a4|a1|a2")
    testkit.Check(t, "MOVE: the last moved line current", v.Lt(v.Cur), "a2")

    v = testkit.Aview(t, lines)
    testkit.Bc(v, "all /a/")
    v.Cur = 3
    testkit.Check(t, "MOVE 2 up", testkit.Bc(v, "move 2 :1"), "a1|a2|a3|b1|b2|a4")
    testkit.Check(t, "MOVE up: the last moved line current", v.Lt(v.Cur), "a3")

    v = testkit.Aview(t, lines)
    testkit.Bc(v, "all /a/")
    v.Cur = 1
    testkit.Check(t, "MOVE into itself", testkit.Bc(v, "move 3 :3"), "ERROR Cannot move lines into themselves")

    v = testkit.Aview(t, lines)
    testkit.Bc(v, "all /a/")
    v.Cur = 1
    testkit.Check(t, "DUPLICAT 1 2", testkit.Bc(v, "dup 1 2"), "a1|b1|a2|a1|a2|b2|a3|a4")

    v = testkit.Aview(t, lines)
    v.Cur = 1
    testkit.Check(t, "SCOPE ALL: every line", testkit.Bc(v, "move 2 :6"), "a2|b2|a3|a4|a1|b1")
}

// Columns past MAX_COLUMN are refused, not padded out to.
func TestTooFarColumns(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc", "def"})
    testkit.Check(t, "CLOCATE", testkit.Bc(v, "clocate :2147483647"), "ERROR Too far: column 2147483647 (at most 1000000)")
    testkit.Check(t, "MARK BOX", testkit.Bc(v, ":1 mark box 1 :2147483647"), "ERROR Too far: column 2147483647 (at most 1000000)")
    testkit.Check(t, "SET ZONE", testkit.Bc(v, "set zone 1 2147483647"), "ERROR Too far: column 2147483647 (at most 1000000)")
    testkit.Check(t, "ZONE as it was", fmt.Sprint(v.ZoneL, v.ZoneR), "1 0")
}

// A read-only file: JOURNAL RECOVER keeps the journal, SORT leaves the
// selection levels and tags, PUTD puts nothing, DELETE keeps nothing for
// RECOVER.
func TestReadonlyLeaks(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f.txt", "c\nb\na\n")
    v := editor.LoadFile(d+"/f.txt", false)
    editor.Ring = []*editor.View{v}
    t.Cleanup(func() { editor.Ring = nil })
    v.Fd.Lines[0].Sel, v.Fd.Lines[2].Sel = 3, 5
    v.Fd.Lines[0].Tag = true
    testkit.Bc(v, "set readonly on")
    v.Cur = 1
    testkit.Check(t, "SORT refused", testkit.Bc(v, "sort * a 1 1"), "ERROR "+editor.RoMessage)
    testkit.Check(t, "levels and tags as they were", fmt.Sprintf("%s %v", sels(v, 1, 2, 3), v.Fd.Lines[0].Tag), "305 true")

    v.Fd.Lines[0].Sel, v.Fd.Lines[2].Sel = 0, 0
    commands.PutBuffer, editor.RecoverBuf = nil, nil
    v.Cur = 1
    testkit.Check(t, "PUTD refused", testkit.Bc(v, "putd 1 "+d+"/put.txt"), "ERROR "+editor.RoMessage)
    _, err := os.Stat(d + "/put.txt")
    testkit.Check(t, "no put file", os.IsNotExist(err), true)
    v.Cur = 1
    testkit.Bc(v, "delete 1")
    testkit.Check(t, "nothing kept for RECOVER", len(editor.RecoverBuf), 0)

    j := &editor.JInfo{Recover: d + "/old.journal"}
    testkit.WriteFile(t, j.Recover, "IEDIT JOURNAL 1\nx\nx\nx\nR 1\nchanged\n")
    r, ok := editor.JournalRecover(v, j)
    testkit.Check(t, "JOURNAL RECOVER refused", fmt.Sprint(r, ok, " ", testkit.MsgOf(v)), "false "+editor.RoMessage)
    _, err = os.Stat(j.Recover)
    testkit.Check(t, "the journal kept", err == nil, true)
}

// SHIFT LEFT on a BOX block with a tab in it: the tab is made blanks,
// and the box keeps its width.
func TestBoxShiftTab(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"ab\tcdef"})
    v.Fd.Tabsin = 4
    v.Fd.Lines[0].Text = editor.TabExpand(v, "ab\tcdef")
    testkit.MarkEnds(v, "BOX", 1, 2, 1, 6)
    testkit.Bc(v, "shift left 2 block")
    testkit.Check(t, "shifted, the line's length kept", fmt.Sprintf("%q", v.Lt(1)), fmt.Sprintf("%q", "a cd  ef"))
}

// QUERY of an item that takes no operands, given one; MSGMODE's second
// word; SET CURDIR with more after a quoted name; no operand at all.
func TestOperandChecks(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    testkit.Check(t, "QUERY ZONE foo", testkit.Bc(v, "query zone foo"), "ERROR Invalid operand: foo")
    testkit.Check(t, "QUERY SYNONYM x", testkit.Bc(v, "query synonym x") != "ERROR Invalid operand: x", true)
    testkit.Check(t, "MSGMODE ON JUNK", testkit.Bc(v, "set msgmode on junk"), "ERROR Invalid operand: junk")
    testkit.Check(t, "MSGMODE ON SHORT", testkit.Bc(v, "set msgmode on short"), "a")
    testkit.Check(t, "CURDIR junk", testkit.Bc(v, `set curdir "/tmp" junk`), "ERROR Invalid operand: junk")
    testkit.Check(t, "WRAP alone", testkit.Bc(v, "set wrap"), "ERROR Missing operand(s)")
    testkit.Check(t, "WRAP ON X", testkit.Bc(v, "set wrap on x"), "ERROR Invalid operand: on x")
}

// LEFT past column 1, and text typed there: the columns before 1 are not
// the line's.
func TestLeftPastColumn1(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abcdef"})
    testkit.Bc(v, "left 3")
    testkit.Check(t, "LEFT 3", v.Hshift, -3)
    commands.MergeLine(v, 1, "...XYcdef", 0, nil)
    testkit.Check(t, "typed from column -2", v.Lt(1), "XYcdef")
    commands.MergeLine(v, 1, "..", 0, nil)
    testkit.Check(t, "typed before column 1 only", v.Lt(1), "XYcdef")
}

// A key's commands: COMMAND is not abbreviated (as the command table
// has it), and abbreviations resolve as the editor resolves them.
func TestKeyMovesResolve(t *testing.T) {
    testkit.Ut(t)
    for c, want := range map[string]bool{
        "COMMAND NEXT": true, "COMMAND SPLTJOIN": false, "COMM SPLTJOIN": true,
        "B": true, "TOP": true, "TO": true, "C/a/b/": false, "N 2": true, "SOS MAKECURR": true,
        "SOS LINEADD": false,
    } {
        testkit.Check(t, c, commands.KeyMovesLine(c), want)
    }
}

// ~ in a file name: with nothing after it, or a user's name.
func TestTildeArg(t *testing.T) {
    testkit.Ut(t)
    h, _ := os.UserHomeDir()
    for in, want := range map[string]string{"~": h, "~ ": h, "~/x": h + "/x", `\~`: "~"} {
        got, _ := editor.FileidArg(utils.Scan(in))
        testkit.Check(t, in, got, want)
    }
}

// A line name set on Top or End of File: locating it makes that line
// current, and it stays there as lines come and go.
func TestPointTofEof(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c"})
    v.Cur = 0
    testkit.Bc(v, "set point .top")
    v.Cur = 4
    testkit.Bc(v, "set point .end")
    v.Cur = 2
    testkit.Check(t, "LOCATE .top", fmt.Sprint(testkit.Bc(v, "locate .top"), " ", v.Cur), "a|b|c 0")
    testkit.Bc(v, "input x")
    testkit.Check(t, "LOCATE .end", fmt.Sprint(testkit.Bc(v, "locate .end"), " ", v.Cur), "x|a|b|c 5")
    v.Cur = 2
    testkit.Bc(v, "delete 1")
    testkit.Check(t, "LOCATE .end after DELETE", fmt.Sprint(testkit.Bc(v, "locate .end"), " ", v.Cur), "x|b|c 4")
}

// SET MACROPATH path (as PATH: colons; . or empty the current directory
// when a macro is looked for; * the path without it) replaces the macro
// path, $IEDIT_PATH too; OFF goes back.
func TestMacropath(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    os.MkdirAll("sub", 0o755)
    testkit.WriteFile(t, "here.iedit", "MSG here\n")
    testkit.WriteFile(t, "sub/there.iedit", "MSG there\n")
    testkit.WriteFile(t, "sub/here.iedit", "MSG here too\n")
    t.Setenv("IEDIT_PATH", d+"/sub")
    v := testkit.Aview(t, []string{"a"})
    f, _ := macro.File("HERE")
    testkit.Check(t, "not set: $IEDIT_PATH", f, d+"/sub/here.iedit")
    testkit.Bc(v, "set macropath .:~")
    h, _ := os.UserHomeDir()
    testkit.Check(t, "QUERY MACROPATH", testkit.Q(v, "macropath"), "MACROPATH "+d+" | MACROPATH "+h)
    f, _ = macro.File("HERE")
    testkit.Check(t, "the current directory's first", f, d+"/here.iedit")
    _, ok := macro.File("THERE")
    testkit.Check(t, "$IEDIT_PATH replaced", ok, false)
    os.Chdir("sub")
    _, ok = macro.File("THERE")
    testkit.Check(t, ". follows the current directory", ok, true)
    os.Chdir(d)
    testkit.Bc(v, "set macropath :*")
    testkit.Check(t, "empty is . ; * the path without it", testkit.Q(v, "macropath"), "MACROPATH "+d+" | MACROPATH "+d+"/sub")
    testkit.Bc(v, "set macropath *:.")
    f, _ = macro.File("HERE")
    testkit.Check(t, "* first", f, d+"/sub/here.iedit")
    testkit.Check(t, "no operand", testkit.Bc(v, "set macropath"), "ERROR Missing operand(s)")
    testkit.Bc(v, "set macropath off")
    _, ok = macro.File("THERE")
    testkit.Check(t, "OFF: $IEDIT_PATH again", ok, true)
}

// [dir path ...]: the editor's current directory is one of them or
// below one; a relative one is the profile's directory's.
func TestProfileDirSection(t *testing.T) {
    testkit.Ut(t)
    d := editor.Canonical(t.TempDir())
    os.MkdirAll(d+"/proj/src", 0o755)
    os.MkdirAll(d+"/other", 0o755)
    testkit.WriteFile(t, d+"/proj/prof", "[dir .]\nSET STAY ON\n[dir "+d+"/other]\nSET WRAP ON\n")
    for _, c := range []struct{ dir, want string }{
        {d + "/proj", "true false"}, {d + "/proj/src", "true false"},
        {d + "/other", "false true"}, {d, "false false"},
    } {
        t.Chdir(c.dir)
        testkit.WriteFile(t, "f.txt", "x\n")
        v := editor.LoadFile("f.txt", false)
        v.Stay, v.Wrap = false, false
        macro.RunProfile(v, d+"/proj/prof")
        testkit.Check(t, "[dir] in "+c.dir, fmt.Sprint(v.Stay, " ", v.Wrap), c.want)
    }
}

// pathSplit: colons as in PATH; a backslash makes the next character the
// name's; blanks at either end of the whole left out unless escaped.
func TestPathSplit(t *testing.T) {
    for in, want := range map[string]string{
        ".:*":        ".|*",
        ":*":         "|*",
        "a::b:":      "a||b|",
        "/my dir:/b": "/my dir|/b",
        `/c\:d:/e`:   "/c:d|/e",
        `/f\\g`:      `/f\g`,
        "  /x:/y  ":  "/x|/y",
        `/x:/y\ `:    "/x|/y ",
        `\ /lead`:    " /lead",
        `/end\`:      `/end\`,
    } {
        testkit.Check(t, in, strings.Join(macro.PathSplit(in), "|"), want)
    }
}

// ~ in a file name typed in a Latin-1 file: the home directory (not
// ASCII) is the same once the name is made UTF-8.
func TestTildeCodec(t *testing.T) {
    testkit.Ut(t)
    h := t.TempDir() + "/hé"
    t.Setenv("HOME", h)
    v := testkit.Aview(t, []string{"a"})
    v.Codec = editor.NewCodec("LATIN1")
    editor.TgtFor(v)
    got, _ := editor.FileidArg(utils.Scan("~/f.txt"))
    testkit.Check(t, "~/f.txt", editor.TypedName(v, got), h+"/f.txt")
}

// The second review's operand checks: SET TRUNC and VERIFY past
// MAX_COLUMN, SYNONYM abbreviation 0, CANCEL and CURSOR with more than
// they take, RGTLEFT's operand checked even when it puts the text back.
func TestReview2Operands(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc"})
    far := "ERROR Too far: column 2147483647 (at most 1000000)"
    testkit.Check(t, "SET TRUNC", testkit.Bc(v, "set trunc 2147483647"), far)
    testkit.Check(t, "SET VERIFY", testkit.Bc(v, "set verify 1 2147483647"), far)
    testkit.Check(t, "SET SYNONYM n 0", testkit.Bc(v, "set synonym zz 0 top"), "ERROR Invalid operand: 0")
    testkit.Check(t, "CANCEL junk", testkit.Bc(v, "cancel junk"), "ERROR Invalid operand: junk")
    testkit.Check(t, "CURSOR FILE 1 1 junk", testkit.Bc(v, "cursor file 1 1 junk"), "ERROR Invalid operand: junk")
    testkit.Check(t, "CURSOR FILE 1 x", testkit.Bc(v, "cursor file 1 x"), "ERROR Invalid operand: x")
    testkit.Check(t, "CURSOR SCREEN 1 x", testkit.Bc(v, "cursor screen 1 x"), "ERROR Invalid operand: x")
    testkit.Check(t, "CURSOR CMDLINE x", testkit.Bc(v, "cursor cmdline x"), "ERROR Invalid operand: x")
    testkit.Check(t, "CURSOR HOME junk", testkit.Bc(v, "cursor home junk"), "ERROR Invalid operand: junk")
    testkit.Check(t, "CURSOR FILE 1 2", testkit.Bc(v, "cursor file 1 2"), "abc")
    v.Hshift = 5
    testkit.Check(t, "RGTLEFT junk, shifted", testkit.Bc(v, "rgtleft junk"), "ERROR Invalid operand: junk")
    testkit.Check(t, "... nothing changed", v.Hshift, 5)
}

// A STREAM paste and EXPAND respect TRUNC (and say "Truncated").
func TestTruncStreamExpand(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abcdef"})
    testkit.Bc(v, "set trunc 8")
    v.Aidpos = []int{1, 3}
    v.Msgs = nil
    commands.PasteLines(v, "STREAM", []string{"XYZW"}, true)
    testkit.Check(t, "STREAM paste cut at TRUNC", fmt.Sprint(testkit.Joined(v), " ", testkit.MsgOf(v)), "abXYZWcd Truncated")
    v = testkit.Aview(t, []string{"a\tbcdefgh"})
    testkit.Bc(v, "set trunc 5")
    testkit.Bc(v, "expand 1")
    testkit.Check(t, "EXPAND past TRUNC", fmt.Sprint(len(v.Lt(1)) <= 5, " ", testkit.MsgOf(v)), "true Truncated")
}

// A language server's workspace edit to a read-only file is refused
// whole, before any of it is made, and reported as not applied.
func TestLspWseditReadonly(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"one", "two"})
    v.Fd.LspURI = "file:///tmp/x.go"
    v.Fd.Readonly = true
    we := utils.JObj{"changes": utils.JObj{"file:///tmp/x.go": utils.JArr{utils.JObj{
        "range":   utils.JObj{"start": utils.JObj{"line": 0.0, "character": 0.0}, "end": utils.JObj{"line": 0.0, "character": 3.0}},
        "newText": "ONE"}}}}
    n, nf, ok := lsp.ApplyWsedit(v, &lsp.Server{Enc: "utf-16"}, we)
    testkit.Check(t, "refused", fmt.Sprint(n, nf, ok, " ", testkit.Joined(v), " ", v.Fd.Alt), "0 0 false one|two 0")
}

// Tabs: tabGap (tabs to the last TABSIN column, then blanks); typing past
// the end of a line with TABSIN ON; the tab key (SOS TABF) with insert
// mode on pushes the text right, with it off only moves.
func TestTabsInsert(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"ab", "abcdef", "\tindented"})
    v.Fd.Tabsin = 4
    v.Fd.Lines[2].Text = editor.TabExpand(v, "\tindented") // (a file indented with tabs)
    show := func(s string) string { return strings.ReplaceAll(editor.TabCompress(s), "\t", "<T>") }
    testkit.Check(t, "tabGap 1..9", show(editor.TabGap(v, 1, 9)), "<T><T>")
    testkit.Check(t, "tabGap 1..8", show(editor.TabGap(v, 1, 8)), "<T>   ")
    testkit.Check(t, "tabGap 3..8", show(editor.TabGap(v, 3, 8)), "<T>   ")
    testkit.Check(t, "tabGap 6..8", show(editor.TabGap(v, 6, 8)), "  ")
    v.Fd.Tabsin = 0
    testkit.Check(t, "TABSIN OFF: blanks", show(editor.TabGap(v, 1, 9)), "        ")
    v.Fd.Tabsin = 4
    w := testkit.Aview(t, []string{"    blanks"})
    w.Fd.Tabsin = 4
    testkit.Check(t, "a file indented with blanks: blanks", show(editor.TabGap(w, 1, 9)), "        ")

    // typed past the end: "ab" + x at column 11
    commands.MergeLine(v, 1, "ab        x", 1, nil)
    testkit.Check(t, "typed past the end", show(v.Lt(1)), "ab<T><T>  x")
    // typed within the text: blanks there stay
    commands.MergeLine(v, 2, "ab  ef", 1, nil)
    testkit.Check(t, "blanks within the text kept", show(v.Lt(2)), "ab  ef")

    // SOS TABF, insert mode on: pushed to the next TABS column
    v.Fd.Lines[1].Text = "abcdef"
    v.Tabs = []int{1, 10, 20}
    editor.Scr.Insert = true
    t.Cleanup(func() { editor.Scr.Insert = false })
    v.Cur = 2
    testkit.Bc(v, "sos tabf", 2, 3)
    testkit.Check(t, "SOS TABF, insert: pushed", show(v.Lt(2)), "ab<T><T> cdef")
    editor.Scr.Insert = false
    v.Fd.Lines[1].Text = "abcdef"
    testkit.Bc(v, "sos tabf", 2, 3)
    testkit.Check(t, "SOS TABF, overtype: only moves", show(v.Lt(2)), "abcdef")
    editor.Scr.Insert = true
    testkit.Bc(v, "sos tabf", 2, 8)
    testkit.Check(t, "SOS TABF past the text: only moves", show(v.Lt(2)), "abcdef")
}

// QUIT (and CANCEL) on a changed file kept only in memory asks for
// QQUIT; SAVE makes it the file it was saved to.
func TestMemoryQuitSave(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    v := testkit.Aview(t, []string{"typed"})
    v.Fd.Memory = true
    v.Fname = "UNNAMED"
    v.Fd.Alt = 1
    editor.Ring = []*editor.View{v}
    t.Cleanup(func() { editor.Ring = nil })
    r, _ := commands.CmdQuit(v, "")
    testkit.Check(t, "QUIT changed memory file", fmt.Sprint(r, " ", testkit.MsgOf(v)), " File has been changed; type QQUIT to quit anyway")
    r, _ = commands.CmdQquit(v, "")
    testkit.Check(t, "QQUIT", r, "QUIT")
    testkit.Check(t, "SAVE", testkit.Bc(v, "save "+d+"/new.txt"), "typed")
    testkit.Check(t, "now that file, not in memory", fmt.Sprint(v.Fd.Memory, " ", v.Fname == d+"/new.txt", " ", v.Fd.Alt), "false true 0")
    testkit.Check(t, "SAVE again, plain", testkit.Bc(v, "save"), "typed")
}

// The tab key in a line's indentation, insert mode on, in a file
// indented with tabs (TABSIN 8, stops every 4): the indentation made
// again at its new width, tabs then blanks -- never blanks before a tab.
func TestTabPushIndent(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"\tfoo", "    bar", "\tbaz"})
    for i := range v.Fd.Lines {
        v.Fd.Lines[i].Text = editor.TabExpand(v, v.Fd.Lines[i].Text)
    }
    v.Tabs = []int{1, 5, 9, 13, 17, 21}
    show := func(l int) string { return strings.ReplaceAll(editor.TabCompress(v.Lt(l)), "\t", "<T>") }
    editor.TabPush(v, 1, 1, 5)
    testkit.Check(t, "<T>foo at 1: 12", show(1), "<T>    foo")
    editor.TabPush(v, 1, 13, 17)
    testkit.Check(t, "... at foo: 16", show(1), "<T><T>foo")
    editor.TabPush(v, 2, 5, 9)
    testkit.Check(t, "4 blanks bar: 8", show(2), "<T>bar")
    editor.TabPush(v, 3, 9, 13)
    testkit.Check(t, "<T>baz at baz: 12", show(3), "<T>    baz")
}

// SET INDENT: the tab keys go level by level (OFF: the TABS columns);
// SOS TABB with insert mode on pulls the text back over whitespace only,
// the indentation made again in a file indented with tabs.
func TestIndentTabs(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"\tfoo", "ab   cd", "x"})
    for i := range v.Fd.Lines {
        v.Fd.Lines[i].Text = editor.TabExpand(v, v.Fd.Lines[i].Text)
    }
    v.Tabs = []int{1, 10, 20, 30}
    show := func(l int) string { return strings.ReplaceAll(editor.TabCompress(v.Lt(l)), "\t", "<T>") }
    testkit.Check(t, "QUERY INDENT", testkit.Q(v, "indent"), "INDENT OFF")
    testkit.Check(t, "OFF: TABS", fmt.Sprint(editor.TabTarget(v, 1, 3, 1), editor.TabTarget(v, 1, 15, -1)), "10 10")
    testkit.Check(t, "SET INDENT x", testkit.Bc(v, "set indent x"), "ERROR Invalid operand: x")
    testkit.Bc(v, "set indent 4")
    testkit.Check(t, "QUERY INDENT 4", testkit.Q(v, "indent"), "INDENT 4")
    testkit.Check(t, "levels", fmt.Sprint(editor.TabTarget(v, 1, 3, 1), " ", editor.TabTarget(v, 1, 5, 1), " ", editor.TabTarget(v, 1, 5, -1), " ", editor.TabTarget(v, 1, 7, -1), " ", editor.TabTarget(v, 1, 1, -1)), "5 9 1 5 0")
    testkit.Bc(v, "set indent auto")
    testkit.Check(t, "QUERY INDENT AUTO", testkit.Q(v, "indent"), "INDENT AUTO")
    testkit.Bc(v, "set indent 4")

    editor.Scr.Insert = true
    t.Cleanup(func() { editor.Scr.Insert = false })
    v.Cur = 1
    testkit.Bc(v, "sos tabf", 1, 9)
    testkit.Check(t, "SOS TABF, level", show(1), "<T>    foo")
    testkit.Bc(v, "sos tabb", 1, 13)
    testkit.Check(t, "SOS TABB pulls back, the indentation made again", show(1), "<T>foo")
    testkit.Bc(v, "sos tabb", 1, 9)
    testkit.Check(t, "... again", show(1), "    foo")
    testkit.Bc(v, "sos tabb", 2, 6)
    testkit.Check(t, "SOS TABB in the text: back to the level, whitespace taken", show(2), "ab  cd")
    testkit.Bc(v, "sos tabb", 2, 5)
    testkit.Check(t, "... not past what is not whitespace", show(2), "abcd")
    testkit.Bc(v, "sos tabb", 3, 1)
    testkit.Check(t, "nothing before it: nothing", show(3), "x")
    editor.Scr.Insert = false
    testkit.Bc(v, "sos tabb", 2, 3)
    testkit.Check(t, "overtype: only moves", show(2), "abcd")
}

// Enter with insert mode on (NEWLINE): the line split at the cursor; at
// the start or in the indentation, a blank line above; with AUTOINDENT,
// the new line indented as it would be, in the file's style.
func TestNewlineAt(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"hello world", "    indented text", "x"})
    col, ok := editor.NewlineAt(v, 1, 7)
    testkit.Check(t, "split", fmt.Sprint(testkit.Joined(v), " ", col, ok), "hello|world|    indented text|x 1 true")
    col, _ = editor.NewlineAt(v, 3, 3)
    testkit.Check(t, "in the indentation: a line above", fmt.Sprint(testkit.Joined(v), " ", col), "hello|world||    indented text|x 3")
    v.Autoindent = true
    col, _ = editor.NewlineAt(v, 4, 14)
    testkit.Check(t, "AUTOINDENT: the new line indented", fmt.Sprint(testkit.Joined(v), " ", col), "hello|world||    indented|    text|x 5")
    col, _ = editor.NewlineAt(v, 6, 2)
    testkit.Check(t, "past the end of a line (indented as x is)", fmt.Sprint(testkit.Joined(v), " ", col), "hello|world||    indented|    text|x| 1")
}

// joinAt (Del at the end of a line, Backspace at the start of the next):
// the next line joined at the column, its leading whitespace left out.
func TestJoinAt(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"    indented", "    text", "abc", "", "x"})
    editor.JoinAt(v, 1, 13)
    testkit.Check(t, "at the end", testkit.Joined(v), "    indentedtext|abc||x")
    editor.JoinAt(v, 2, 6)
    testkit.Check(t, "past the end: at the cursor; an empty line", testkit.Joined(v), "    indentedtext|abc|x")
    editor.JoinAt(v, 2, 6)
    testkit.Check(t, "past the end, a gap", testkit.Joined(v), "    indentedtext|abc  x")
    v.Fd.Readonly = true
    testkit.Check(t, "read-only", fmt.Sprint(editor.JoinAt(v, 1, 17), " ", testkit.Joined(v)), "false     indentedtext|abc  x")
}

// XEDIT_DIFFERENCES fixes: EXTRACT /PENDING/ operands (3WW57: 3, 57),
// /SYNONYM name/ .4 the line end, /ENTER/ undefined: nothing; no-effect
// options in capitals; HEX for string operands; LENGTH in columns; MOVE
// with STAY ON; NOHIGH from NOH; SYNONYM LINEN; QUERY PREFIX S.
func TestXeditDiffs(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"1", "2", "3", "4", "5", "6", "7", "8"})
    v.Cur = 6
    testkit.Bc(v, "set pending block 3WW57")
    r, _ := commands.QueryGet(v, "pending block * :2 +5")
    testkit.Check(t, "PENDING", fmt.Sprintf("%q", r.Vals), `["6" "WW" "WW" "BLOCK" "3" "57" ""]`)
    testkit.Bc(v, "set synonym linen ; zz 2 top;bottom")
    r, _ = commands.QueryGet(v, "synonym zz")
    testkit.Check(t, "SYNONYM LINEN; .4", fmt.Sprintf("%q", r.Vals), `["ZZ" "2" "top;bottom" ";"]`)
    r, _ = commands.QueryGet(v, "enter")
    testkit.Check(t, "ENTER undefined: EXTRACT nothing", fmt.Sprint(len(r.Vals), " ", testkit.Q(v, "enter")), "0 ENTER UNDEFINED")
    testkit.Bc(v, "set nulls on")
    testkit.Check(t, "SET NULLS on", testkit.Q(v, "nulls"), "NULLS ON")

    v = testkit.Aview(t, []string{"ab\tcd", "xyz"})
    v.Fd.Lines[0].Text = editor.TabExpand(v, "ab\tcd")
    v.Cur = 1
    testkit.Check(t, "LENGTH in characters, a tab one", testkit.Q(v, "length"), "LENGTH 5")
    testkit.Bc(v, "set hex on")
    v.Cur = 2
    testkit.Bc(v, "clocate :2")
    testkit.Bc(v, "cinsert x'4142'")
    testkit.Check(t, "CINSERT X'4142'", v.Lt(2), "xABy z"[:0]+"xAByz")
    v.Cur = 1
    testkit.Bc(v, "find x'78'")
    testkit.Check(t, "FIND X'78'", v.Cur, 2)
    testkit.Check(t, "bad hex", testkit.Bc(v, "cinsert x'414'"), "ERROR Invalid hexadecimal string: x'414'")

    v = testkit.Aview(t, []string{"a", "b", "c", "d", "e"})
    testkit.Bc(v, "set stay on")
    v.Cur = 1
    testkit.Bc(v, "move 2 :4")
    testkit.Check(t, "MOVE, STAY ON: the current line goes with the lines", fmt.Sprint(testkit.Joined(v), " ", v.Lt(v.Cur)), "c|d|a|b|e a")
    testkit.Bc(v, "set stay off")
    v.Cur = 1
    testkit.Bc(v, "move 2 :5")
    testkit.Check(t, "MOVE, STAY OFF: the last moved", fmt.Sprint(testkit.Joined(v), " ", v.Lt(v.Cur)), "a|b|e|c|d d")

    testkit.Check(t, "COLOR NO: ambiguous", testkit.Bc(v, "set color arrow red no"), "ERROR Invalid operand: no")
    testkit.Bc(v, "set color arrow red noh")
    r, _ = commands.QueryGet(v, "color arrow")
    testkit.Check(t, "NOH: NOHIGH", r.Vals[2], "NOHIGH")
    testkit.Check(t, "QUERY PREFIX S", testkit.Bc(v, "query prefix s"), "a|b|e|c|d")
}

// FIND looks at the start of the line, whatever ZONE is (as XEDIT's).
func TestFindIgnoresZone(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"top", "abcdef", "xxxxabcd"})
    testkit.Bc(v, "set zone 5 *")
    v.Cur = 1
    testkit.Bc(v, "find abc")
    testkit.Check(t, "FIND abc, ZONE 5 *", v.Cur, 2)
    v.Cur = 1
    testkit.Check(t, "FIND by column 5: not found", testkit.Bc(v, "find e"), "ERROR Target not found")
}
