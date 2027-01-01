package editor_test

// Unit tests of CHANGE, UNDO, VARBLANK and SPAN, the PF keys, paging and
// the line primitives -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/testkit"
)

func TestChange(t *testing.T) {
    testkit.Ut(t)
    a6 := "a1 a2 a3 a4 a5 a6"
    v := testkit.Aview(t, []string{a6, a6, a6, a6})
    testkit.Check(t, "user example c/a/b/+3 2 4", testkit.Chg(v, "/a/b/+3 2 4"),
        "a1 a2 a3 b4 b5 a6|a1 a2 a3 b4 b5 a6|a1 a2 a3 b4 b5 a6|"+a6)
    testkit.Check(t, "stay off: last line scanned is current", v.Cur, 3)
    v = testkit.Aview(t, []string{a6, a6})
    testkit.Check(t, "default: first occurrence, current line", testkit.Chg(v, "/a/x/"), "x1 a2 a3 a4 a5 a6|"+a6)
    testkit.Check(t, "single line leaves current", v.Cur, 1)
    v = testkit.Aview(t, []string{a6})
    testkit.Check(t, "all occurrences", testkit.Chg(v, "/a/x/ 1 *"), "x1 x2 x3 x4 x5 x6")
    v = testkit.Aview(t, []string{a6})
    testkit.Check(t, "m beyond occurrences", testkit.Chg(v, "/a/x/ 1 * 7"), "ERROR No line(s) changed")
    v = testkit.Aview(t, []string{"abc", "abc", "abc"})
    testkit.Check(t, "* target", testkit.Chg(v, "/b/X/ *"), "aXc|aXc|aXc")
    testkit.Check(t, "multi-line message", testkit.MsgOf(v), "3 occurrence(s) changed on 3 line(s)")
    v = testkit.Aview(t, []string{"abc"})
    testkit.Check(t, "other delimiter", testkit.Chg(v, "!b!XY!"), "aXYc")
    testkit.Check(t, "no closing delimiter", testkit.Chg(v, "!X!Z"), "aZYc")
    for _, c := range [][3]string{
        {"c/b/ deletes", "/b/", "ac"},
        {"c/b deletes", "/b", "ac"},
        {"letter delimiter", "qbqYq", "aYc"},
        {"c/b// deletes", "/b//", "ac"},
        {"c//x/ inserts at the start of the line", "//>> /", ">> abc"},
    } {
        testkit.Check(t, c[0], testkit.Chg(testkit.Aview(t, []string{"abc"}), c[1]), c[2])
    }
    testkit.Check(t, "delete string", testkit.Chg(testkit.Aview(t, []string{"abcb"}), "/b// 1 *"), "ac")
    v = testkit.Aview(t, []string{"abcdef"})
    v.ZoneL = 3
    testkit.Check(t, "c//x/ with a zone inserts at the zone start", testkit.Chg(v, "//>/"), "ab>cdef")
    testkit.Check(t, "non-overlapping", testkit.Chg(testkit.Aview(t, []string{"aaaa"}), "/aa/b/ 1 *"), "bb")
    testkit.Check(t, "case respect", testkit.Chg(testkit.Aview(t, []string{"abAB"}), "/ab/x/ 1 *"), "xAB")
    v = testkit.Aview(t, []string{"abAB"})
    v.CaseIgnore = true
    testkit.Check(t, "case ignore", testkit.Chg(v, "/ab/x/ 1 *"), "xx")
    v = testkit.Aview(t, []string{"ab ab ab"})
    v.ZoneL, v.ZoneR = 4, 5
    testkit.Check(t, "zone", testkit.Chg(v, "/ab/x/ 1 *"), "ab x ab")
    for _, c := range [][4]string{
        {"arbchar substitutes gaps", "a(xyz)b", "/($)/[$]/", "a[xyz]b"},
        {"arbchar swap", "key=value", "/$=$/$:$/", "key:value"},
        {"arbchar length (a run of the same letter)", "abbbc", "/a$c/X/", "X"},
    } {
        v = testkit.Aview(t, []string{c[1]})
        v.ArbOn = true
        testkit.Check(t, c[0], testkit.Chg(v, c[2]), c[3])
    }
    testkit.Check(t, "arb off: $ literal", testkit.Chg(testkit.Aview(t, []string{"a$b"}), "/$/S/"), "aSb")
    v = testkit.Aview(t, []string{"abc", "abc", "abc"})
    v.Stay = true
    testkit.Chg(v, "/b/X/ *")
    testkit.Check(t, "stay on", v.Cur, 1)
    v = testkit.Aview(t, []string{"abc", "abc", "abc"})
    testkit.Check(t, "nothing changed", testkit.Chg(v, "/zzz/X/ *"), "ERROR No line(s) changed")
    testkit.Check(t, "stay off moves even if nothing changed", v.Cur, 4)
    v = testkit.Aview(t, []string{"abc", "abc", "abc"})
    v.Stay = true
    testkit.Chg(v, "/zzz/X/ *")
    testkit.Check(t, "stay on, nothing changed", v.Cur, 1)
    testkit.Check(t, "target not found", testkit.Chg(testkit.Aview(t, []string{"abc", "xyz"}), "/b/X/ /nothere/"), "ERROR Target not found")
    v = testkit.Aview(t, []string{"abc"})
    testkit.Check(t, "bad n", testkit.Chg(v, "/b/X/ 1 0"), "ERROR Invalid operand: 0")
    testkit.Check(t, "target, n and m", testkit.Chg(v, "/b/X/ 1 1 1"), "aXc")
    testkit.Check(t, "too many operands", testkit.Chg(v, "/X/b/ 1 1 1 9"), "ERROR Invalid operand: 9")
    testkit.Check(t, "no operand", testkit.Chg(v, ""), "ERROR Missing operand(s)")
    v = testkit.Aview(t, []string{"abc", "abc", "abc", "abc"})
    v.Cur = 4
    testkit.Check(t, "backward target", testkit.Chg(v, "/b/X/ -2"), "abc|abc|aXc|aXc")
    testkit.Check(t, "backward stay off -> topmost line", v.Cur, 3)
    // (as on VM: C/a/X/ -3 at line 10 of 20 changes lines 8, 9 and 10)
    v = testkit.Aview(t, testkit.RepeatLines(20, "a"))
    v.Cur = 10
    v.Stay = true
    testkit.Check(t, "VM: c/a/X/ -3 at line 10", testkit.Chg(v, "/a/X/ -3"), "a|a|a|a|a|a|a|X|X|X|a|a|a|a|a|a|a|a|a|a")
    testkit.Check(t, "VM: message", testkit.MsgOf(v), "3 occurrence(s) changed on 3 line(s)")
    // (as on VM with STAY OFF, from line 1 of 20)
    for _, c := range []struct {
        desc, s  string
        cur, end int
    }{
        {"VM: c/a/X/ 3 leaves line 3 current", "/a/X/ 3", 1, 3},
        {"VM: c/a/X/ * leaves End of File current", "/a/X/ *", 1, 21},
        {"count past the end leaves End of File current", "/a/X/ 99", 1, 21},
        {"one-line change on the last line stays there", "/a/X/", 20, 20},
        {"-* leaves Top of File current", "/a/X/ -*", 5, 0},
    } {
        v = testkit.Aview(t, testkit.RepeatLines(20, "a"))
        v.Cur = c.cur
        testkit.Chg(v, c.s)
        testkit.Check(t, c.desc, v.Cur, c.end)
    }
}

func TestUndo(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"one", "two", "three"})
    testkit.Step(v, func() { commands.CmdChange(v, "/o/0/ * *") })
    v.Cur = 1
    testkit.Step(v, func() { commands.CmdChange(v, "/e/E/ * *") })
    testkit.Check(t, "before undo", testkit.Joined(v), "0nE|tw0|thrEE")
    commands.CmdUndo(v, "")
    testkit.Check(t, "undo 1", testkit.Joined(v), "0ne|tw0|three")
    commands.CmdUndo(v, "")
    testkit.Check(t, "undo 2", testkit.Joined(v), "one|two|three")
    _, ok := commands.CmdUndo(v, "")
    testkit.Check(t, "nothing to undo", testkit.LastMsg(v, ok), "Nothing to undo")
    v.Cur = 1
    testkit.Step(v, func() { commands.CmdChange(v, "/o/0/") })
    testkit.Step(v, func() { commands.CmdChange(v, "/t/T/ *") })
    commands.CmdUndo(v, "*")
    testkit.Check(t, "undo *", testkit.Joined(v), "one|two|three")
    testkit.Step(v, func() {})
    testkit.Check(t, "an empty step is not kept", len(v.Fd.Undo), 0)
}

func TestVarblankSpan(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"the    quick  brown", "the quick", "end of", "line here"})
    f := func(desc, s string, cur int, want string) {
        t.Helper()
        testkit.Check(t, desc, testkit.Findt(v, s, cur), want)
    }
    f("varblank off", "/the quick/", 0, "2 0")
    v.Varblank = true
    f("varblank on", "/the quick/", 0, "1 0")
    f("varblank needs a blank", "/thequick/", 0, "- 2")
    v.Cur = 1
    testkit.Check(t, "varblank in change", testkit.Chg(v, "/quick brown/fast fox/"), "the    fast fox|the quick|end of|line here")
    v.Varblank = false
    f("span off", "/of line/", 0, "- 2")
    v.SpanOn = true
    v.SpanBlank = true
    f("span on (blank)", "/of line/", 0, "3 0")
    f("span must start in the line", "/line here/", 2, "4 0")
    v.SpanBlank = false
    f("span noblank", "/ofline/", 0, "3 0")
    f("span noblank, blank does not match", "/of line/", 0, "- 2")
    v.SpanBlank = true
    v.SpanN = 2
    f("span 2 lines only", "/quick end of line/", 0, "- 2")
    v.SpanN = 3
    f("span 3 lines", "/quick end of line/", 0, "2 0")
    v.SpanN = 2
    commands.SetSpan(v, "on noblank 4")
    testkit.Check(t, "set span", fmt.Sprint(v.SpanOn, v.SpanBlank, v.SpanN), "true false 4")
    commands.SetSpan(v, "off b *")
    testkit.Check(t, "set span *", fmt.Sprint(v.SpanOn, v.SpanBlank, v.SpanN), "false true 0")
    _, ok := commands.SetSpan(v, "on x")
    testkit.Check(t, "set span bad", testkit.LastMsg(v, ok), "Invalid operand: x")
    commands.SetVarblank(v, "on")
    testkit.Check(t, "set varblank", v.Varblank, true)
}

func TestPfKeys(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, testkit.RepeatLines(20, "a"))
    testkit.Check(t, "PF4 initial", testkit.Pfshow(v, "PF4"), "BEFORE TABKEY")
    testkit.Check(t, "PF6 initial", testkit.Pfshow(v, "PF6"), "ONLY ?")
    testkit.Check(t, "PF9 initial", testkit.Pfshow(v, "PF9"), "ONLY =")
    testkit.Check(t, "PF12 initial", testkit.Pfshow(v, "PF12"), "BEFORE CURSOR HOME")
    testkit.Check(t, "PF17 initial", testkit.Pfshow(v, "PF17"), "BEFORE SCHANGE 18")
    testkit.Check(t, "PF16 initial", testkit.Pfshow(v, "PF16"), "BEFORE TABKEY")
    commands.SetPf(v, "4 tabkey")
    testkit.Check(t, "set pf4 tabkey", testkit.Pfshow(v, "PF4"), "BEFORE TABKEY")
    commands.SetPf(v, "20 ?")
    testkit.Check(t, "set pf ? defaults ONLY", testkit.Pfshow(v, "PF20"), "ONLY ?")
    commands.SetPf(v, "21 =")
    testkit.Check(t, "set pf = defaults ONLY", testkit.Pfshow(v, "PF21"), "ONLY =")
    commands.SetPf(v, "22 after next 2")
    testkit.Check(t, "set pf after", testkit.Pfshow(v, "PF22"), "AFTER next 2")
    commands.SetPf(v, "23 befored")
    testkit.Check(t, "mode word must be a word", testkit.Pfshow(v, "PF23"), "BEFORE befored")
    commands.SetPf(v, "23")
    testkit.Check(t, "set pf undefines", testkit.Pfshow(v, "PF23"), "undefined")
    commands.SetPf(v, "22 ONLY")
    testkit.Check(t, "mode only, no string", testkit.Pfshow(v, "PF22"), "undefined")
    _, ok := commands.SetPf(v, "25 top")
    testkit.Check(t, "bad pf number", testkit.LastMsg(v, ok), "Invalid PF key: PF25")
    commands.SetCommand(v, "pf24 ignore top")
    testkit.Check(t, "PF via SET", testkit.Pfshow(v, "PF24"), "IGNORE top")
    testkit.Check(t, "local keys", editor.LocalPf(v, "PF4")+editor.LocalPf(v, "PF16")+editor.LocalPf(v, "PF8"), "TABKEYTABKEY")
    // the modes, through handleAid
    v.Cur = 10
    testkit.Check(t, "BEFORE (VM: :3 then PF8 leaves line 3)", testkit.Press(v, "PF8", ":3"), "3|")
    commands.SetPf(v, "8 after forward")
    v.Cur = 10
    testkit.Check(t, "AFTER: :3 then FORWARD", testkit.Press(v, "PF8", ":3"), "21|")
    commands.SetPf(v, "7 only top")
    v.Cur = 10
    testkit.Check(t, "ONLY: command line left alone", testkit.Press(v, "PF7", ":3"), "0|:3")
    commands.SetPf(v, "7 ignore top")
    v.Cur = 10
    testkit.Check(t, "IGNORE with a command: only the command line", testkit.Press(v, "PF7", ":3"), "3|")
    v.Cur = 10
    testkit.Check(t, "IGNORE with an empty command line: the key", testkit.Press(v, "PF7", ""), "0|")
    commands.SetPf(v, "7")
    v.Cur = 10
    testkit.Check(t, "undefined key", testkit.Press(v, "PF7", ":3")+" "+testkit.MsgOf(v), "10|:3 F7 is undefined")
    v.Cur = 10
    testkit.Press(v, "ENTER", ":5")
    testkit.Check(t, "PF6 (ONLY ?) recalls", testkit.Press(v, "PF6", "junk"), "5|:5")
    commands.SetPf(v, "8 forward")
    testkit.Check(t, "BEFORE: failing command line stays", testkit.Press(v, "PF8", "/zzz/")+" "+testkit.MsgOf(v), "21|/zzz/ Target not found")
}

func TestPaging(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, testkit.RepeatLines(120, "a"))
    editor.Scr.Rows = 43
    v.Cur = 1
    commands.CmdForward(v, "")
    testkit.Check(t, "VM: 43 rows, PF8 from line 1 -> line 39", v.Cur, 39)
    commands.CmdBackward(v, "")
    testkit.Check(t, "BACKWARD the same distance", v.Cur, 1)
    v.Msgoverlay = true
    testkit.Check(t, "MSGLINE OVERLAY keeps no row: two more lines per page", editor.PageSize(v), 40)
    editor.Scr.Rows = 24
    v.Msgoverlay = false
    testkit.Check(t, "24 rows", editor.PageSize(v), 19)
    // FORWARD and BACKWARD at the ends
    v = testkit.Aview(t, testkit.RepeatLines(50, "a"))
    for _, c := range []struct {
        desc, cmd, arg string
        cur, end       int
    }{
        {"FORWARD 0: the first line", "F", "0", 30, 1},
        {"FORWARD from the last line: End of File", "F", "", 50, 51},
        {"FORWARD at End of File wraps to the first line", "F", "", 51, 1},
        {"FORWARD *: End of File", "F", "*", 1, 51},
        {"BACKWARD 0: the last line", "B", "0", 20, 50},
        {"BACKWARD from the first line: Top of File", "B", "", 1, 0},
        {"BACKWARD at Top of File wraps to the last line", "B", "", 0, 50},
        {"BACKWARD *: Top of File", "B", "*", 50, 0},
    } {
        v.Cur = c.cur
        if c.cmd == "F" {
            commands.CmdForward(v, c.arg)
        } else {
            commands.CmdBackward(v, c.arg)
        }
        testkit.Check(t, c.desc, v.Cur, c.end)
    }
}

func TestLinePrimitives(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c", "d"})
    v.Points["B"], v.Points["D"] = 2, 4
    v.Cur = 3
    testkit.Step(v, func() { editor.InsertLines(v, 1, []string{"x", "y"}, nil) })
    testkit.Check(t, "insert", testkit.Joined(v), "a|x|y|b|c|d")
    testkit.Check(t, "insert shifts points", fmt.Sprint(v.Points["B"], v.Points["D"]), "4 6")
    testkit.Check(t, "insert shifts current line", v.Cur, 5)
    testkit.Check(t, "insert keeps the lines in step", v.Nl(), 6)
    testkit.Step(v, func() { editor.DeleteLines(v, 4, 2) })
    testkit.Check(t, "delete", testkit.Joined(v), "a|x|y|d")
    _, has := v.Points["B"]
    testkit.Check(t, "delete drops names of deleted lines", has, false)
    testkit.Check(t, "delete shifts later points", v.Points["D"], 4)
    testkit.Check(t, "current line deleted -> line after", v.Cur, 4)
    commands.CmdUndo(v, "")
    testkit.Check(t, "undo delete", testkit.Joined(v), "a|x|y|b|c|d")
    testkit.Check(t, "undo restores deleted names", v.Points["B"], 4)
    commands.CmdUndo(v, "")
    testkit.Check(t, "undo insert", testkit.Joined(v), "a|b|c|d")
    testkit.Check(t, "undo insert: points back", fmt.Sprint(v.Points["B"], v.Points["D"]), "2 4")
    v = testkit.Aview(t, []string{"a", "b"})
    editor.InsertLines(v, 0, []string{"top"}, nil)
    testkit.Check(t, "insert at top", testkit.Joined(v), "top|a|b")
    editor.InsertLines(v, 3, []string{"end"}, nil)
    testkit.Check(t, "insert at end", testkit.Joined(v), "top|a|b|end")
    editor.DeleteLines(v, 3, 99)
    testkit.Check(t, "delete clips at the end", testkit.Joined(v), "top|a")
}
