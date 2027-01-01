package commands_test

// Unit tests of the line commands, ALL and the scope, the profile's
// lines, VERIFY and TEXTWRAP, and prefix commands -- ported from the
// Icon version's unit tests.

import (
    "fmt"
    "sort"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func sels(v *editor.View, ls ...int) string {
    var b strings.Builder
    for _, l := range ls {
        b.WriteString(utils.Itoa(v.Fd.Lines[l-1].Sel))
    }
    return b.String()
}

func TestLineCommands(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c"})
    commands.CmdAdd(v, "2")
    testkit.Check(t, "ADD 2", testkit.Joined(v), "a|||b|c")
    testkit.Check(t, "ADD keeps current line", v.Cur, 1)
    testkit.Check(t, "ADD puts the cursor on the first new line", fmt.Sprint(testkit.CursorLine(v), ",", v.Cursor.Off), "2,1")
    v.Cur = 0
    commands.CmdAdd(v, "")
    testkit.Check(t, "ADD at TOF", testkit.Joined(v), "|a|||b|c")
    v = testkit.Aview(t, []string{"a", "b"})
    v.Cur = 3
    commands.CmdAdd(v, "")
    testkit.Check(t, "ADD at EOF adds before it", testkit.Joined(v), "a|b|")
    v = testkit.Aview(t, []string{"a", "b"})
    commands.CmdInput(v, "  two spaces")
    testkit.Check(t, "INPUT keeps leading blanks", testkit.Joined(v), "a|  two spaces|b")
    testkit.Check(t, "INPUT makes the new line current", v.Cur, 2)
    commands.CmdInput(v, "")
    testkit.Check(t, "INPUT alone: input mode", v.Inputmode, "INPUT")
    v = testkit.Aview(t, []string{"1", "2", "3", "4", "5"})
    v.Cur = 2
    commands.CmdDelete(v, "")
    testkit.Check(t, "DELETE", testkit.Joined(v), "1|3|4|5")
    testkit.Check(t, "DELETE: next line current", v.Cur, 2)
    commands.CmdDelete(v, "2")
    testkit.Check(t, "DELETE 2", testkit.Joined(v), "1|5")
    v = testkit.Aview(t, []string{"a", "x", "b", "x", "c"})
    commands.CmdDelete(v, "/c/")
    testkit.Check(t, "DELETE /c/", testkit.Joined(v), "c")
    v = testkit.Aview(t, []string{"1", "2", "3", "4", "5"})
    v.Cur = 4
    commands.CmdDelete(v, "-2")
    testkit.Check(t, "DELETE -2 (current and the line above)", testkit.Joined(v), "1|2|5")
    testkit.Check(t, "DELETE backward: the line above is current", v.Cur, 2)
    v = testkit.Aview(t, testkit.RepeatLines(12, "x"))
    v.Cur = 10
    commands.CmdDelete(v, "-2")
    testkit.Check(t, "VM: DELETE -2 from line 10 leaves line 8 current", v.Cur, 8)
    v = testkit.Aview(t, []string{"1", "2", "3", "4"})
    v.Cur = 2
    commands.CmdDelete(v, "1")
    testkit.Check(t, "DELETE forward: the line after is current", v.Lt(v.Cur), "3")
    v = testkit.Aview(t, []string{"1", "2", "3"})
    commands.CmdDelete(v, "*")
    testkit.Check(t, "DELETE *", testkit.Joined(v)+" cur "+utils.Itoa(v.Cur), " cur 1")
    _, ok := commands.CmdDelete(v, "")
    testkit.Check(t, "DELETE at EOF", testkit.LastMsg(v, ok), "No line(s) deleted")
    v = testkit.Aview(t, []string{"1", "2", "3"})
    testkit.Step(v, func() { commands.CmdDelete(v, "*") })
    commands.CmdUndo(v, "")
    testkit.Check(t, "undo DELETE *", testkit.Joined(v), "1|2|3")
    // (the line changed back becomes current)
    testkit.Check(t, "undo: the first line put back current", v.Cur, 1)
    testkit.Bc(v, ":3")
    testkit.Bc(v, "c/3/x/")
    testkit.Bc(v, ":1")
    testkit.Bc(v, "undo")
    testkit.Check(t, "undo CHANGE: the line changed back current", v.Cur, 3)
    testkit.Bc(v, "top")
    testkit.Bc(v, "redo")
    testkit.Check(t, "redo: the line changed again current", utils.Itoa(v.Cur)+" "+v.Lt(3), "3 x")
}

func items(v *editor.View, l, dir int, counts bool) string {
    var b strings.Builder
    for _, a := range screen.DisplayItems(v, l, dir) {
        b.WriteString(a.Kind + utils.Itoa(a.L))
        if counts && a.Kind == "S" {
            b.WriteString("x" + utils.Itoa(a.K))
        }
        b.WriteString(" ")
    }
    return b.String()
}

func TestAllScope(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"apple", "banana", "cherry", "apricot", "date", "avocado"})
    v.Cur = 3
    commands.CmdAll(v, "/a/ & ~/an/")
    testkit.Check(t, "ALL selection levels", sels(v, 1, 2, 3, 4, 5, 6), "100111")
    commands.CmdAll(v, "/ap/")
    testkit.Check(t, "ALL /ap/", sels(v, 1, 2, 3, 4, 5, 6), "100100")
    testkit.Check(t, "ALL sets DISPLAY 1 1", fmt.Sprint(v.DispLo, v.DispHi), "1 1")
    testkit.Check(t, "ALL: the first line that matches is current", v.Cur, 1)
    v.Cur = 4
    commands.CmdAll(v, "/a/")
    testkit.Check(t, "ALL: the first matching line, as XEDIT's", v.Cur, 1)
    v.Cur = 3
    commands.CmdAll(v, "/nothing/")
    testkit.Check(t, "ALL: nothing matches: the current line as it was", v.Cur, 3)
    commands.CmdAll(v, "/ap/")
    testkit.Check(t, "ALL message", testkit.MsgOf(v), "2 line(s) selected")
    _, ok := commands.CmdAll(v, "/zzz/")
    testkit.Check(t, "ALL not found", testkit.LastMsg(v, ok), "Target not found")
    testkit.Check(t, "ALL not found keeps the selection", sels(v, 4), "1")
    // SCOPE DISPLAY: targets, counts and changes see only lines displayed
    testkit.Check(t, "search skips hidden lines", testkit.Findt(v, "/an/", 0), "- 2")
    testkit.Check(t, "+1 counts displayed lines", testkit.Findt(v, "+1", 1), "4 0")
    testkit.Check(t, "+2 to End of File", testkit.Findt(v, "+2", 1), "7 0")
    v.Cur = 0
    testkit.Chg(v, "/a/A/ * *")
    testkit.Check(t, "CHANGE skips hidden lines", testkit.Joined(v), "Apple|banana|cherry|Apricot|date|avocado")
    v.Cur = 1
    editor.MoveBy(v, 1)
    testkit.Check(t, "NEXT counts displayed lines", v.Cur, 4)
    testkit.Check(t, "SCOPE DISPLAY: :n to a hidden line", testkit.Findt(v, ":2", 0), "- 2")
    v.Points["HID"] = 3
    testkit.Check(t, "SCOPE DISPLAY: .name on a hidden line", testkit.Findt(v, ".hid", 0), "- 2")
    v.ScopeAll = true
    testkit.Check(t, "SCOPE ALL: :n to a hidden line", testkit.Findt(v, ":2", 0), "2 0")
    v.Cur = 2
    editor.EnsureCurrent(v)
    testkit.Check(t, "SCOPE ALL: a hidden current line stays current", v.Cur, 2)
    testkit.Check(t, "SCOPE ALL searches hidden lines", testkit.Findt(v, "/an/", 0), "2 0")
    testkit.Check(t, "SCOPE ALL counts every line", testkit.Findt(v, "+1", 1), "2 0")
    v.ScopeAll = false
    // shadow lines as the layout will show them
    testkit.Check(t, "display items", items(v, 0, 1, true), "L1 S2x2 L4 S5x2 L7 ")
    testkit.Check(t, "display items backward", items(v, 7, -1, true), "S5x2 L4 S2x2 L1 L0 ")
    v.Shadow = false
    testkit.Check(t, "no shadow lines with SHADOW OFF", items(v, 0, 1, false), "L1 L4 L7 ")
    testkit.Check(t, "shadow text", screen.ShadowText(3, 40), "------- 3 line(s) not displayed --------")
    commands.CmdAll(v, "")
    testkit.Check(t, "ALL alone shows everything", fmt.Sprint(v.DispLo, v.DispHi, v.Fd.Lines[1].Sel), "0 0 0")
    // SET SELECT and SET DISPLAY
    v.Cur = 2
    commands.SetSelect(v, "5 2")
    testkit.Check(t, "SELECT 5 2", sels(v, 2, 3), "55")
    v.Cur = 2
    commands.SetSelect(v, "+2")
    testkit.Check(t, "SELECT skips lines not displayed", sels(v, 2), "5")
    v.DispHi = -1 // (DISPLAY 0 *: everything shown)
    v.Cur = 2
    commands.SetSelect(v, "+2")
    testkit.Check(t, "SELECT +2", sels(v, 2), "7")
    commands.SetSelect(v, "-9")
    testkit.Check(t, "SELECT -9 stops at 0", sels(v, 2), "0")
    commands.SetDisplay(v, "2 *")
    testkit.Check(t, "DISPLAY 2 *", fmt.Sprint(v.DispLo, v.DispHi), "2 -1")
    _, ok = commands.SetDisplay(v, "3 1")
    testkit.Check(t, "DISPLAY bad", testkit.LastMsg(v, ok), "Invalid operand: 1")
    commands.SetScope(v, "a")
    testkit.Check(t, "SCOPE all", v.ScopeAll, true)
    commands.SetScope(v, "display")
    testkit.Check(t, "SCOPE display", v.ScopeAll, false)
    commands.SetShadow(v, "off")
    testkit.Check(t, "SHADOW off", v.Shadow, false)
    v = testkit.Aview(t, []string{"a", "b", "c", "d"})
    for i, s := range []int{0, 1, 0, 1} {
        v.Fd.Lines[i].Sel = s
    }
    v.Cur = 2
    editor.EnsureCurrent(v)
    testkit.Check(t, "current line moved off a hidden line", v.Cur, 3)
}

func TestProfileLines(t *testing.T) {
    testkit.Ut(t)
    pc := func(line string) string {
        if s, ok := macro.ProfileCommand(line); ok {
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
        testkit.Check(t, c[0], pc(c[1]), c[2])
    }
}

func TestVerifyWrap(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abcdefghij", "short", ""})
    commands.SetVerify(v, "1 72")
    testkit.Check(t, "verify 1 72", fmt.Sprint(v.VerifyL, "-", v.VerifyR), "1-72")
    v.VerifyOn = true
    commands.SetVerify(v, "off 5 *")
    testkit.Check(t, "verify off 5 *", fmt.Sprint(v.VerifyL, v.VerifyR, v.VerifyOn), "5 0 false")
    commands.SetCommand(v, "v 3 10")
    testkit.Check(t, "verify via V", fmt.Sprint(v.VerifyL, "-", v.VerifyR), "3-10")
    commands.SetVerify(v, "h 1 10")
    testkit.Check(t, "verify H", testkit.Q(v, "verify"), "VERIFY OFF H 1 10")
    commands.SetVerify(v, "on 1 10 Hex 20 *")
    testkit.Check(t, "verify two pairs, ON", testkit.Q(v, "verify")+" "+fmt.Sprint(v.VerifyL, "-", v.VerifyR), "VERIFY ON 1 10 H 20 * 1-10")
    commands.SetVerify(v, "off")
    testkit.Check(t, "verify OFF alone keeps the columns", testkit.Q(v, "verify"), "VERIFY OFF 1 10 H 20 *")
    _, ok := commands.SetVerify(v, "1 * 5 6")
    testkit.Check(t, "verify * not last", testkit.LastMsg(v, ok), "Invalid operand: *")
    commands.SetVerify(v, "2 9")
    testkit.Check(t, "verify one pair: no areas", len(v.VerifyAreas), 0)
    _, ok = commands.SetVerify(v, "1 2 h")
    testkit.Check(t, "verify H with no columns", testkit.LastMsg(v, ok), "Missing operand(s)")
    // hexadecimal: codes, code points in UTF-8, ** past FF, tab fillers
    u, _ := editor.FromUTF8(v, "\xc3\xa9\xe2\x9c\x93")
    testkit.Check(t, "hexText", editor.HexText(v, "Az\t\xFF"+u), "417A09  E9**")
    h, _ := editor.HexChar(v, 0x41)
    testkit.Check(t, "hexChar ASCII", h, "A")
    h, _ = editor.HexChar(v, 0xE9)
    testkit.Check(t, "hexChar U+00E9 (UTF-8 file)", editor.ToUTF8(v, h), "\xc3\xa9")
    commands.SetVerify(v, "1 *")
    _, ok = commands.SetVerify(v, "5 2")
    testkit.Check(t, "verify 5 2", testkit.LastMsg(v, ok), "Invalid operand: 2")
    _, ok = commands.SetVerify(v, "0")
    testkit.Check(t, "verify 0", testkit.LastMsg(v, ok), "Invalid operand: 0")
    commands.SetTextwrap(v, "on")
    testkit.Check(t, "textwrap on", v.Textwrap, true)
    v.VerifyL, v.VerifyR = 1, 0
    testkit.Check(t, "rows: short line", screen.LineRows(v, 2, 4, 1), 2)
    testkit.Check(t, "rows: exactly fills (room for one more)", screen.LineRows(v, 1, 10, 1), 2)
    testkit.Check(t, "rows: 10 chars in 4 columns", screen.LineRows(v, 1, 4, 1), 3)
    testkit.Check(t, "rows: empty line", screen.LineRows(v, 3, 4, 1), 1)
    testkit.Check(t, "rows: Top of File", screen.LineRows(v, 0, 4, 1), 1)
    v.VerifyR = 12
    testkit.Check(t, "rows: VERIFY 1 12 in 4 columns", screen.LineRows(v, 1, 4, 1), 3)
    v.VerifyR = 0
    v.Textwrap = false
    testkit.Check(t, "rows: TEXTWRAP OFF", screen.LineRows(v, 1, 4, 1), 1)
    commands.MergeLine(v, 1, "WXYZ", 5, nil)
    testkit.Check(t, "merge a row by its first column", v.Lt(1), "abcdWXYZij")
    commands.MergeLine(v, 2, "  ++", 8, nil)
    testkit.Check(t, "merge past the end of a line", v.Lt(2), "short    ++")
    testkit.Check(t, "sameID: line's first row", screen.SameID(editor.FieldID{Kind: "DATA", L: 4, Has: 2},
        editor.FieldID{Kind: "DATA", L: 4, Col: 9, Has: 3}), true)
    testkit.Check(t, "sameID: different row", screen.SameID(editor.FieldID{Kind: "DATA", L: 4, Col: 1, Has: 3},
        editor.FieldID{Kind: "DATA", L: 4, Col: 9, Has: 3}), false)
}

// pend is the pending prefix commands: "line:text ...".
func pend(v *editor.View) string {
    var ks []string
    for k := range v.Pending {
        ks = append(ks, k)
    }
    sort.Strings(ks)
    var out []string
    for _, k := range ks {
        out = append(out, utils.Itoa(v.Marks[k])+":"+v.Pending[k].Text)
    }
    return strings.Join(out, " ")
}

func five(t *testing.T) *editor.View { return testkit.Aview(t, []string{"1", "2", "3", "4", "5"}) }

func TestPrefixCommands(t *testing.T) {
    testkit.Ut(t)
    v := five(t)
    testkit.Check(t, "prefix A", testkit.Pfx(v, testkit.Pin{L: 2, Text: "a", Shadow: false}), "1|2||3|4|5")
    testkit.Check(t, "prefix A puts the cursor on the new line", testkit.CursorLine(v), 3)
    testkit.Check(t, "prefix 2I", testkit.Pfx(testkit.Aview(t, []string{"1", "2", "3"}), testkit.Pin{L: 1, Text: "2i", Shadow: false}), "1|||2|3")
    testkit.Check(t, "prefix A on TOF", testkit.Pfx(testkit.Aview(t, []string{"1"}), testkit.Pin{L: 0, Text: "a", Shadow: false}), "|1")
    testkit.Check(t, "prefix D", testkit.Pfx(five(t), testkit.Pin{L: 2, Text: "d", Shadow: false}), "1|3|4|5")
    testkit.Check(t, "prefix D2 and 2D", testkit.Pfx(five(t), testkit.Pin{L: 1, Text: "d2", Shadow: false}, testkit.Pin{L: 4, Text: "2d", Shadow: false}), "3")
    // D (C, M, X) with +n, -n, * and -*
    testkit.Check(t, "prefix D+2", testkit.Pfx(five(t), testkit.Pin{L: 2, Text: "d+2", Shadow: false}), "1|4|5")
    testkit.Check(t, "prefix D-3", testkit.Pfx(five(t), testkit.Pin{L: 4, Text: "d-3", Shadow: false}), "1|5")
    testkit.Check(t, "prefix D-9 stops at the first line", testkit.Pfx(five(t), testkit.Pin{L: 2, Text: "d-9", Shadow: false}), "3|4|5")
    testkit.Check(t, "prefix D*", testkit.Pfx(five(t), testkit.Pin{L: 3, Text: "d*", Shadow: false}), "1|2")
    testkit.Check(t, "prefix D-*", testkit.Pfx(five(t), testkit.Pin{L: 3, Text: "d-*", Shadow: false}), "4|5")
    testkit.Check(t, "prefix C-2 F", testkit.Pfx(five(t), testkit.Pin{L: 3, Text: "c-2", Shadow: false}, testkit.Pin{L: 5, Text: "f", Shadow: false}), "1|2|3|4|5|2|3")
    testkit.Check(t, "prefix M* P", testkit.Pfx(five(t), testkit.Pin{L: 4, Text: "m*", Shadow: false}, testkit.Pin{L: 1, Text: "p", Shadow: false}), "4|5|1|2|3")
    v = five(t)
    testkit.Pfx(v, testkit.Pin{L: 3, Text: "x-2", Shadow: false})
    testkit.Check(t, "prefix X-2 excludes the two lines up to it", sels(v, 2, 3, 4), "110")
    for _, x := range []string{"a-2", "a*", "d-", "3d*", "s*", "\"*"} {
        v = testkit.Aview(t, []string{"1", "2"})
        testkit.Pfx(v, testkit.Pin{L: 1, Text: x, Shadow: false})
        invalid := false
        for _, m := range v.Msgs {
            if strings.Contains(m, "Invalid prefix subcommand") {
                invalid = true
            }
        }
        testkit.Check(t, "prefix "+x+" is not a prefix command", invalid, true)
    }
    v = five(t)
    testkit.Check(t, "prefix DD waits for its pair", testkit.Pfx(v, testkit.Pin{L: 2, Text: "dd", Shadow: false}), "1|2|3|4|5")
    testkit.Check(t, "pending DD", pend(v), "2:DD")
    testkit.Check(t, "prefix DD pair", testkit.Pfx(v, testkit.Pin{L: 4, Text: "dd", Shadow: false}), "1|5")
    testkit.Check(t, "nothing pending after", pend(v), "")
    testkit.Check(t, "prefix C F", testkit.Pfx(five(t), testkit.Pin{L: 1, Text: "c", Shadow: false}, testkit.Pin{L: 4, Text: "f", Shadow: false}), "1|2|3|4|1|5")
    testkit.Check(t, "prefix C2 P", testkit.Pfx(five(t), testkit.Pin{L: 1, Text: "c2", Shadow: false}, testkit.Pin{L: 5, Text: "p", Shadow: false}), "1|2|3|4|1|2|5")
    testkit.Check(t, "prefix CC F", testkit.Pfx(five(t), testkit.Pin{L: 2, Text: "cc", Shadow: false}, testkit.Pin{L: 3, Text: "cc", Shadow: false}, testkit.Pin{L: 5, Text: "f", Shadow: false}), "1|2|3|4|5|2|3")
    testkit.Check(t, "prefix M F", testkit.Pfx(five(t), testkit.Pin{L: 1, Text: "m", Shadow: false}, testkit.Pin{L: 3, Text: "f", Shadow: false}), "2|3|1|4|5")
    testkit.Check(t, "prefix MM P", testkit.Pfx(five(t), testkit.Pin{L: 4, Text: "mm", Shadow: false}, testkit.Pin{L: 5, Text: "mm", Shadow: false}, testkit.Pin{L: 1, Text: "p", Shadow: false}), "4|5|1|2|3")
    testkit.Check(t, "prefix F on TOF", testkit.Pfx(testkit.Aview(t, []string{"1", "2"}), testkit.Pin{L: 2, Text: "c", Shadow: false}, testkit.Pin{L: 0, Text: "f", Shadow: false}), "2|1|2")
    v = testkit.Aview(t, []string{"1", "2", "3"})
    testkit.Check(t, "prefix C waits for F", testkit.Pfx(v, testkit.Pin{L: 1, Text: "c", Shadow: false}), "1|2|3")
    testkit.Check(t, "prefix C pending", pend(v), "1:C")
    testkit.Check(t, "prefix F in a later attention", testkit.Pfx(v, testkit.Pin{L: 3, Text: "f", Shadow: false}), "1|2|3|1")
    testkit.Check(t, "prefix MM into itself", testkit.Pfx(testkit.Aview(t, []string{"1", "2", "3", "4"}),
        testkit.Pin{L: 1, Text: "mm", Shadow: false}, testkit.Pin{L: 3, Text: "mm", Shadow: false}, testkit.Pin{L: 2, Text: "f", Shadow: false}), "1|2|3|4")
    testkit.Check(t, "prefix \"", testkit.Pfx(testkit.Aview(t, []string{"1", "2"}), testkit.Pin{L: 1, Text: "\"", Shadow: false}), "1|1|2")
    testkit.Check(t, "prefix \"3", testkit.Pfx(testkit.Aview(t, []string{"1", "2"}), testkit.Pin{L: 2, Text: "\"3", Shadow: false}), "1|2|2|2|2")
    testkit.Check(t, "prefix \"\" block twice", testkit.Pfx(testkit.Aview(t, []string{"1", "2", "3"}),
        testkit.Pin{L: 1, Text: "\"\"2", Shadow: false}, testkit.Pin{L: 2, Text: "\"\"", Shadow: false}), "1|2|1|2|1|2|3")
    // the cursor goes to the first copy (the first line of a block's)
    v = testkit.Aview(t, []string{"1", "2", "3"})
    testkit.Pfx(v, testkit.Pin{L: 2, Text: "\"2", Shadow: false})
    testkit.Check(t, "prefix \" cursor", testkit.CursorLine(v), 3)
    v = testkit.Aview(t, []string{"1", "2", "3"})
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "\"\"", Shadow: false}, testkit.Pin{L: 2, Text: "\"\"", Shadow: false})
    testkit.Check(t, "prefix \"\" cursor", testkit.CursorLine(v), 3)
    // shifts: the first line shifted; X: the first line shown after the
    // shadow line; F/P: the first line copied or moved
    for _, c := range []struct {
        desc string
        in   []testkit.Pin
        want int
    }{
        {">", []testkit.Pin{{L: 2, Text: ">", Shadow: false}}, 2},
        {"<<", []testkit.Pin{{L: 2, Text: "<<", Shadow: false}, {L: 3, Text: "<<", Shadow: false}}, 2},
        {"XX", []testkit.Pin{{L: 2, Text: "xx", Shadow: false}, {L: 3, Text: "xx", Shadow: false}}, 4},
        {"X", []testkit.Pin{{L: 5, Text: "x", Shadow: false}}, -1},
        {"C F", []testkit.Pin{{L: 1, Text: "c", Shadow: false}, {L: 3, Text: "f", Shadow: false}}, 4},
        {"M F down", []testkit.Pin{{L: 1, Text: "m", Shadow: false}, {L: 3, Text: "f", Shadow: false}}, 3},
        {"M P up", []testkit.Pin{{L: 4, Text: "m", Shadow: false}, {L: 1, Text: "p", Shadow: false}}, 1},
        {"CC P", []testkit.Pin{{L: 1, Text: "cc", Shadow: false}, {L: 2, Text: "cc", Shadow: false}, {L: 4, Text: "p", Shadow: false}}, 4},
    } {
        v = five(t)
        v.Cursor = nil
        testkit.Pfx(v, c.in...)
        testkit.Check(t, "prefix "+c.desc+" cursor", testkit.CursorLine(v), c.want)
    }
    v = five(t)
    testkit.Pfx(v, testkit.Pin{L: 2, Text: "xx", Shadow: false}, testkit.Pin{L: 4, Text: "xx", Shadow: false})
    testkit.Pfx(v, testkit.Pin{L: 2, Text: "s2", Shadow: true})
    testkit.Check(t, "prefix S cursor", testkit.CursorLine(v), 2)
    testkit.Pfx(v, testkit.Pin{L: 4, Text: "s-1", Shadow: true})
    testkit.Check(t, "prefix S-1 cursor", testkit.CursorLine(v), 4)
    testkit.Check(t, "prefix <2", testkit.Pfx(testkit.Aview(t, []string{"  abc", "x"}), testkit.Pin{L: 1, Text: "<2", Shadow: false}), "abc|x")
    testkit.Check(t, "prefix >3", testkit.Pfx(testkit.Aview(t, []string{"abc", ""}), testkit.Pin{L: 1, Text: ">3", Shadow: false}, testkit.Pin{L: 2, Text: ">", Shadow: false}), "   abc|")
    testkit.Check(t, "prefix >> block", testkit.Pfx(testkit.Aview(t, []string{"a", "b", "c"}), testkit.Pin{L: 1, Text: ">>", Shadow: false}, testkit.Pin{L: 2, Text: ">>", Shadow: false}), " a| b|c")
    v = five(t)
    testkit.Pfx(v, testkit.Pin{L: 2, Text: "xx", Shadow: false}, testkit.Pin{L: 4, Text: "xx", Shadow: false})
    testkit.Check(t, "prefix XX excludes", sels(v, 1, 2, 3, 4, 5), "01110")
    testkit.Pfx(v, testkit.Pin{L: 2, Text: "s1", Shadow: true})
    testkit.Check(t, "prefix S1 on a shadow line", sels(v, 2, 3, 4), "011")
    testkit.Pfx(v, testkit.Pin{L: 3, Text: "s-1", Shadow: true})
    testkit.Check(t, "prefix S-1", sels(v, 3, 4), "10")
    testkit.Pfx(v, testkit.Pin{L: 3, Text: "s", Shadow: true})
    testkit.Check(t, "prefix S", sels(v, 3), "0")
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "x", Shadow: false})
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "d", Shadow: true})
    testkit.Check(t, "prefix D on a shadow line", testkit.MsgOf(v), "Only S can be used on a shadow line")
    v = testkit.Aview(t, []string{"1", "2", "3"})
    testkit.Pfx(v, testkit.Pin{L: 3, Text: "/", Shadow: false}, testkit.Pin{L: 1, Text: ".top", Shadow: false})
    testkit.Check(t, "prefix / and .name", fmt.Sprint(v.Cur, v.Points["TOP"]), "3 1")
    v = testkit.Aview(t, []string{"1", "2"})
    testkit.Check(t, "invalid prefix stays", testkit.Pfx(v, testkit.Pin{L: 1, Text: "zz", Shadow: false})+" "+pend(v)+" "+testkit.MsgOf(v),
        "1|2 1:ZZ Invalid prefix subcommand: ZZ")
    testkit.Check(t, "blanking cancels", testkit.Pfx(v, testkit.Pin{L: 1, Text: "", Shadow: false})+" "+pend(v), "1|2 ")
    v = testkit.Aview(t, []string{"1", "2", "3"})
    testkit.Pfx(v, testkit.Pin{L: 3, Text: "dd", Shadow: false})
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "a", Shadow: false})
    testkit.Check(t, "pending follows its line", pend(v), "4:DD")
    v = testkit.Aview(t, []string{"  abc", "x"})
    commands.SetPrefix(v, "synonym L <")
    testkit.Check(t, "prefix synonym", testkit.Pfx(v, testkit.Pin{L: 1, Text: "l2", Shadow: false}), "abc|x")
    commands.SetPrefix(v, "syn O PREFOVLY")
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "o", Shadow: false})
    testkit.Check(t, "prefix macro synonym", testkit.MsgOf(v), "Prefix macro not found: PREFOVLY")
    // SET PENDING and QUERY PENDING (for prefix macros)
    v = five(t)
    v.Cur = 2
    commands.SetCommand(v, "pending block LL")
    v.Cur = 4
    commands.SetCommand(v, "pending on A3")
    testkit.Check(t, "Q PENDING *", testkit.Q(v, "pending *"), "PENDING 2 LL LL BLOCK   ")
    testkit.Check(t, "Q PENDING BLOCK", testkit.Q(v, "pending block * :3 *"), "PENDING")
    testkit.Check(t, "Q PENDING by name", testkit.Q(v, "pending a"), "PENDING 4 A A  3  ")
    testkit.Check(t, "Q PENDING none", testkit.Q(v, "pending zz"), "PENDING")
    commands.SetPrefix(v, "synonym LL L")
    testkit.Check(t, "Q PENDING OLDNAME", testkit.Q(v, "pending oldname l"), "PENDING 2 LL L BLOCK   ")
    testkit.Check(t, "Q PENDING target1 target2", testkit.Q(v, "pending * :3 +2"), "PENDING 4 A A  3  ")
    commands.SetCommand(v, "pending off")
    testkit.Check(t, "SET PENDING OFF", testkit.Q(v, "pending a"), "PENDING")
    commands.SetCommand(v, "pending error XX3")
    s, _ := screen.PendingOn(v, 4)
    testkit.Check(t, "SET PENDING ERROR is shown with ?", s, "?XX3")
    testkit.Check(t, "an ERROR entry is not pending", screen.PendingAny(v), true)
    _, ok := commands.SetCommand(v, "pending frob x")
    testkit.Check(t, "SET PENDING bad", ok, false)
    v = testkit.Aview(t, []string{"  abc", "x"})
    commands.SetPrefix(v, "synonym L <")
    commands.SetPrefix(v, "on ri")
    testkit.Check(t, "set prefix on right", v.Prefix, "RIGHT")
    commands.SetPrefix(v, "off")
    testkit.Check(t, "set prefix off", v.Prefix, "")
    commands.SetPrefix(v, "nulls")
    testkit.Check(t, "set prefix nulls", v.Prefix, "LEFT")
}
