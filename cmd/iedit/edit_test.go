package main

// Unit tests of CHANGE, UNDO, VARBLANK and SPAN, the PF keys, paging and
// the line primitives -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "testing"
)

func repeatLines(n int, s string) []string {
    l := make([]string, n)
    for i := range l {
        l[i] = s
    }
    return l
}

func TestChange(t *testing.T) {
    ut(t)
    a6 := "a1 a2 a3 a4 a5 a6"
    v := aview(t, []string{a6, a6, a6, a6})
    check(t, "user example c/a/b/+3 2 4", chg(v, "/a/b/+3 2 4"),
        "a1 a2 a3 b4 b5 a6|a1 a2 a3 b4 b5 a6|a1 a2 a3 b4 b5 a6|"+a6)
    check(t, "stay off: last line scanned is current", v.cur, 3)
    v = aview(t, []string{a6, a6})
    check(t, "default: first occurrence, current line", chg(v, "/a/x/"), "x1 a2 a3 a4 a5 a6|"+a6)
    check(t, "single line leaves current", v.cur, 1)
    v = aview(t, []string{a6})
    check(t, "all occurrences", chg(v, "/a/x/ 1 *"), "x1 x2 x3 x4 x5 x6")
    v = aview(t, []string{a6})
    check(t, "m beyond occurrences", chg(v, "/a/x/ 1 * 7"), "ERROR No line(s) changed")
    v = aview(t, []string{"abc", "abc", "abc"})
    check(t, "* target", chg(v, "/b/X/ *"), "aXc|aXc|aXc")
    check(t, "multi-line message", msgOf(v), "3 occurrence(s) changed on 3 line(s)")
    v = aview(t, []string{"abc"})
    check(t, "other delimiter", chg(v, "!b!XY!"), "aXYc")
    check(t, "no closing delimiter", chg(v, "!X!Z"), "aZYc")
    for _, c := range [][3]string{
        {"c/b/ deletes", "/b/", "ac"},
        {"c/b deletes", "/b", "ac"},
        {"letter delimiter", "qbqYq", "aYc"},
        {"c/b// deletes", "/b//", "ac"},
        {"c//x/ inserts at the start of the line", "//>> /", ">> abc"},
    } {
        check(t, c[0], chg(aview(t, []string{"abc"}), c[1]), c[2])
    }
    check(t, "delete string", chg(aview(t, []string{"abcb"}), "/b// 1 *"), "ac")
    v = aview(t, []string{"abcdef"})
    v.zoneL = 3
    check(t, "c//x/ with a zone inserts at the zone start", chg(v, "//>/"), "ab>cdef")
    check(t, "non-overlapping", chg(aview(t, []string{"aaaa"}), "/aa/b/ 1 *"), "bb")
    check(t, "case respect", chg(aview(t, []string{"abAB"}), "/ab/x/ 1 *"), "xAB")
    v = aview(t, []string{"abAB"})
    v.caseIgnore = true
    check(t, "case ignore", chg(v, "/ab/x/ 1 *"), "xx")
    v = aview(t, []string{"ab ab ab"})
    v.zoneL, v.zoneR = 4, 5
    check(t, "zone", chg(v, "/ab/x/ 1 *"), "ab x ab")
    for _, c := range [][4]string{
        {"arbchar substitutes gaps", "a(xyz)b", "/($)/[$]/", "a[xyz]b"},
        {"arbchar swap", "key=value", "/$=$/$:$/", "key:value"},
        {"arbchar length (a run of the same letter)", "abbbc", "/a$c/X/", "X"},
    } {
        v = aview(t, []string{c[1]})
        v.arbOn = true
        check(t, c[0], chg(v, c[2]), c[3])
    }
    check(t, "arb off: $ literal", chg(aview(t, []string{"a$b"}), "/$/S/"), "aSb")
    v = aview(t, []string{"abc", "abc", "abc"})
    v.stay = true
    chg(v, "/b/X/ *")
    check(t, "stay on", v.cur, 1)
    v = aview(t, []string{"abc", "abc", "abc"})
    check(t, "nothing changed", chg(v, "/zzz/X/ *"), "ERROR No line(s) changed")
    check(t, "stay off moves even if nothing changed", v.cur, 4)
    v = aview(t, []string{"abc", "abc", "abc"})
    v.stay = true
    chg(v, "/zzz/X/ *")
    check(t, "stay on, nothing changed", v.cur, 1)
    check(t, "target not found", chg(aview(t, []string{"abc", "xyz"}), "/b/X/ /nothere/"), "ERROR Target not found")
    v = aview(t, []string{"abc"})
    check(t, "bad n", chg(v, "/b/X/ 1 0"), "ERROR Invalid operand: 0")
    check(t, "target, n and m", chg(v, "/b/X/ 1 1 1"), "aXc")
    check(t, "too many operands", chg(v, "/X/b/ 1 1 1 9"), "ERROR Invalid operand: 9")
    check(t, "no operand", chg(v, ""), "ERROR Missing operand(s)")
    v = aview(t, []string{"abc", "abc", "abc", "abc"})
    v.cur = 4
    check(t, "backward target", chg(v, "/b/X/ -2"), "abc|abc|aXc|aXc")
    check(t, "backward stay off -> topmost line", v.cur, 3)
    // (as on VM: C/a/X/ -3 at line 10 of 20 changes lines 8, 9 and 10)
    v = aview(t, repeatLines(20, "a"))
    v.cur = 10
    v.stay = true
    check(t, "VM: c/a/X/ -3 at line 10", chg(v, "/a/X/ -3"), "a|a|a|a|a|a|a|X|X|X|a|a|a|a|a|a|a|a|a|a")
    check(t, "VM: message", msgOf(v), "3 occurrence(s) changed on 3 line(s)")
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
        v = aview(t, repeatLines(20, "a"))
        v.cur = c.cur
        chg(v, c.s)
        check(t, c.desc, v.cur, c.end)
    }
}

// step runs f as one step for UNDO.
func step(v *View, f func()) {
    beginStep(v)
    f()
    endStep(v)
}

func TestUndo(t *testing.T) {
    ut(t)
    v := aview(t, []string{"one", "two", "three"})
    step(v, func() { cmdChange(v, "/o/0/ * *") })
    v.cur = 1
    step(v, func() { cmdChange(v, "/e/E/ * *") })
    check(t, "before undo", joined(v), "0nE|tw0|thrEE")
    cmdUndo(v, "")
    check(t, "undo 1", joined(v), "0ne|tw0|three")
    cmdUndo(v, "")
    check(t, "undo 2", joined(v), "one|two|three")
    _, ok := cmdUndo(v, "")
    check(t, "nothing to undo", lastMsg(v, ok), "Nothing to undo")
    v.cur = 1
    step(v, func() { cmdChange(v, "/o/0/") })
    step(v, func() { cmdChange(v, "/t/T/ *") })
    cmdUndo(v, "*")
    check(t, "undo *", joined(v), "one|two|three")
    step(v, func() {})
    check(t, "an empty step is not kept", len(v.fd.undo), 0)
}

func TestVarblankSpan(t *testing.T) {
    ut(t)
    v := aview(t, []string{"the    quick  brown", "the quick", "end of", "line here"})
    f := func(desc, s string, cur int, want string) { t.Helper(); check(t, desc, findt(v, s, cur), want) }
    f("varblank off", "/the quick/", 0, "2 0")
    v.varblank = true
    f("varblank on", "/the quick/", 0, "1 0")
    f("varblank needs a blank", "/thequick/", 0, "- 2")
    v.cur = 1
    check(t, "varblank in change", chg(v, "/quick brown/fast fox/"), "the    fast fox|the quick|end of|line here")
    v.varblank = false
    f("span off", "/of line/", 0, "- 2")
    v.spanOn = true
    v.spanBlank = true
    f("span on (blank)", "/of line/", 0, "3 0")
    f("span must start in the line", "/line here/", 2, "4 0")
    v.spanBlank = false
    f("span noblank", "/ofline/", 0, "3 0")
    f("span noblank, blank does not match", "/of line/", 0, "- 2")
    v.spanBlank = true
    v.spanN = 2
    f("span 2 lines only", "/quick end of line/", 0, "- 2")
    v.spanN = 3
    f("span 3 lines", "/quick end of line/", 0, "2 0")
    v.spanN = 2
    setSpan(v, "on noblank 4")
    check(t, "set span", fmt.Sprint(v.spanOn, v.spanBlank, v.spanN), "true false 4")
    setSpan(v, "off b *")
    check(t, "set span *", fmt.Sprint(v.spanOn, v.spanBlank, v.spanN), "false true 0")
    _, ok := setSpan(v, "on x")
    check(t, "set span bad", lastMsg(v, ok), "Invalid operand: x")
    setVarblank(v, "on")
    check(t, "set varblank", v.varblank, true)
}

// pfshow is attention key k's definition in view v's file.
func pfshow(v *View, k string) string {
    d := keysOf(v)[k]
    if d == nil {
        return "undefined"
    }
    return d.mode + " " + d.str
}

// press presses attention key key with cmd on the command line:
// "line|command line".
func press(v *View, key, cmd string) string {
    v.cmdtext = cmd
    handleAid(v, &Aid{key: key, row: 1, col: 1})
    return itoa(v.cur) + "|" + v.cmdtext
}

func TestPfKeys(t *testing.T) {
    ut(t)
    v := aview(t, repeatLines(20, "a"))
    check(t, "PF4 initial", pfshow(v, "PF4"), "BEFORE TABKEY")
    check(t, "PF6 initial", pfshow(v, "PF6"), "ONLY ?")
    check(t, "PF9 initial", pfshow(v, "PF9"), "ONLY =")
    check(t, "PF12 initial", pfshow(v, "PF12"), "BEFORE CURSOR HOME")
    check(t, "PF17 initial", pfshow(v, "PF17"), "BEFORE SCHANGE 18")
    check(t, "PF16 initial", pfshow(v, "PF16"), "BEFORE TABKEY")
    setPf(v, "4 tabkey")
    check(t, "set pf4 tabkey", pfshow(v, "PF4"), "BEFORE TABKEY")
    setPf(v, "20 ?")
    check(t, "set pf ? defaults ONLY", pfshow(v, "PF20"), "ONLY ?")
    setPf(v, "21 =")
    check(t, "set pf = defaults ONLY", pfshow(v, "PF21"), "ONLY =")
    setPf(v, "22 after next 2")
    check(t, "set pf after", pfshow(v, "PF22"), "AFTER next 2")
    setPf(v, "23 befored")
    check(t, "mode word must be a word", pfshow(v, "PF23"), "BEFORE befored")
    setPf(v, "23")
    check(t, "set pf undefines", pfshow(v, "PF23"), "undefined")
    setPf(v, "22 ONLY")
    check(t, "mode only, no string", pfshow(v, "PF22"), "undefined")
    _, ok := setPf(v, "25 top")
    check(t, "bad pf number", lastMsg(v, ok), "Invalid PF key: PF25")
    setCommand(v, "pf24 ignore top")
    check(t, "PF via SET", pfshow(v, "PF24"), "IGNORE top")
    check(t, "local keys", localPf(v, "PF4")+localPf(v, "PF16")+localPf(v, "PF8"), "TABKEYTABKEY")
    // the modes, through handleAid
    v.cur = 10
    check(t, "BEFORE (VM: :3 then PF8 leaves line 3)", press(v, "PF8", ":3"), "3|")
    setPf(v, "8 after forward")
    v.cur = 10
    check(t, "AFTER: :3 then FORWARD", press(v, "PF8", ":3"), "21|")
    setPf(v, "7 only top")
    v.cur = 10
    check(t, "ONLY: command line left alone", press(v, "PF7", ":3"), "0|:3")
    setPf(v, "7 ignore top")
    v.cur = 10
    check(t, "IGNORE with a command: only the command line", press(v, "PF7", ":3"), "3|")
    v.cur = 10
    check(t, "IGNORE with an empty command line: the key", press(v, "PF7", ""), "0|")
    setPf(v, "7")
    v.cur = 10
    check(t, "undefined key", press(v, "PF7", ":3")+" "+msgOf(v), "10|:3 F7 is undefined")
    v.cur = 10
    press(v, "ENTER", ":5")
    check(t, "PF6 (ONLY ?) recalls", press(v, "PF6", "junk"), "5|:5")
    setPf(v, "8 forward")
    check(t, "BEFORE: failing command line stays", press(v, "PF8", "/zzz/")+" "+msgOf(v), "21|/zzz/ Target not found")
}

func TestPaging(t *testing.T) {
    ut(t)
    v := aview(t, repeatLines(120, "a"))
    scr.rows = 43
    v.cur = 1
    cmdForward(v, "")
    check(t, "VM: 43 rows, PF8 from line 1 -> line 39", v.cur, 39)
    cmdBackward(v, "")
    check(t, "BACKWARD the same distance", v.cur, 1)
    v.msgoverlay = true
    check(t, "MSGLINE OVERLAY keeps no row: two more lines per page", pageSize(v), 40)
    scr.rows = 24
    v.msgoverlay = false
    check(t, "24 rows", pageSize(v), 19)
    // FORWARD and BACKWARD at the ends
    v = aview(t, repeatLines(50, "a"))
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
        v.cur = c.cur
        if c.cmd == "F" {
            cmdForward(v, c.arg)
        } else {
            cmdBackward(v, c.arg)
        }
        check(t, c.desc, v.cur, c.end)
    }
}

func TestLinePrimitives(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c", "d"})
    v.points["B"], v.points["D"] = 2, 4
    v.cur = 3
    step(v, func() { insertLines(v, 1, []string{"x", "y"}, nil) })
    check(t, "insert", joined(v), "a|x|y|b|c|d")
    check(t, "insert shifts points", fmt.Sprint(v.points["B"], v.points["D"]), "4 6")
    check(t, "insert shifts current line", v.cur, 5)
    check(t, "insert keeps the lines in step", v.nl(), 6)
    step(v, func() { deleteLines(v, 4, 2) })
    check(t, "delete", joined(v), "a|x|y|d")
    _, has := v.points["B"]
    check(t, "delete drops names of deleted lines", has, false)
    check(t, "delete shifts later points", v.points["D"], 4)
    check(t, "current line deleted -> line after", v.cur, 4)
    cmdUndo(v, "")
    check(t, "undo delete", joined(v), "a|x|y|b|c|d")
    check(t, "undo restores deleted names", v.points["B"], 4)
    cmdUndo(v, "")
    check(t, "undo insert", joined(v), "a|b|c|d")
    check(t, "undo insert: points back", fmt.Sprint(v.points["B"], v.points["D"]), "2 4")
    v = aview(t, []string{"a", "b"})
    insertLines(v, 0, []string{"top"}, nil)
    check(t, "insert at top", joined(v), "top|a|b")
    insertLines(v, 3, []string{"end"}, nil)
    check(t, "insert at end", joined(v), "top|a|b|end")
    deleteLines(v, 3, 99)
    check(t, "delete clips at the end", joined(v), "top|a")
}
