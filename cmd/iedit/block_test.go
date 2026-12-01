package main

// Unit tests of blocks (MARK and the commands on them), the clipboard,
// TAG and SET HIGHLIGHT, some shared helpers, and JSON -- ported from the
// Icon version's unit tests.

import (
    "fmt"
    "strings"
    "testing"
)

// bc runs command c in v with the cursor at at (nil: on the command
// line), as one step: the lines joined, or "ERROR message".
func bc(v *View, c string, at ...int) string {
    v.aidpos = at
    if len(at) == 0 {
        v.aidpos = nil
    }
    v.msgs = nil
    beginStep(v)
    _, ok := command(v, c, false, "")
    endStep(v)
    if !ok {
        return "ERROR " + msgOf(v)
    }
    return joined(v)
}

// internalClip keeps the clipboard the editor's own during the test.
func internalClip(t *testing.T) {
    mode := clipMode
    clipMode = "INTERNAL"
    t.Cleanup(func() { clipMode, clipboard = mode, nil; resetBlock() })
}

// The commands on the block: MARK with its ends given, FILLBOX, case,
// SHIFT, DELETE, COPY, MOVE and OVERLAYBOX.
func TestBlockCommands(t *testing.T) {
    ut(t)
    internalClip(t)
    const fid = " /nonexistent/target_test"
    v := aview(t, []string{"abcdef", "ghijkl", "mnopqr", "stuvwx"})
    bc(v, "mark box 2 2 3 4")
    check(t, "MARK Box with the corners", q(v, "block"), "BLOCK BOX 2 2 3 4"+fid)
    bc(v, "mark line 3 1")
    check(t, "MARK Line with the ends", q(v, "block"), "BLOCK LINE 1 * 3 *"+fid)
    check(t, "MARK Line with a bad end", bc(v, "mark line 1 9"), "ERROR There is no line 9")
    check(t, "MARK Box needs four", bc(v, "mark box 1 2 3"), "ERROR Invalid operand: 1 2 3")
    bc(v, "mark box 2 2 3 4")
    check(t, "FILLBOX", bc(v, "fillbox *"), "abcdef|g***kl|m***qr|stuvwx")
    check(t, "FILLBOX two characters", bc(v, "fillbox ab"), "ERROR Invalid operand: ab")
    cmdUndo(v, "")
    check(t, "UPPERCASE BLOCK (BOX)", bc(v, "upper block"), "abcdef|gHIJkl|mNOPqr|stuvwx")
    check(t, "SHIFT RIGHT 1 BLOCK (BOX: in its columns)", bc(v, "shift right 1 block"), "abcdef|g HIkl|m NOqr|stuvwx")
    check(t, "SHIFT LEFT 2 BLOCK", bc(v, "shift left 2 block"), "abcdef|gI  kl|mO  qr|stuvwx")
    cmdUndo(v, "3")
    bc(v, "mark stream 1 5 2 2")
    bc(v, "upper block")
    check(t, "LOWERCASE BLOCK bad operand", bc(v, "lowercas block x"), "ERROR Invalid operand: x")
    check(t, "UPPERCASE BLOCK (STREAM)", joined(v), "abcdEF|GHijkl|mnopqr|stuvwx")
    cmdUndo(v, "")
    bc(v, "mark line 2 3")
    check(t, "SHIFT RIGHT 2 BLOCK (LINE)", bc(v, "shift r 2 block"), "abcdef|  ghijkl|  mnopqr|stuvwx")
    cmdUndo(v, "")
    check(t, "DELETE BLOCK (LINE)", bc(v, "delete block")+" "+q(v, "block"), "abcdef|stuvwx BLOCK NONE")
    check(t, "DELETE BLOCK with none", bc(v, "del block"), "ERROR No marked block in this file")
    cmdUndo(v, "")
    // COPY BLOCK: at the cursor; the copy becomes the block
    bc(v, "mark line 1 2")
    check(t, "COPY BLOCK (LINE) after the cursor's line", bc(v, "copy block", 4, 3)+" "+q(v, "block"),
        "abcdef|ghijkl|mnopqr|stuvwx|abcdef|ghijkl BLOCK LINE 5 * 6 *"+fid)
    check(t, "COPY BLOCK RESET", bc(v, "copy block reset", 0, 0)+" "+q(v, "block"),
        "abcdef|ghijkl|abcdef|ghijkl|mnopqr|stuvwx|abcdef|ghijkl BLOCK NONE")
    check(t, "COPY BLOCK RES is not RESET", bc(v, "copy block res"), "ERROR Invalid operand: res")
    // MOVE BLOCK
    v = aview(t, []string{"one", "two", "three", "four", "five"})
    bc(v, "mark line 1 2")
    check(t, "MOVE BLOCK into itself", bc(v, "move block", 1, 1), "ERROR The cursor is in the block")
    check(t, "MOVE BLOCK (LINE) down", bc(v, "move block", 4, 1)+" "+q(v, "block"),
        "three|four|one|two|five BLOCK LINE 3 * 4 *"+fid)
    check(t, "MOVE BLOCK (LINE) to the top", bc(v, "move block", 0, 0), "one|two|three|four|five")
    v = aview(t, []string{"abcdefgh", "ijklmnop", "qrstuvwx"})
    bc(v, "mark box 1 2 2 3")
    check(t, "MOVE BLOCK (BOX) right on its own lines", bc(v, "move block", 1, 7)+" "+q(v, "block"),
        "adefbcgh|ilmnjkop|qrstuvwx BLOCK BOX 1 5 2 6"+fid)
    check(t, "MOVE BLOCK (BOX) inside", bc(v, "move block", 2, 6), "ERROR The cursor is in the block")
    v = aview(t, []string{"abcdef", "ghijkl"})
    bc(v, "mark stream 1 3 1 4")
    check(t, "MOVE BLOCK (STREAM) along its line", bc(v, "move block", 1, 6), "abecdf|ghijkl")
    // OVERLAYBOX
    v = aview(t, []string{"abcdef", "ghijkl", "mnopqr"})
    bc(v, "mark box 1 1 2 2")
    check(t, "OVERLAYBOX (BOX) at the cursor", bc(v, "overlaybox", 2, 4)+" "+q(v, "block"),
        "abcdef|ghiabl|mnoghr BLOCK BOX 1 1 2 2"+fid)
    check(t, "OVERLAYBOX past the end", bc(v, "overlayb", 3, 8), "abcdef|ghiabl|mnoghr ab|       gh")
    bc(v, "mark line 1 1")
    check(t, "OVERLAYBOX (LINE)", bc(v, "overlaybox", 2, 4), "abcdef|abcdef|mnoghr ab|       gh")
    bc(v, "mark stream 1 1 1 2")
    check(t, "OVERLAYBOX (STREAM)", bc(v, "overlaybox", 2, 4), "ERROR OVERLAYBOX needs a BOX or LINE block")
}

// Blocks, the clipboard, TAG and SET HIGHLIGHT.
func TestBlocks(t *testing.T) {
    ut(t)
    internalClip(t)
    const fid = " /nonexistent/target_test"
    v := aview(t, []string{"one", "two", "three", "four", "five"})
    resetBlock()
    check(t, "no block", q(v, "block"), "BLOCK NONE")
    // MARK at the current line (no cursor position)
    v.aidpos = nil
    v.cur = 2
    cmdMark(v, "line")
    v.cur = 4
    cmdMark(v, "line")
    check(t, "MARK LINE twice", q(v, "block"), "BLOCK LINE 2 * 4 *"+fid)
    insertLines(v, 0, []string{"zero"}, nil)
    check(t, "the block moves with its lines", q(v, "block"), "BLOCK LINE 3 * 5 *"+fid)
    cmdClipboard(v, "copy")
    check(t, "CLIPBOARD COPY (LINE)", fmt.Sprint(clipboard.kind, " ", len(clipboard.lines), " ", clipboard.lines[0]), "LINE 3 two")
    check(t, "CLIPBOARD COPY unmarks the block", q(v, "block"), "BLOCK NONE")
    v.cur = 3
    cmdMark(v, "line")
    v.cur = 5
    cmdMark(v, "line")
    cmdClipboard(v, "cut")
    check(t, "CLIPBOARD CUT", joined(v)+" "+q(v, "block"), "zero|one|five BLOCK NONE")
    v.aidpos = []int{1, 0}
    cmdClipboard(v, "paste")
    check(t, "CLIPBOARD PASTE (LINE) after the cursor line", joined(v), "zero|two|three|four|one|five")
    cmdUndo(v, "*")
    // STREAM blocks, from the cursor
    v = aview(t, []string{"abcdef", "ghijkl", "mnopqr"})
    v.aidpos = []int{1, 3}
    cmdMark(v, "stream")
    v.aidpos = []int{3, 2}
    cmdMark(v, "stream")
    check(t, "MARK STREAM", q(v, "block"), "BLOCK STREAM 1 3 3 2"+fid)
    cmdClipboard(v, "copy")
    check(t, "STREAM copy", strings.Join(clipboard.lines, "|"), "cdef|ghijkl|mn")
    v.aidpos = []int{1, 3}
    cmdMark(v, "stream")
    v.aidpos = []int{3, 2}
    cmdMark(v, "stream")
    cmdClipboard(v, "cut")
    check(t, "STREAM cut joins what is left", joined(v), "abopqr")
    v.aidpos = []int{1, 3}
    cmdClipboard(v, "paste")
    check(t, "STREAM paste at the cursor", joined(v), "abcdef|ghijkl|mnopqr")
    v.aidpos = []int{2, 7}
    cmdMark(v, "stream")
    v.aidpos = []int{2, 3}
    cmdMark(v, "stream")
    check(t, "ends given in either order", q(v, "block"), "BLOCK STREAM 2 3 2 7"+fid)
    cmdReset(v, "block")
    check(t, "RESET BLOCK", q(v, "block"), "BLOCK NONE")
    _, ok := cmdClipboard(v, "copy")
    check(t, "CLIPBOARD COPY with no block", lastMsg(v, ok), "No marked block in this file")
    // a deleted end takes the block with it
    v.aidpos = []int{1, 0}
    cmdMark(v, "line")
    deleteLines(v, 1, 1)
    check(t, "block gone with its line", q(v, "block"), "BLOCK NONE")
    // BOX blocks: corners in either order; copy pads to a rectangle, cut
    // takes the columns out, paste puts them in at the cursor's column
    v = aview(t, []string{"abcdef", "gh", "mnopqr"})
    v.aidpos = []int{3, 4}
    cmdMark(v, "box")
    v.aidpos = []int{1, 2}
    cmdMark(v, "box")
    check(t, "MARK BOX", q(v, "block"), "BLOCK BOX 1 2 3 4"+fid)
    e := blockRuns(v, 2, 1, 10)
    check(t, "BOX shown on its columns", fmt.Sprintf("%d,%d", e[0].off, e[0].n), "2,3")
    cmdClipboard(v, "copy")
    check(t, "BOX copy", clipboard.kind+" "+strings.Join(clipboard.lines, "|"), "BOX bcd|h  |nop")
    v.aidpos = []int{3, 4}
    cmdMark(v, "box")
    v.aidpos = []int{1, 2}
    cmdMark(v, "box")
    cmdClipboard(v, "cut")
    check(t, "BOX cut", joined(v), "aef|g|mqr")
    v.aidpos = []int{2, 2}
    cmdClipboard(v, "paste")
    check(t, "BOX paste at the cursor column, adding a line", joined(v), "aef|gbcd|mh  qr| nop")
    check(t, "untabAt a tab's filler", untabAt(v, "a\t\xFF\xFFb", 3), "a   b")
    check(t, "untabAt a tab's start", untabAt(v, "a\t\xFF\xFFb", 2), "a\t\xFF\xFFb")
    check(t, "untabAt past the end", untabAt(v, "ab", 5), "ab")
    // the terminal's paste: lines split at CR, LF or CRLF
    v = aview(t, []string{"ab"})
    v.aidpos = []int{1, 2}
    pasteText(v, "X\r\nY\rZ")
    check(t, "terminal paste", joined(v), "aX|Y|Zb")
    // TAG and SET HIGHLIGHT
    v = aview(t, []string{"apple", "banana", "cherry", "apricot"})
    tags := func() string {
        s := ""
        for _, l := range v.fd.lines {
            s += map[bool]string{true: "1", false: "0"}[l.tag]
        }
        return s
    }
    cmdTag(v, "/ap/")
    check(t, "TAG", tags(), "1001")
    cmdTag(v, "less /apr/")
    check(t, "TAG LESS", tags(), "1000")
    cmdTag(v, "more /cher/")
    check(t, "TAG MORE", tags(), "1010")
    setHighlight(v, "tagged")
    v.cur = 0
    check(t, "HIGHLIGHT TAGGED", lineArea(v, 1)+" "+lineArea(v, 2), "HIGHLIGHT FILEAREA")
    v.cur = 1
    check(t, "the current line stays CURLINE", lineArea(v, 1), "CURLINE")
    replaceLine(v, 2, "BANANA")
    setHighlight(v, "altered")
    check(t, "HIGHLIGHT ALTERED", lineArea(v, 2)+" "+lineArea(v, 3), "HIGHLIGHT FILEAREA")
    v.fd.lines[3].sel = 3
    setHighlight(v, "select 2 5")
    check(t, "HIGHLIGHT SELECT 2 5", lineArea(v, 4)+" "+q(v, "highlight"), "HIGHLIGHT HIGHLIGHT SELECT 2 5")
    setHighlight(v, "off")
    check(t, "HIGHLIGHT OFF", lineArea(v, 4)+" "+q(v, "highlight"), "FILEAREA HIGHLIGHT OFF")
    cmdTag(v, "")
    check(t, "TAG alone untags", tags(), "0000")
    // SET KEY name COMMAND
    setKey(v, "c-t command top")
    check(t, "SET KEY COMMAND", keymapOf(v).cmd["C-T"], "top")
    setKey(v, "c-t")
    _, has := keymapOf(v).cmd["C-T"]
    check(t, "SET KEY name clears a command", has, false)
}

// From the style review.
func TestStyle(t *testing.T) {
    ut(t)
    internalClip(t)
    check(t, "abbrev", abbrev("REV", "REVVIDEO", 3), true)
    check(t, "abbrev too short", abbrev("RE", "REVVIDEO", 3), false)
    check(t, "abbrev: empty word", abbrev("", "DISPLAY", 1), false)
    check(t, "abbrev: any case", abbrev("Disp", "DISPLAY", 1), true)
    check(t, "pathElements", strings.Join(pathElements("a::b:"), ","), "a,b")
    v := aview(t, []string{"x"})
    _, ok := cmdClipboard(v, "c")
    check(t, "CLIPBOARD C is ambiguous", lastMsg(v, ok), "Invalid operand: c")
    clipboard = nil
    _, ok = cmdClipboard(v, "p")
    check(t, "CLIPBOARD P is PASTE", lastMsg(v, ok), "The clipboard is empty")
}

// The shared helpers from the refactoring audit.
func TestSharedHelpers(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c", "d"})
    opt := func(s string) string {
        t, ok := tgtOptional(v, scan(s))
        if !ok {
            return msgOf(v)
        }
        return itoa(t.n)
    }
    check(t, "tgtOptional: default 1", opt(""), "1")
    check(t, "tgtOptional: a target", opt(" :3 "), "3")
    check(t, "tgtOptional: something after it", opt(":3 x"), "Invalid operand: x")
    a, b, _ := tgtTwo(v, scan(":1 :3"))
    check(t, "tgtTwo", fmt.Sprintf("%d,%d", a.n, b.n), "1,3")
    _, _, ok := tgtTwo(v, scan(":1"))
    check(t, "tgtTwo: one missing", lastMsg(v, ok), "Missing operand(s)")
    rg, _ := rangeOf(v, &Target{kind: "ABS", n: 3, dir: 1})
    check(t, "rangeOf", fmt.Sprintf("%d-%d", rg.first, rg.last), "1-2")
    _, ok = rangeOf(v, &Target{kind: "NAME", dir: 1, name: "NOPE"})
    check(t, "rangeOf: not found", lastMsg(v, ok), "Target not found")
    v.fd.lines[1].sel = 5
    setDisplay(v, "0 0")
    rg, _ = rangeOf(v, &Target{kind: "ABS", n: 4, dir: 1})
    check(t, "scopeLines skips lines not displayed", fmt.Sprint(scopeLines(v, rg)), "[1 3]")
    setOnoff(v, "on", &v.number, 0)
    _, ok = setOnoff(v, "maybe", &v.number, 0)
    check(t, "setOnoff", fmt.Sprint(v.number, " ", lastMsg(v, ok)), "true Invalid operand: maybe")
    setOnoff(v, "off long", &v.msgmode, 1)
    check(t, "setOnoff extra word", v.msgmode, false)
    check(t, "lower", lower("ABC def"), "abc def")
    v.verifyL, v.hshift = 3, 2
    check(t, "dataCursor", dataCursor(v, 4, 10).off, 6)
    v.msgs = nil
    badOperand(v, "zz")
    missingOperand(v)
    check(t, "badOperand and missingOperand fail with messages", strings.Join(v.msgs, "|"), "Invalid operand: zz|Missing operand(s)")
}

func TestJSON(t *testing.T) {
    ut(t)
    x, ok := jsonDecode("{\"a\": [1, -2.5, true, false, null], \"b\": {\"c\": \"x\\u00e9\\ud83d\\ude00\\n\\\"\"}}")
    check(t, "json: decoded", ok, true)
    m, _ := x.(map[string]interface{})
    check(t, "json: object", m != nil, true)
    a, _ := m["a"].([]interface{})
    check(t, "json: array", fmt.Sprint(a[0], " ", a[1]), "1 -2.5")
    check(t, "json: true false null", fmt.Sprint(a[2], a[3], a[4]), "true false <nil>")
    c, _ := jsonGet(x, "b.c")
    check(t, "json: \\u escapes to UTF-8 (a surrogate pair too)", c, "x\xc3\xa9\xf0\x9f\x98\x80\n\"")
    y, _ := jsonDecode("// c\n{\"a\": [1, 2,], /* x */ \"b\": 3,}")
    b, _ := jsonGet(y, "b")
    check(t, "json: comments and trailing commas", fmt.Sprint(b), "3")
    _, ok = jsonDecode("{\"a\" 1}")
    check(t, "json: not JSON", ok, false)
    check(t, "json: encode", jsonEncode([]interface{}{1, "a\"b\\\t\x01", nil, true}), "[1,\"a\\\"b\\\\\\t\\u0001\",null,true]")
    z, _ := jsonDecode(jsonEncode(x))
    c2, _ := jsonGet(z, "b.c")
    check(t, "json: round trip", c2, c)
    _, ok = jsonGet(x, "b.d")
    check(t, "json: get missing", ok, false)
    n, _ := jsonDecode("{\"p.q.r\": 1, \"p.s\": 2, \"t\": 3}")
    n = jsonNest(n)
    r, _ := jsonGet(n, "p.q.r")
    s, _ := jsonGet(n, "p.s")
    tt, _ := jsonGet(n, "t")
    check(t, "json: nest dotted keys", fmt.Sprint(r, s, tt), "1 2 3")
}
