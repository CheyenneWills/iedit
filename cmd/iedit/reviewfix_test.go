package main

import (
    "fmt"
    "os"
    "strings"
    "testing"
)

// COPY, MOVE and DUPLICATE take the lines in the scope only: with
// SCOPE DISPLAY (ALL), the lines shown.
func TestScopeCopyMove(t *testing.T) {
    ut(t)
    lines := []string{"a1", "b1", "a2", "b2", "a3", "a4"}
    v := aview(t, lines)
    bc(v, "all /a/")
    v.cur = 1
    check(t, "COPY 2", bc(v, "copy 2 :6"), "a1|b1|a2|b2|a3|a4|a1|a2")
    check(t, "COPY message", msgOf(v), "2 line(s) copied")

    v = aview(t, lines)
    bc(v, "all /a/")
    v.cur = 1
    check(t, "MOVE 2", bc(v, "move 2 :6"), "b1|b2|a3|a4|a1|a2")
    check(t, "MOVE: the last moved line current", v.lt(v.cur), "a2")

    v = aview(t, lines)
    bc(v, "all /a/")
    v.cur = 3
    check(t, "MOVE 2 up", bc(v, "move 2 :1"), "a1|a2|a3|b1|b2|a4")
    check(t, "MOVE up: the last moved line current", v.lt(v.cur), "a3")

    v = aview(t, lines)
    bc(v, "all /a/")
    v.cur = 1
    check(t, "MOVE into itself", bc(v, "move 3 :3"), "ERROR Cannot move lines into themselves")

    v = aview(t, lines)
    bc(v, "all /a/")
    v.cur = 1
    check(t, "DUPLICAT 1 2", bc(v, "dup 1 2"), "a1|b1|a2|a1|a2|b2|a3|a4")

    v = aview(t, lines)
    v.cur = 1
    check(t, "SCOPE ALL: every line", bc(v, "move 2 :6"), "a2|b2|a3|a4|a1|b1")
}

// Columns past MAX_COLUMN are refused, not padded out to.
func TestTooFarColumns(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abc", "def"})
    check(t, "CLOCATE", bc(v, "clocate :2147483647"), "ERROR Too far: column 2147483647 (at most 1000000)")
    check(t, "MARK BOX", bc(v, "mark box 1 1 2 2147483647"), "ERROR Too far: column 2147483647 (at most 1000000)")
    check(t, "SET ZONE", bc(v, "set zone 1 2147483647"), "ERROR Too far: column 2147483647 (at most 1000000)")
    check(t, "ZONE as it was", fmt.Sprint(v.zoneL, v.zoneR), "1 0")
}

// A read-only file: JOURNAL RECOVER keeps the journal, SORT leaves the
// selection levels and tags, PUTD puts nothing, DELETE keeps nothing for
// RECOVER.
func TestReadonlyLeaks(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/f.txt", "c\nb\na\n")
    v := loadFile(d+"/f.txt", false)
    ring = []*View{v}
    t.Cleanup(func() { ring = nil })
    v.fd.lines[0].sel, v.fd.lines[2].sel = 3, 5
    v.fd.lines[0].tag = true
    bc(v, "set readonly on")
    v.cur = 1
    check(t, "SORT refused", bc(v, "sort * a 1 1"), "ERROR "+roMessage)
    check(t, "levels and tags as they were", fmt.Sprintf("%s %v", sels(v, 1, 2, 3), v.fd.lines[0].tag), "305 true")

    v.fd.lines[0].sel, v.fd.lines[2].sel = 0, 0
    putBuffer, recoverBuf = nil, nil
    v.cur = 1
    check(t, "PUTD refused", bc(v, "putd 1 "+d+"/put.txt"), "ERROR "+roMessage)
    _, err := os.Stat(d + "/put.txt")
    check(t, "no put file", os.IsNotExist(err), true)
    v.cur = 1
    bc(v, "delete 1")
    check(t, "nothing kept for RECOVER", len(recoverBuf), 0)

    j := &JInfo{recover: d + "/old.journal"}
    writeFile(t, j.recover, "IEDIT JOURNAL 1\nx\nx\nx\nR 1\nchanged\n")
    r, ok := journalRecover(v, j)
    check(t, "JOURNAL RECOVER refused", fmt.Sprint(r, ok, " ", msgOf(v)), "false "+roMessage)
    _, err = os.Stat(j.recover)
    check(t, "the journal kept", err == nil, true)
}

// SHIFT LEFT on a BOX block with a tab in it: the tab is made blanks,
// and the box keeps its width.
func TestBoxShiftTab(t *testing.T) {
    ut(t)
    v := aview(t, []string{"ab\tcdef"})
    v.fd.tabsin = 4
    v.fd.lines[0].text = tabExpand(v, "ab\tcdef")
    bc(v, "mark box 1 2 1 6")
    bc(v, "shift left 2 block")
    check(t, "shifted, the line's length kept", fmt.Sprintf("%q", v.lt(1)), fmt.Sprintf("%q", "a cd  ef"))
}

// QUERY of an item that takes no operands, given one; MSGMODE's second
// word; SET CURDIR with more after a quoted name; no operand at all.
func TestOperandChecks(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    check(t, "QUERY ZONE foo", bc(v, "query zone foo"), "ERROR Invalid operand: foo")
    check(t, "QUERY SYNONYM x", bc(v, "query synonym x") != "ERROR Invalid operand: x", true)
    check(t, "MSGMODE ON JUNK", bc(v, "set msgmode on junk"), "ERROR Invalid operand: junk")
    check(t, "MSGMODE ON SHORT", bc(v, "set msgmode on short"), "a")
    check(t, "CURDIR junk", bc(v, `set curdir "/tmp" junk`), "ERROR Invalid operand: junk")
    check(t, "WRAP alone", bc(v, "set wrap"), "ERROR Missing operand(s)")
    check(t, "WRAP ON X", bc(v, "set wrap on x"), "ERROR Invalid operand: on x")
}

// LEFT past column 1, and text typed there: the columns before 1 are not
// the line's.
func TestLeftPastColumn1(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abcdef"})
    bc(v, "left 3")
    check(t, "LEFT 3", v.hshift, -3)
    mergeLine(v, 1, "...XYcdef", 0, nil)
    check(t, "typed from column -2", v.lt(1), "XYcdef")
    mergeLine(v, 1, "..", 0, nil)
    check(t, "typed before column 1 only", v.lt(1), "XYcdef")
}

// A key's commands: COMMAND is not abbreviated (as the command table
// has it), and abbreviations resolve as the editor resolves them.
func TestKeyMovesResolve(t *testing.T) {
    ut(t)
    for c, want := range map[string]bool{
        "COMMAND NEXT": true, "COMMAND SPLTJOIN": false, "COMM SPLTJOIN": true,
        "B": true, "TOP": true, "TO": true, "C/a/b/": false, "N 2": true, "SOS MAKECURR": true,
        "SOS LINEADD": false,
    } {
        check(t, c, keyMovesLine(c), want)
    }
}

// ~ in a file name: with nothing after it, or a user's name.
func TestTildeArg(t *testing.T) {
    ut(t)
    h, _ := os.UserHomeDir()
    for in, want := range map[string]string{"~": h, "~ ": h, "~/x": h + "/x", `\~`: "~"} {
        got, _ := fileidArg(scan(in))
        check(t, in, got, want)
    }
}

// A line name set on Top or End of File: locating it makes that line
// current, and it stays there as lines come and go.
func TestPointTofEof(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c"})
    v.cur = 0
    bc(v, "set point .top")
    v.cur = 4
    bc(v, "set point .end")
    v.cur = 2
    check(t, "LOCATE .top", fmt.Sprint(bc(v, "locate .top"), " ", v.cur), "a|b|c 0")
    bc(v, "input x")
    check(t, "LOCATE .end", fmt.Sprint(bc(v, "locate .end"), " ", v.cur), "x|a|b|c 5")
    v.cur = 2
    bc(v, "delete 1")
    check(t, "LOCATE .end after DELETE", fmt.Sprint(bc(v, "locate .end"), " ", v.cur), "x|b|c 4")
}

// SET MACROPATH path (as PATH: colons; . or empty the current directory
// when a macro is looked for; * the path without it) replaces the macro
// path, $IEDIT_PATH too; OFF goes back.
func TestMacropath(t *testing.T) {
    ut(t)
    d := t.TempDir()
    t.Chdir(d)
    os.MkdirAll("sub", 0o755)
    writeFile(t, "here.iedit", "MSG here\n")
    writeFile(t, "sub/there.iedit", "MSG there\n")
    writeFile(t, "sub/here.iedit", "MSG here too\n")
    t.Setenv("IEDIT_PATH", d+"/sub")
    v := aview(t, []string{"a"})
    f, _ := macroFile("HERE")
    check(t, "not set: $IEDIT_PATH", f, d+"/sub/here.iedit")
    bc(v, "set macropath .:~")
    h, _ := os.UserHomeDir()
    check(t, "QUERY MACROPATH", q(v, "macropath"), "MACROPATH "+d+" | MACROPATH "+h)
    f, _ = macroFile("HERE")
    check(t, "the current directory's first", f, d+"/here.iedit")
    _, ok := macroFile("THERE")
    check(t, "$IEDIT_PATH replaced", ok, false)
    os.Chdir("sub")
    _, ok = macroFile("THERE")
    check(t, ". follows the current directory", ok, true)
    os.Chdir(d)
    bc(v, "set macropath :*")
    check(t, "empty is . ; * the path without it", q(v, "macropath"), "MACROPATH "+d+" | MACROPATH "+d+"/sub")
    bc(v, "set macropath *:.")
    f, _ = macroFile("HERE")
    check(t, "* first", f, d+"/sub/here.iedit")
    check(t, "no operand", bc(v, "set macropath"), "ERROR Missing operand(s)")
    bc(v, "set macropath off")
    _, ok = macroFile("THERE")
    check(t, "OFF: $IEDIT_PATH again", ok, true)
}

// [dir path ...]: the editor's current directory is one of them or
// below one; a relative one is the profile's directory's.
func TestProfileDirSection(t *testing.T) {
    ut(t)
    d := canonical(t.TempDir())
    os.MkdirAll(d+"/proj/src", 0o755)
    os.MkdirAll(d+"/other", 0o755)
    writeFile(t, d+"/proj/prof", "[dir .]\nSET STAY ON\n[dir "+d+"/other]\nSET WRAP ON\n")
    for _, c := range []struct{ dir, want string }{
        {d + "/proj", "true false"}, {d + "/proj/src", "true false"},
        {d + "/other", "false true"}, {d, "false false"},
    } {
        t.Chdir(c.dir)
        writeFile(t, "f.txt", "x\n")
        v := loadFile("f.txt", false)
        v.stay, v.wrap = false, false
        runProfile(v, d+"/proj/prof")
        check(t, "[dir] in "+c.dir, fmt.Sprint(v.stay, " ", v.wrap), c.want)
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
        check(t, in, strings.Join(pathSplit(in), "|"), want)
    }
}

// ~ in a file name typed in a Latin-1 file: the home directory (not
// ASCII) is the same once the name is made UTF-8.
func TestTildeCodec(t *testing.T) {
    ut(t)
    h := t.TempDir() + "/hé"
    t.Setenv("HOME", h)
    v := aview(t, []string{"a"})
    v.codec = newCodec("LATIN1")
    tgtFor(v)
    got, _ := fileidArg(scan("~/f.txt"))
    check(t, "~/f.txt", typedName(v, got), h+"/f.txt")
}

// The second review's operand checks: SET TRUNC and VERIFY past
// MAX_COLUMN, SYNONYM abbreviation 0, CANCEL and CURSOR with more than
// they take, RGTLEFT's operand checked even when it puts the text back.
func TestReview2Operands(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abc"})
    far := "ERROR Too far: column 2147483647 (at most 1000000)"
    check(t, "SET TRUNC", bc(v, "set trunc 2147483647"), far)
    check(t, "SET VERIFY", bc(v, "set verify 1 2147483647"), far)
    check(t, "SET SYNONYM n 0", bc(v, "set synonym zz 0 top"), "ERROR Invalid operand: 0")
    check(t, "CANCEL junk", bc(v, "cancel junk"), "ERROR Invalid operand: junk")
    check(t, "CURSOR FILE 1 1 junk", bc(v, "cursor file 1 1 junk"), "ERROR Invalid operand: junk")
    check(t, "CURSOR FILE 1 x", bc(v, "cursor file 1 x"), "ERROR Invalid operand: x")
    check(t, "CURSOR SCREEN 1 x", bc(v, "cursor screen 1 x"), "ERROR Invalid operand: x")
    check(t, "CURSOR CMDLINE x", bc(v, "cursor cmdline x"), "ERROR Invalid operand: x")
    check(t, "CURSOR HOME junk", bc(v, "cursor home junk"), "ERROR Invalid operand: junk")
    check(t, "CURSOR FILE 1 2", bc(v, "cursor file 1 2"), "abc")
    v.hshift = 5
    check(t, "RGTLEFT junk, shifted", bc(v, "rgtleft junk"), "ERROR Invalid operand: junk")
    check(t, "... nothing changed", v.hshift, 5)
}

// A STREAM paste and EXPAND respect TRUNC (and say "Truncated").
func TestTruncStreamExpand(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abcdef"})
    bc(v, "set trunc 8")
    v.aidpos = []int{1, 3}
    v.msgs = nil
    pasteLines(v, "STREAM", []string{"XYZW"}, true)
    check(t, "STREAM paste cut at TRUNC", fmt.Sprint(joined(v), " ", msgOf(v)), "abXYZWcd Truncated")
    v = aview(t, []string{"a\tbcdefgh"})
    bc(v, "set trunc 5")
    bc(v, "expand 1")
    check(t, "EXPAND past TRUNC", fmt.Sprint(len(v.lt(1)) <= 5, " ", msgOf(v)), "true Truncated")
}

// A language server's workspace edit to a read-only file is refused
// whole, before any of it is made, and reported as not applied.
func TestLspWseditReadonly(t *testing.T) {
    ut(t)
    v := aview(t, []string{"one", "two"})
    v.fd.lspURI = "file:///tmp/x.go"
    v.fd.readonly = true
    we := JObj{"changes": JObj{"file:///tmp/x.go": JArr{JObj{
        "range":   JObj{"start": JObj{"line": 0.0, "character": 0.0}, "end": JObj{"line": 0.0, "character": 3.0}},
        "newText": "ONE"}}}}
    n, nf, ok := lspApplyWsedit(v, &LspSrv{enc: "utf-16"}, we)
    check(t, "refused", fmt.Sprint(n, nf, ok, " ", joined(v), " ", v.fd.alt), "0 0 false one|two 0")
}

// Tabs: tabGap (tabs to the last TABSIN column, then blanks); typing past
// the end of a line with TABSIN ON; the tab key (SOS TABF) with insert
// mode on pushes the text right, with it off only moves.
func TestTabsInsert(t *testing.T) {
    ut(t)
    v := aview(t, []string{"ab", "abcdef", "\tindented"})
    v.fd.tabsin = 4
    v.fd.lines[2].text = tabExpand(v, "\tindented") // (a file indented with tabs)
    show := func(s string) string { return strings.ReplaceAll(tabCompress(s), "\t", "<T>") }
    check(t, "tabGap 1..9", show(tabGap(v, 1, 9)), "<T><T>")
    check(t, "tabGap 1..8", show(tabGap(v, 1, 8)), "<T>   ")
    check(t, "tabGap 3..8", show(tabGap(v, 3, 8)), "<T>   ")
    check(t, "tabGap 6..8", show(tabGap(v, 6, 8)), "  ")
    v.fd.tabsin = 0
    check(t, "TABSIN OFF: blanks", show(tabGap(v, 1, 9)), "        ")
    v.fd.tabsin = 4
    w := aview(t, []string{"    blanks"})
    w.fd.tabsin = 4
    check(t, "a file indented with blanks: blanks", show(tabGap(w, 1, 9)), "        ")

    // typed past the end: "ab" + x at column 11
    mergeLine(v, 1, "ab        x", 1, nil)
    check(t, "typed past the end", show(v.lt(1)), "ab<T><T>  x")
    // typed within the text: blanks there stay
    mergeLine(v, 2, "ab  ef", 1, nil)
    check(t, "blanks within the text kept", show(v.lt(2)), "ab  ef")

    // SOS TABF, insert mode on: pushed to the next TABS column
    v.fd.lines[1].text = "abcdef"
    v.tabs = []int{1, 10, 20}
    scr.insert = true
    t.Cleanup(func() { scr.insert = false })
    v.cur = 2
    bc(v, "sos tabf", 2, 3)
    check(t, "SOS TABF, insert: pushed", show(v.lt(2)), "ab<T><T> cdef")
    scr.insert = false
    v.fd.lines[1].text = "abcdef"
    bc(v, "sos tabf", 2, 3)
    check(t, "SOS TABF, overtype: only moves", show(v.lt(2)), "abcdef")
    scr.insert = true
    bc(v, "sos tabf", 2, 8)
    check(t, "SOS TABF past the text: only moves", show(v.lt(2)), "abcdef")
}

// QUIT (and CANCEL) on a changed file kept only in memory asks for
// QQUIT; SAVE makes it the file it was saved to.
func TestMemoryQuitSave(t *testing.T) {
    ut(t)
    d := t.TempDir()
    v := aview(t, []string{"typed"})
    v.fd.memory = true
    v.fname = "UNNAMED"
    v.fd.alt = 1
    ring = []*View{v}
    t.Cleanup(func() { ring = nil })
    r, _ := cmdQuit(v, "")
    check(t, "QUIT changed memory file", fmt.Sprint(r, " ", msgOf(v)), " File has been changed; type QQUIT to quit anyway")
    r, _ = cmdQquit(v, "")
    check(t, "QQUIT", r, "QUIT")
    check(t, "SAVE", bc(v, "save "+d+"/new.txt"), "typed")
    check(t, "now that file, not in memory", fmt.Sprint(v.fd.memory, " ", v.fname == d+"/new.txt", " ", v.fd.alt), "false true 0")
    check(t, "SAVE again, plain", bc(v, "save"), "typed")
}

// The tab key in a line's indentation, insert mode on, in a file
// indented with tabs (TABSIN 8, stops every 4): the indentation made
// again at its new width, tabs then blanks -- never blanks before a tab.
func TestTabPushIndent(t *testing.T) {
    ut(t)
    v := aview(t, []string{"\tfoo", "    bar", "\tbaz"})
    for i := range v.fd.lines {
        v.fd.lines[i].text = tabExpand(v, v.fd.lines[i].text)
    }
    v.tabs = []int{1, 5, 9, 13, 17, 21}
    show := func(l int) string { return strings.ReplaceAll(tabCompress(v.lt(l)), "\t", "<T>") }
    tabPush(v, 1, 1, 5)
    check(t, "<T>foo at 1: 12", show(1), "<T>    foo")
    tabPush(v, 1, 13, 17)
    check(t, "... at foo: 16", show(1), "<T><T>foo")
    tabPush(v, 2, 5, 9)
    check(t, "4 blanks bar: 8", show(2), "<T>bar")
    tabPush(v, 3, 9, 13)
    check(t, "<T>baz at baz: 12", show(3), "<T>    baz")
}

// SET INDENT: the tab keys go level by level (OFF: the TABS columns);
// SOS TABB with insert mode on pulls the text back over whitespace only,
// the indentation made again in a file indented with tabs.
func TestIndentTabs(t *testing.T) {
    ut(t)
    v := aview(t, []string{"\tfoo", "ab   cd", "x"})
    for i := range v.fd.lines {
        v.fd.lines[i].text = tabExpand(v, v.fd.lines[i].text)
    }
    v.tabs = []int{1, 10, 20, 30}
    show := func(l int) string { return strings.ReplaceAll(tabCompress(v.lt(l)), "\t", "<T>") }
    check(t, "QUERY INDENT", q(v, "indent"), "INDENT OFF")
    check(t, "OFF: TABS", fmt.Sprint(tabTarget(v, 1, 3, 1), tabTarget(v, 1, 15, -1)), "10 10")
    check(t, "SET INDENT x", bc(v, "set indent x"), "ERROR Invalid operand: x")
    bc(v, "set indent 4")
    check(t, "QUERY INDENT 4", q(v, "indent"), "INDENT 4")
    check(t, "levels", fmt.Sprint(tabTarget(v, 1, 3, 1), " ", tabTarget(v, 1, 5, 1), " ", tabTarget(v, 1, 5, -1), " ", tabTarget(v, 1, 7, -1), " ", tabTarget(v, 1, 1, -1)), "5 9 1 5 0")
    bc(v, "set indent auto")
    check(t, "QUERY INDENT AUTO", q(v, "indent"), "INDENT AUTO")
    bc(v, "set indent 4")

    scr.insert = true
    t.Cleanup(func() { scr.insert = false })
    v.cur = 1
    bc(v, "sos tabf", 1, 9)
    check(t, "SOS TABF, level", show(1), "<T>    foo")
    bc(v, "sos tabb", 1, 13)
    check(t, "SOS TABB pulls back, the indentation made again", show(1), "<T>foo")
    bc(v, "sos tabb", 1, 9)
    check(t, "... again", show(1), "    foo")
    bc(v, "sos tabb", 2, 6)
    check(t, "SOS TABB in the text: back to the level, whitespace taken", show(2), "ab  cd")
    bc(v, "sos tabb", 2, 5)
    check(t, "... not past what is not whitespace", show(2), "abcd")
    bc(v, "sos tabb", 3, 1)
    check(t, "nothing before it: nothing", show(3), "x")
    scr.insert = false
    bc(v, "sos tabb", 2, 3)
    check(t, "overtype: only moves", show(2), "abcd")
}

// Enter with insert mode on (NEWLINE): the line split at the cursor; at
// the start or in the indentation, a blank line above; with AUTOINDENT,
// the new line indented as it would be, in the file's style.
func TestNewlineAt(t *testing.T) {
    ut(t)
    v := aview(t, []string{"hello world", "    indented text", "x"})
    col, ok := newlineAt(v, 1, 7)
    check(t, "split", fmt.Sprint(joined(v), " ", col, ok), "hello|world|    indented text|x 1 true")
    col, _ = newlineAt(v, 3, 3)
    check(t, "in the indentation: a line above", fmt.Sprint(joined(v), " ", col), "hello|world||    indented text|x 3")
    v.autoindent = true
    col, _ = newlineAt(v, 4, 14)
    check(t, "AUTOINDENT: the new line indented", fmt.Sprint(joined(v), " ", col), "hello|world||    indented|    text|x 5")
    col, _ = newlineAt(v, 6, 2)
    check(t, "past the end of a line (indented as x is)", fmt.Sprint(joined(v), " ", col), "hello|world||    indented|    text|x| 1")
}

// joinAt (Del at the end of a line, Backspace at the start of the next):
// the next line joined at the column, its leading whitespace left out.
func TestJoinAt(t *testing.T) {
    ut(t)
    v := aview(t, []string{"    indented", "    text", "abc", "", "x"})
    joinAt(v, 1, 13)
    check(t, "at the end", joined(v), "    indentedtext|abc||x")
    joinAt(v, 2, 6)
    check(t, "past the end: at the cursor; an empty line", joined(v), "    indentedtext|abc|x")
    joinAt(v, 2, 6)
    check(t, "past the end, a gap", joined(v), "    indentedtext|abc  x")
    v.fd.readonly = true
    check(t, "read-only", fmt.Sprint(joinAt(v, 1, 17), " ", joined(v)), "false     indentedtext|abc  x")
}

// XEDIT_DIFFERENCES fixes: EXTRACT /PENDING/ operands (3WW57: 3, 57),
// /SYNONYM name/ .4 the line end, /ENTER/ undefined: nothing; no-effect
// options in capitals; HEX for string operands; LENGTH in columns; MOVE
// with STAY ON; NOHIGH from NOH; SYNONYM LINEN; QUERY PREFIX S.
func TestXeditDiffs(t *testing.T) {
    ut(t)
    v := aview(t, []string{"1", "2", "3", "4", "5", "6", "7", "8"})
    v.cur = 6
    bc(v, "set pending block 3WW57")
    r, _ := queryGet(v, "pending block * :2 +5")
    check(t, "PENDING", fmt.Sprintf("%q", r.vals), `["6" "WW" "WW" "BLOCK" "3" "57" ""]`)
    bc(v, "set synonym linen ; zz 2 top;bottom")
    r, _ = queryGet(v, "synonym zz")
    check(t, "SYNONYM LINEN; .4", fmt.Sprintf("%q", r.vals), `["ZZ" "2" "top;bottom" ";"]`)
    r, _ = queryGet(v, "enter")
    check(t, "ENTER undefined: EXTRACT nothing", fmt.Sprint(len(r.vals), " ", q(v, "enter")), "0 ENTER UNDEFINED")
    bc(v, "set nulls on")
    check(t, "SET NULLS on", q(v, "nulls"), "NULLS ON")

    v = aview(t, []string{"ab\tcd", "xyz"})
    v.fd.lines[0].text = tabExpand(v, "ab\tcd")
    v.cur = 1
    check(t, "LENGTH in characters, a tab one", q(v, "length"), "LENGTH 5")
    bc(v, "set hex on")
    v.cur = 2
    bc(v, "clocate :2")
    bc(v, "cinsert x'4142'")
    check(t, "CINSERT X'4142'", v.lt(2), "xABy z"[:0]+"xAByz")
    v.cur = 1
    bc(v, "find x'78'")
    check(t, "FIND X'78'", v.cur, 2)
    check(t, "bad hex", bc(v, "cinsert x'414'"), "ERROR Invalid hexadecimal string: x'414'")

    v = aview(t, []string{"a", "b", "c", "d", "e"})
    bc(v, "set stay on")
    v.cur = 1
    bc(v, "move 2 :4")
    check(t, "MOVE, STAY ON: the current line goes with the lines", fmt.Sprint(joined(v), " ", v.lt(v.cur)), "c|d|a|b|e a")
    bc(v, "set stay off")
    v.cur = 1
    bc(v, "move 2 :5")
    check(t, "MOVE, STAY OFF: the last moved", fmt.Sprint(joined(v), " ", v.lt(v.cur)), "a|b|e|c|d d")

    check(t, "COLOR NO: ambiguous", bc(v, "set color arrow red no"), "ERROR Invalid operand: no")
    bc(v, "set color arrow red noh")
    r, _ = queryGet(v, "color arrow")
    check(t, "NOH: NOHIGH", r.vals[2], "NOHIGH")
    check(t, "QUERY PREFIX S", bc(v, "query prefix s"), "a|b|e|c|d")
}

// FIND looks at the start of the line, whatever ZONE is (as XEDIT's).
func TestFindIgnoresZone(t *testing.T) {
    ut(t)
    v := aview(t, []string{"top", "abcdef", "xxxxabcd"})
    bc(v, "set zone 5 *")
    v.cur = 1
    bc(v, "find abc")
    check(t, "FIND abc, ZONE 5 *", v.cur, 2)
    v.cur = 1
    check(t, "FIND by column 5: not found", bc(v, "find e"), "ERROR Target not found")
}
