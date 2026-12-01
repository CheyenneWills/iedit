package main

// Unit tests of the line commands, ALL and the scope, the profile's
// lines, VERIFY and TEXTWRAP, and prefix commands -- ported from the
// Icon version's unit tests.

import (
    "fmt"
    "sort"
    "strings"
    "testing"
)

// q is QUERY s's messages joined with " | ", or "ERROR message".
func q(v *View, s string) string {
    v.msgs = nil
    if _, ok := cmdQuery(v, s); !ok {
        return "ERROR " + msgOf(v)
    }
    return strings.Join(v.msgs, " | ")
}

// cursorLine is the line of the file the cursor is in (a field's), or
// -1.
func cursorLine(v *View) int {
    if v.cursor == nil || v.cursor.kind != "FIELD" {
        return -1
    }
    return v.cursor.id.l
}

func sels(v *View, ls ...int) string {
    var b strings.Builder
    for _, l := range ls {
        b.WriteString(itoa(v.fd.lines[l-1].sel))
    }
    return b.String()
}

func TestLineCommands(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c"})
    cmdAdd(v, "2")
    check(t, "ADD 2", joined(v), "a|||b|c")
    check(t, "ADD keeps current line", v.cur, 1)
    check(t, "ADD puts the cursor on the first new line", fmt.Sprint(cursorLine(v), ",", v.cursor.off), "2,1")
    v.cur = 0
    cmdAdd(v, "")
    check(t, "ADD at TOF", joined(v), "|a|||b|c")
    v = aview(t, []string{"a", "b"})
    v.cur = 3
    cmdAdd(v, "")
    check(t, "ADD at EOF adds before it", joined(v), "a|b|")
    v = aview(t, []string{"a", "b"})
    cmdInput(v, "  two spaces")
    check(t, "INPUT keeps leading blanks", joined(v), "a|  two spaces|b")
    check(t, "INPUT makes the new line current", v.cur, 2)
    cmdInput(v, "")
    check(t, "INPUT alone: input mode", v.inputmode, "INPUT")
    v = aview(t, []string{"1", "2", "3", "4", "5"})
    v.cur = 2
    cmdDelete(v, "")
    check(t, "DELETE", joined(v), "1|3|4|5")
    check(t, "DELETE: next line current", v.cur, 2)
    cmdDelete(v, "2")
    check(t, "DELETE 2", joined(v), "1|5")
    v = aview(t, []string{"a", "x", "b", "x", "c"})
    cmdDelete(v, "/c/")
    check(t, "DELETE /c/", joined(v), "c")
    v = aview(t, []string{"1", "2", "3", "4", "5"})
    v.cur = 4
    cmdDelete(v, "-2")
    check(t, "DELETE -2 (current and the line above)", joined(v), "1|2|5")
    check(t, "DELETE backward: the line above is current", v.cur, 2)
    v = aview(t, repeatLines(12, "x"))
    v.cur = 10
    cmdDelete(v, "-2")
    check(t, "VM: DELETE -2 from line 10 leaves line 8 current", v.cur, 8)
    v = aview(t, []string{"1", "2", "3", "4"})
    v.cur = 2
    cmdDelete(v, "1")
    check(t, "DELETE forward: the line after is current", v.lt(v.cur), "3")
    v = aview(t, []string{"1", "2", "3"})
    cmdDelete(v, "*")
    check(t, "DELETE *", joined(v)+" cur "+itoa(v.cur), " cur 1")
    _, ok := cmdDelete(v, "")
    check(t, "DELETE at EOF", lastMsg(v, ok), "No line(s) deleted")
    v = aview(t, []string{"1", "2", "3"})
    step(v, func() { cmdDelete(v, "*") })
    cmdUndo(v, "")
    check(t, "undo DELETE *", joined(v), "1|2|3")
    // (the line changed back becomes current)
    check(t, "undo: the first line put back current", v.cur, 1)
    bc(v, ":3")
    bc(v, "c/3/x/")
    bc(v, ":1")
    bc(v, "undo")
    check(t, "undo CHANGE: the line changed back current", v.cur, 3)
    bc(v, "top")
    bc(v, "redo")
    check(t, "redo: the line changed again current", itoa(v.cur)+" "+v.lt(3), "3 x")
}

func items(v *View, l, dir int, counts bool) string {
    var b strings.Builder
    for _, a := range displayItems(v, l, dir) {
        b.WriteString(a.kind + itoa(a.l))
        if counts && a.kind == "S" {
            b.WriteString("x" + itoa(a.k))
        }
        b.WriteString(" ")
    }
    return b.String()
}

func TestAllScope(t *testing.T) {
    ut(t)
    v := aview(t, []string{"apple", "banana", "cherry", "apricot", "date", "avocado"})
    v.cur = 3
    cmdAll(v, "/a/ & ~/an/")
    check(t, "ALL selection levels", sels(v, 1, 2, 3, 4, 5, 6), "100111")
    cmdAll(v, "/ap/")
    check(t, "ALL /ap/", sels(v, 1, 2, 3, 4, 5, 6), "100100")
    check(t, "ALL sets DISPLAY 1 1", fmt.Sprint(v.dispLo, v.dispHi), "1 1")
    check(t, "ALL: the first line that matches is current", v.cur, 1)
    v.cur = 4
    cmdAll(v, "/a/")
    check(t, "ALL: the first matching line, as XEDIT's", v.cur, 1)
    v.cur = 3
    cmdAll(v, "/nothing/")
    check(t, "ALL: nothing matches: the current line as it was", v.cur, 3)
    cmdAll(v, "/ap/")
    check(t, "ALL message", msgOf(v), "2 line(s) selected")
    _, ok := cmdAll(v, "/zzz/")
    check(t, "ALL not found", lastMsg(v, ok), "Target not found")
    check(t, "ALL not found keeps the selection", sels(v, 4), "1")
    // SCOPE DISPLAY: targets, counts and changes see only lines displayed
    check(t, "search skips hidden lines", findt(v, "/an/", 0), "- 2")
    check(t, "+1 counts displayed lines", findt(v, "+1", 1), "4 0")
    check(t, "+2 to End of File", findt(v, "+2", 1), "7 0")
    v.cur = 0
    chg(v, "/a/A/ * *")
    check(t, "CHANGE skips hidden lines", joined(v), "Apple|banana|cherry|Apricot|date|avocado")
    v.cur = 1
    moveBy(v, 1)
    check(t, "NEXT counts displayed lines", v.cur, 4)
    check(t, "SCOPE DISPLAY: :n to a hidden line", findt(v, ":2", 0), "- 2")
    v.points["HID"] = 3
    check(t, "SCOPE DISPLAY: .name on a hidden line", findt(v, ".hid", 0), "- 2")
    v.scopeAll = true
    check(t, "SCOPE ALL: :n to a hidden line", findt(v, ":2", 0), "2 0")
    v.cur = 2
    ensureCurrent(v)
    check(t, "SCOPE ALL: a hidden current line stays current", v.cur, 2)
    check(t, "SCOPE ALL searches hidden lines", findt(v, "/an/", 0), "2 0")
    check(t, "SCOPE ALL counts every line", findt(v, "+1", 1), "2 0")
    v.scopeAll = false
    // shadow lines as the layout will show them
    check(t, "display items", items(v, 0, 1, true), "L1 S2x2 L4 S5x2 L7 ")
    check(t, "display items backward", items(v, 7, -1, true), "S5x2 L4 S2x2 L1 L0 ")
    v.shadow = false
    check(t, "no shadow lines with SHADOW OFF", items(v, 0, 1, false), "L1 L4 L7 ")
    check(t, "shadow text", shadowText(3, 40), "------- 3 line(s) not displayed --------")
    cmdAll(v, "")
    check(t, "ALL alone shows everything", fmt.Sprint(v.dispLo, v.dispHi, v.fd.lines[1].sel), "0 0 0")
    // SET SELECT and SET DISPLAY
    v.cur = 2
    setSelect(v, "5 2")
    check(t, "SELECT 5 2", sels(v, 2, 3), "55")
    v.cur = 2
    setSelect(v, "+2")
    check(t, "SELECT skips lines not displayed", sels(v, 2), "5")
    v.dispHi = -1 // (DISPLAY 0 *: everything shown)
    v.cur = 2
    setSelect(v, "+2")
    check(t, "SELECT +2", sels(v, 2), "7")
    setSelect(v, "-9")
    check(t, "SELECT -9 stops at 0", sels(v, 2), "0")
    setDisplay(v, "2 *")
    check(t, "DISPLAY 2 *", fmt.Sprint(v.dispLo, v.dispHi), "2 -1")
    _, ok = setDisplay(v, "3 1")
    check(t, "DISPLAY bad", lastMsg(v, ok), "Invalid operand: 1")
    setScope(v, "a")
    check(t, "SCOPE all", v.scopeAll, true)
    setScope(v, "display")
    check(t, "SCOPE display", v.scopeAll, false)
    setShadow(v, "off")
    check(t, "SHADOW off", v.shadow, false)
    v = aview(t, []string{"a", "b", "c", "d"})
    for i, s := range []int{0, 1, 0, 1} {
        v.fd.lines[i].sel = s
    }
    v.cur = 2
    ensureCurrent(v)
    check(t, "current line moved off a hidden line", v.cur, 3)
}

func TestProfileLines(t *testing.T) {
    ut(t)
    pc := func(line string) string {
        if s, ok := profileCommand(line); ok {
            return s
        }
        return "(skipped)"
    }
    for _, c := range [][3]string{
        {"profile: plain", "set case m i", "set case m i"},
        {"profile: blank", "   ", "(skipped)"},
        {"profile: # comment", "# hello", "(skipped)"},
        {"profile: * comment", "* hello", "(skipped)"},
        {"profile: /* comment", "/* hello */", "(skipped)"},
        {"profile: Rexx quoting", "  'SET STAY ON';  ", "SET STAY ON"},
        {"profile: double quotes", "\"SET WRAP ON\"", "SET WRAP ON"},
        {"profile: inner quotes kept", "'SET PF5 C/x/'y/'", "SET PF5 C/x/'y/"},
        {"profile: just ;", "SET STAY ON;", "SET STAY ON"},
    } {
        check(t, c[0], pc(c[1]), c[2])
    }
}

func TestVerifyWrap(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abcdefghij", "short", ""})
    setVerify(v, "1 72")
    check(t, "verify 1 72", fmt.Sprint(v.verifyL, "-", v.verifyR), "1-72")
    v.verifyOn = true
    setVerify(v, "off 5 *")
    check(t, "verify off 5 *", fmt.Sprint(v.verifyL, v.verifyR, v.verifyOn), "5 0 false")
    setCommand(v, "v 3 10")
    check(t, "verify via V", fmt.Sprint(v.verifyL, "-", v.verifyR), "3-10")
    setVerify(v, "h 1 10")
    check(t, "verify H", q(v, "verify"), "VERIFY OFF H 1 10")
    setVerify(v, "on 1 10 Hex 20 *")
    check(t, "verify two pairs, ON", q(v, "verify")+" "+fmt.Sprint(v.verifyL, "-", v.verifyR), "VERIFY ON 1 10 H 20 * 1-10")
    setVerify(v, "off")
    check(t, "verify OFF alone keeps the columns", q(v, "verify"), "VERIFY OFF 1 10 H 20 *")
    _, ok := setVerify(v, "1 * 5 6")
    check(t, "verify * not last", lastMsg(v, ok), "Invalid operand: *")
    setVerify(v, "2 9")
    check(t, "verify one pair: no areas", len(v.verifyAreas), 0)
    _, ok = setVerify(v, "1 2 h")
    check(t, "verify H with no columns", lastMsg(v, ok), "Missing operand(s)")
    // hexadecimal: codes, code points in UTF-8, ** past FF, tab fillers
    u, _ := fromUTF8(v, "\xc3\xa9\xe2\x9c\x93")
    check(t, "hexText", hexText(v, "Az\t\xFF"+u), "417A09  E9**")
    h, _ := hexChar(v, 0x41)
    check(t, "hexChar ASCII", h, "A")
    h, _ = hexChar(v, 0xE9)
    check(t, "hexChar U+00E9 (UTF-8 file)", toUTF8(v, h), "\xc3\xa9")
    setVerify(v, "1 *")
    _, ok = setVerify(v, "5 2")
    check(t, "verify 5 2", lastMsg(v, ok), "Invalid operand: 2")
    _, ok = setVerify(v, "0")
    check(t, "verify 0", lastMsg(v, ok), "Invalid operand: 0")
    setTextwrap(v, "on")
    check(t, "textwrap on", v.textwrap, true)
    v.verifyL, v.verifyR = 1, 0
    check(t, "rows: short line", lineRows(v, 2, 4, 1), 2)
    check(t, "rows: exactly fills (room for one more)", lineRows(v, 1, 10, 1), 2)
    check(t, "rows: 10 chars in 4 columns", lineRows(v, 1, 4, 1), 3)
    check(t, "rows: empty line", lineRows(v, 3, 4, 1), 1)
    check(t, "rows: Top of File", lineRows(v, 0, 4, 1), 1)
    v.verifyR = 12
    check(t, "rows: VERIFY 1 12 in 4 columns", lineRows(v, 1, 4, 1), 3)
    v.verifyR = 0
    v.textwrap = false
    check(t, "rows: TEXTWRAP OFF", lineRows(v, 1, 4, 1), 1)
    mergeLine(v, 1, "WXYZ", 5, nil)
    check(t, "merge a row by its first column", v.lt(1), "abcdWXYZij")
    mergeLine(v, 2, "  ++", 8, nil)
    check(t, "merge past the end of a line", v.lt(2), "short    ++")
    check(t, "sameID: line's first row", sameID(FieldID{kind: "DATA", l: 4, has: 2},
        FieldID{kind: "DATA", l: 4, col: 9, has: 3}), true)
    check(t, "sameID: different row", sameID(FieldID{kind: "DATA", l: 4, col: 1, has: 3},
        FieldID{kind: "DATA", l: 4, col: 9, has: 3}), false)
}

// pfx types prefix commands (line, text, on a shadow line) as one
// attention: the lines joined.
type pin struct {
    l      int
    text   string
    shadow bool
}

func pfx(v *View, inputs ...pin) string {
    var l []PrefixIn
    for _, x := range inputs {
        l = append(l, PrefixIn{l: x.l, text: strings.ToUpper(x.text), shadow: x.shadow, row: 5})
    }
    v.msgs = nil
    prefixInput(v, l, true)
    return joined(v)
}

// pend is the pending prefix commands: "line:text ...".
func pend(v *View) string {
    var ks []string
    for k := range v.pending {
        ks = append(ks, k)
    }
    sort.Strings(ks)
    var out []string
    for _, k := range ks {
        out = append(out, itoa(v.marks[k])+":"+v.pending[k].text)
    }
    return strings.Join(out, " ")
}

func five(t *testing.T) *View { return aview(t, []string{"1", "2", "3", "4", "5"}) }

func TestPrefixCommands(t *testing.T) {
    ut(t)
    v := five(t)
    check(t, "prefix A", pfx(v, pin{2, "a", false}), "1|2||3|4|5")
    check(t, "prefix A puts the cursor on the new line", cursorLine(v), 3)
    check(t, "prefix 2I", pfx(aview(t, []string{"1", "2", "3"}), pin{1, "2i", false}), "1|||2|3")
    check(t, "prefix A on TOF", pfx(aview(t, []string{"1"}), pin{0, "a", false}), "|1")
    check(t, "prefix D", pfx(five(t), pin{2, "d", false}), "1|3|4|5")
    check(t, "prefix D2 and 2D", pfx(five(t), pin{1, "d2", false}, pin{4, "2d", false}), "3")
    // D (C, M, X) with +n, -n, * and -*
    check(t, "prefix D+2", pfx(five(t), pin{2, "d+2", false}), "1|4|5")
    check(t, "prefix D-3", pfx(five(t), pin{4, "d-3", false}), "1|5")
    check(t, "prefix D-9 stops at the first line", pfx(five(t), pin{2, "d-9", false}), "3|4|5")
    check(t, "prefix D*", pfx(five(t), pin{3, "d*", false}), "1|2")
    check(t, "prefix D-*", pfx(five(t), pin{3, "d-*", false}), "4|5")
    check(t, "prefix C-2 F", pfx(five(t), pin{3, "c-2", false}, pin{5, "f", false}), "1|2|3|4|5|2|3")
    check(t, "prefix M* P", pfx(five(t), pin{4, "m*", false}, pin{1, "p", false}), "4|5|1|2|3")
    v = five(t)
    pfx(v, pin{3, "x-2", false})
    check(t, "prefix X-2 excludes the two lines up to it", sels(v, 2, 3, 4), "110")
    for _, x := range []string{"a-2", "a*", "d-", "3d*", "s*", "\"*"} {
        v = aview(t, []string{"1", "2"})
        pfx(v, pin{1, x, false})
        invalid := false
        for _, m := range v.msgs {
            if strings.Contains(m, "Invalid prefix subcommand") {
                invalid = true
            }
        }
        check(t, "prefix "+x+" is not a prefix command", invalid, true)
    }
    v = five(t)
    check(t, "prefix DD waits for its pair", pfx(v, pin{2, "dd", false}), "1|2|3|4|5")
    check(t, "pending DD", pend(v), "2:DD")
    check(t, "prefix DD pair", pfx(v, pin{4, "dd", false}), "1|5")
    check(t, "nothing pending after", pend(v), "")
    check(t, "prefix C F", pfx(five(t), pin{1, "c", false}, pin{4, "f", false}), "1|2|3|4|1|5")
    check(t, "prefix C2 P", pfx(five(t), pin{1, "c2", false}, pin{5, "p", false}), "1|2|3|4|1|2|5")
    check(t, "prefix CC F", pfx(five(t), pin{2, "cc", false}, pin{3, "cc", false}, pin{5, "f", false}), "1|2|3|4|5|2|3")
    check(t, "prefix M F", pfx(five(t), pin{1, "m", false}, pin{3, "f", false}), "2|3|1|4|5")
    check(t, "prefix MM P", pfx(five(t), pin{4, "mm", false}, pin{5, "mm", false}, pin{1, "p", false}), "4|5|1|2|3")
    check(t, "prefix F on TOF", pfx(aview(t, []string{"1", "2"}), pin{2, "c", false}, pin{0, "f", false}), "2|1|2")
    v = aview(t, []string{"1", "2", "3"})
    check(t, "prefix C waits for F", pfx(v, pin{1, "c", false}), "1|2|3")
    check(t, "prefix C pending", pend(v), "1:C")
    check(t, "prefix F in a later attention", pfx(v, pin{3, "f", false}), "1|2|3|1")
    check(t, "prefix MM into itself", pfx(aview(t, []string{"1", "2", "3", "4"}),
        pin{1, "mm", false}, pin{3, "mm", false}, pin{2, "f", false}), "1|2|3|4")
    check(t, "prefix \"", pfx(aview(t, []string{"1", "2"}), pin{1, "\"", false}), "1|1|2")
    check(t, "prefix \"3", pfx(aview(t, []string{"1", "2"}), pin{2, "\"3", false}), "1|2|2|2|2")
    check(t, "prefix \"\" block twice", pfx(aview(t, []string{"1", "2", "3"}),
        pin{1, "\"\"2", false}, pin{2, "\"\"", false}), "1|2|1|2|1|2|3")
    // the cursor goes to the first copy (the first line of a block's)
    v = aview(t, []string{"1", "2", "3"})
    pfx(v, pin{2, "\"2", false})
    check(t, "prefix \" cursor", cursorLine(v), 3)
    v = aview(t, []string{"1", "2", "3"})
    pfx(v, pin{1, "\"\"", false}, pin{2, "\"\"", false})
    check(t, "prefix \"\" cursor", cursorLine(v), 3)
    // shifts: the first line shifted; X: the first line shown after the
    // shadow line; F/P: the first line copied or moved
    for _, c := range []struct {
        desc string
        in   []pin
        want int
    }{
        {">", []pin{{2, ">", false}}, 2},
        {"<<", []pin{{2, "<<", false}, {3, "<<", false}}, 2},
        {"XX", []pin{{2, "xx", false}, {3, "xx", false}}, 4},
        {"X", []pin{{5, "x", false}}, -1},
        {"C F", []pin{{1, "c", false}, {3, "f", false}}, 4},
        {"M F down", []pin{{1, "m", false}, {3, "f", false}}, 3},
        {"M P up", []pin{{4, "m", false}, {1, "p", false}}, 1},
        {"CC P", []pin{{1, "cc", false}, {2, "cc", false}, {4, "p", false}}, 4},
    } {
        v = five(t)
        v.cursor = nil
        pfx(v, c.in...)
        check(t, "prefix "+c.desc+" cursor", cursorLine(v), c.want)
    }
    v = five(t)
    pfx(v, pin{2, "xx", false}, pin{4, "xx", false})
    pfx(v, pin{2, "s2", true})
    check(t, "prefix S cursor", cursorLine(v), 2)
    pfx(v, pin{4, "s-1", true})
    check(t, "prefix S-1 cursor", cursorLine(v), 4)
    check(t, "prefix <2", pfx(aview(t, []string{"  abc", "x"}), pin{1, "<2", false}), "abc|x")
    check(t, "prefix >3", pfx(aview(t, []string{"abc", ""}), pin{1, ">3", false}, pin{2, ">", false}), "   abc|")
    check(t, "prefix >> block", pfx(aview(t, []string{"a", "b", "c"}), pin{1, ">>", false}, pin{2, ">>", false}), " a| b|c")
    v = five(t)
    pfx(v, pin{2, "xx", false}, pin{4, "xx", false})
    check(t, "prefix XX excludes", sels(v, 1, 2, 3, 4, 5), "01110")
    pfx(v, pin{2, "s1", true})
    check(t, "prefix S1 on a shadow line", sels(v, 2, 3, 4), "011")
    pfx(v, pin{3, "s-1", true})
    check(t, "prefix S-1", sels(v, 3, 4), "10")
    pfx(v, pin{3, "s", true})
    check(t, "prefix S", sels(v, 3), "0")
    pfx(v, pin{1, "x", false})
    pfx(v, pin{1, "d", true})
    check(t, "prefix D on a shadow line", msgOf(v), "Only S can be used on a shadow line")
    v = aview(t, []string{"1", "2", "3"})
    pfx(v, pin{3, "/", false}, pin{1, ".top", false})
    check(t, "prefix / and .name", fmt.Sprint(v.cur, v.points["TOP"]), "3 1")
    v = aview(t, []string{"1", "2"})
    check(t, "invalid prefix stays", pfx(v, pin{1, "zz", false})+" "+pend(v)+" "+msgOf(v),
        "1|2 1:ZZ Invalid prefix subcommand: ZZ")
    check(t, "blanking cancels", pfx(v, pin{1, "", false})+" "+pend(v), "1|2 ")
    v = aview(t, []string{"1", "2", "3"})
    pfx(v, pin{3, "dd", false})
    pfx(v, pin{1, "a", false})
    check(t, "pending follows its line", pend(v), "4:DD")
    v = aview(t, []string{"  abc", "x"})
    setPrefix(v, "synonym L <")
    check(t, "prefix synonym", pfx(v, pin{1, "l2", false}), "abc|x")
    setPrefix(v, "syn O PREFOVLY")
    pfx(v, pin{1, "o", false})
    check(t, "prefix macro synonym", msgOf(v), "Prefix macro not found: PREFOVLY")
    // SET PENDING and QUERY PENDING (for prefix macros)
    v = five(t)
    v.cur = 2
    setCommand(v, "pending block LL")
    v.cur = 4
    setCommand(v, "pending on A3")
    check(t, "Q PENDING *", q(v, "pending *"), "PENDING 2 LL LL BLOCK   ")
    check(t, "Q PENDING BLOCK", q(v, "pending block * :3 *"), "PENDING")
    check(t, "Q PENDING by name", q(v, "pending a"), "PENDING 4 A A  3  ")
    check(t, "Q PENDING none", q(v, "pending zz"), "PENDING")
    setPrefix(v, "synonym LL L")
    check(t, "Q PENDING OLDNAME", q(v, "pending oldname l"), "PENDING 2 LL L BLOCK   ")
    check(t, "Q PENDING target1 target2", q(v, "pending * :3 +2"), "PENDING 4 A A  3  ")
    setCommand(v, "pending off")
    check(t, "SET PENDING OFF", q(v, "pending a"), "PENDING")
    setCommand(v, "pending error XX3")
    s, _ := pendingOn(v, 4)
    check(t, "SET PENDING ERROR is shown with ?", s, "?XX3")
    check(t, "an ERROR entry is not pending", pendingAny(v), true)
    _, ok := setCommand(v, "pending frob x")
    check(t, "SET PENDING bad", ok, false)
    v = aview(t, []string{"  abc", "x"})
    setPrefix(v, "synonym L <")
    setPrefix(v, "on ri")
    check(t, "set prefix on right", v.prefix, "RIGHT")
    setPrefix(v, "off")
    check(t, "set prefix off", v.prefix, "")
    setPrefix(v, "nulls")
    check(t, "set prefix nulls", v.prefix, "LEFT")
}
