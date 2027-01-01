package commands_test

// Unit tests of blocks (MARK and the commands on them), the clipboard,
// TAG and SET HIGHLIGHT, some shared helpers, and JSON -- ported from the
// Icon version's unit tests.

import (
    "fmt"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// The commands on the block: MARK with its ends given, FILLBOX, case,
// SHIFT, DELETE, COPY, MOVE and OVERLAYBOX.
func TestBlockCommands(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    const fid = " /nonexistent/target_test"
    v := testkit.Aview(t, []string{"abcdef", "ghijkl", "mnopqr", "stuvwx"})
    testkit.Bc(v, "mark box 2 2 3 4")
    testkit.Check(t, "MARK Box with the corners", testkit.Q(v, "block"), "BLOCK BOX 2 2 3 4"+fid)
    testkit.Bc(v, "mark line 3 1")
    testkit.Check(t, "MARK Line with the ends", testkit.Q(v, "block"), "BLOCK LINE 1 * 3 *"+fid)
    testkit.Check(t, "MARK Line with a bad end", testkit.Bc(v, "mark line 1 9"), "ERROR There is no line 9")
    testkit.Check(t, "MARK Box needs four", testkit.Bc(v, "mark box 1 2 3"), "ERROR Invalid operand: 1 2 3")
    testkit.Bc(v, "mark box 2 2 3 4")
    testkit.Check(t, "FILLBOX", testkit.Bc(v, "fillbox *"), "abcdef|g***kl|m***qr|stuvwx")
    testkit.Check(t, "FILLBOX two characters", testkit.Bc(v, "fillbox ab"), "ERROR Invalid operand: ab")
    commands.CmdUndo(v, "")
    testkit.Check(t, "UPPERCASE BLOCK (BOX)", testkit.Bc(v, "upper block"), "abcdef|gHIJkl|mNOPqr|stuvwx")
    testkit.Check(t, "SHIFT RIGHT 1 BLOCK (BOX: in its columns)", testkit.Bc(v, "shift right 1 block"), "abcdef|g HIkl|m NOqr|stuvwx")
    testkit.Check(t, "SHIFT LEFT 2 BLOCK", testkit.Bc(v, "shift left 2 block"), "abcdef|gI  kl|mO  qr|stuvwx")
    commands.CmdUndo(v, "3")
    testkit.Bc(v, "mark stream 1 5 2 2")
    testkit.Bc(v, "upper block")
    testkit.Check(t, "LOWERCASE BLOCK bad operand", testkit.Bc(v, "lowercas block x"), "ERROR Invalid operand: x")
    testkit.Check(t, "UPPERCASE BLOCK (STREAM)", testkit.Joined(v), "abcdEF|GHijkl|mnopqr|stuvwx")
    commands.CmdUndo(v, "")
    testkit.Bc(v, "mark line 2 3")
    testkit.Check(t, "SHIFT RIGHT 2 BLOCK (LINE)", testkit.Bc(v, "shift r 2 block"), "abcdef|  ghijkl|  mnopqr|stuvwx")
    commands.CmdUndo(v, "")
    testkit.Check(t, "DELETE BLOCK (LINE)", testkit.Bc(v, "delete block")+" "+testkit.Q(v, "block"), "abcdef|stuvwx BLOCK NONE")
    testkit.Check(t, "DELETE BLOCK with none", testkit.Bc(v, "del block"), "ERROR No marked block in this file")
    commands.CmdUndo(v, "")
    // COPY BLOCK: at the cursor; the copy becomes the block
    testkit.Bc(v, "mark line 1 2")
    testkit.Check(t, "COPY BLOCK (LINE) after the cursor's line", testkit.Bc(v, "copy block", 4, 3)+" "+testkit.Q(v, "block"),
        "abcdef|ghijkl|mnopqr|stuvwx|abcdef|ghijkl BLOCK LINE 5 * 6 *"+fid)
    testkit.Check(t, "COPY BLOCK RESET", testkit.Bc(v, "copy block reset", 0, 0)+" "+testkit.Q(v, "block"),
        "abcdef|ghijkl|abcdef|ghijkl|mnopqr|stuvwx|abcdef|ghijkl BLOCK NONE")
    testkit.Check(t, "COPY BLOCK RES is not RESET", testkit.Bc(v, "copy block res"), "ERROR Invalid operand: res")
    // MOVE BLOCK
    v = testkit.Aview(t, []string{"one", "two", "three", "four", "five"})
    testkit.Bc(v, "mark line 1 2")
    testkit.Check(t, "MOVE BLOCK into itself", testkit.Bc(v, "move block", 1, 1), "ERROR The cursor is in the block")
    testkit.Check(t, "MOVE BLOCK (LINE) down", testkit.Bc(v, "move block", 4, 1)+" "+testkit.Q(v, "block"),
        "three|four|one|two|five BLOCK LINE 3 * 4 *"+fid)
    testkit.Check(t, "MOVE BLOCK (LINE) to the top", testkit.Bc(v, "move block", 0, 0), "one|two|three|four|five")
    v = testkit.Aview(t, []string{"abcdefgh", "ijklmnop", "qrstuvwx"})
    testkit.Bc(v, "mark box 1 2 2 3")
    testkit.Check(t, "MOVE BLOCK (BOX) right on its own lines", testkit.Bc(v, "move block", 1, 7)+" "+testkit.Q(v, "block"),
        "adefbcgh|ilmnjkop|qrstuvwx BLOCK BOX 1 5 2 6"+fid)
    testkit.Check(t, "MOVE BLOCK (BOX) inside", testkit.Bc(v, "move block", 2, 6), "ERROR The cursor is in the block")
    v = testkit.Aview(t, []string{"abcdef", "ghijkl"})
    testkit.Bc(v, "mark stream 1 3 1 4")
    testkit.Check(t, "MOVE BLOCK (STREAM) along its line", testkit.Bc(v, "move block", 1, 6), "abecdf|ghijkl")
    // OVERLAYBOX
    v = testkit.Aview(t, []string{"abcdef", "ghijkl", "mnopqr"})
    testkit.Bc(v, "mark box 1 1 2 2")
    testkit.Check(t, "OVERLAYBOX (BOX) at the cursor", testkit.Bc(v, "overlaybox", 2, 4)+" "+testkit.Q(v, "block"),
        "abcdef|ghiabl|mnoghr BLOCK BOX 1 1 2 2"+fid)
    testkit.Check(t, "OVERLAYBOX past the end", testkit.Bc(v, "overlayb", 3, 8), "abcdef|ghiabl|mnoghr ab|       gh")
    testkit.Bc(v, "mark line 1 1")
    testkit.Check(t, "OVERLAYBOX (LINE)", testkit.Bc(v, "overlaybox", 2, 4), "abcdef|abcdef|mnoghr ab|       gh")
    testkit.Bc(v, "mark stream 1 1 1 2")
    testkit.Check(t, "OVERLAYBOX (STREAM)", testkit.Bc(v, "overlaybox", 2, 4), "ERROR OVERLAYBOX needs a BOX or LINE block")
}

// Blocks, the clipboard, TAG and SET HIGHLIGHT.
func TestBlocks(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    const fid = " /nonexistent/target_test"
    v := testkit.Aview(t, []string{"one", "two", "three", "four", "five"})
    commands.ResetBlock()
    testkit.Check(t, "no block", testkit.Q(v, "block"), "BLOCK NONE")
    // MARK at the current line (no cursor position)
    v.Aidpos = nil
    v.Cur = 2
    commands.CmdMark(v, "line")
    v.Cur = 4
    commands.CmdMark(v, "line")
    testkit.Check(t, "MARK LINE twice", testkit.Q(v, "block"), "BLOCK LINE 2 * 4 *"+fid)
    editor.InsertLines(v, 0, []string{"zero"}, nil)
    testkit.Check(t, "the block moves with its lines", testkit.Q(v, "block"), "BLOCK LINE 3 * 5 *"+fid)
    commands.CmdClipboard(v, "copy")
    testkit.Check(t, "CLIPBOARD COPY (LINE)", fmt.Sprint(commands.Clipboard.Kind, " ", len(commands.Clipboard.Lines), " ", commands.Clipboard.Lines[0]), "LINE 3 two")
    testkit.Check(t, "CLIPBOARD COPY unmarks the block", testkit.Q(v, "block"), "BLOCK NONE")
    v.Cur = 3
    commands.CmdMark(v, "line")
    v.Cur = 5
    commands.CmdMark(v, "line")
    commands.CmdClipboard(v, "cut")
    testkit.Check(t, "CLIPBOARD CUT", testkit.Joined(v)+" "+testkit.Q(v, "block"), "zero|one|five BLOCK NONE")
    v.Aidpos = []int{1, 0}
    commands.CmdClipboard(v, "paste")
    testkit.Check(t, "CLIPBOARD PASTE (LINE) after the cursor line", testkit.Joined(v), "zero|two|three|four|one|five")
    commands.CmdUndo(v, "*")
    // STREAM blocks, from the cursor
    v = testkit.Aview(t, []string{"abcdef", "ghijkl", "mnopqr"})
    v.Aidpos = []int{1, 3}
    commands.CmdMark(v, "stream")
    v.Aidpos = []int{3, 2}
    commands.CmdMark(v, "stream")
    testkit.Check(t, "MARK STREAM", testkit.Q(v, "block"), "BLOCK STREAM 1 3 3 2"+fid)
    commands.CmdClipboard(v, "copy")
    testkit.Check(t, "STREAM copy", strings.Join(commands.Clipboard.Lines, "|"), "cdef|ghijkl|mn")
    v.Aidpos = []int{1, 3}
    commands.CmdMark(v, "stream")
    v.Aidpos = []int{3, 2}
    commands.CmdMark(v, "stream")
    commands.CmdClipboard(v, "cut")
    testkit.Check(t, "STREAM cut joins what is left", testkit.Joined(v), "abopqr")
    v.Aidpos = []int{1, 3}
    commands.CmdClipboard(v, "paste")
    testkit.Check(t, "STREAM paste at the cursor", testkit.Joined(v), "abcdef|ghijkl|mnopqr")
    v.Aidpos = []int{2, 7}
    commands.CmdMark(v, "stream")
    v.Aidpos = []int{2, 3}
    commands.CmdMark(v, "stream")
    testkit.Check(t, "ends given in either order", testkit.Q(v, "block"), "BLOCK STREAM 2 3 2 7"+fid)
    commands.CmdReset(v, "block")
    testkit.Check(t, "RESET BLOCK", testkit.Q(v, "block"), "BLOCK NONE")
    _, ok := commands.CmdClipboard(v, "copy")
    testkit.Check(t, "CLIPBOARD COPY with no block", testkit.LastMsg(v, ok), "No marked block in this file")
    // a deleted end takes the block with it
    v.Aidpos = []int{1, 0}
    commands.CmdMark(v, "line")
    editor.DeleteLines(v, 1, 1)
    testkit.Check(t, "block gone with its line", testkit.Q(v, "block"), "BLOCK NONE")
    // BOX blocks: corners in either order; copy pads to a rectangle, cut
    // takes the columns out, paste puts them in at the cursor's column
    v = testkit.Aview(t, []string{"abcdef", "gh", "mnopqr"})
    v.Aidpos = []int{3, 4}
    commands.CmdMark(v, "box")
    v.Aidpos = []int{1, 2}
    commands.CmdMark(v, "box")
    testkit.Check(t, "MARK BOX", testkit.Q(v, "block"), "BLOCK BOX 1 2 3 4"+fid)
    e := commands.BlockRuns(v, 2, 1, 10)
    testkit.Check(t, "BOX shown on its columns", fmt.Sprintf("%d,%d", e[0].Off, e[0].N), "2,3")
    commands.CmdClipboard(v, "copy")
    testkit.Check(t, "BOX copy", commands.Clipboard.Kind+" "+strings.Join(commands.Clipboard.Lines, "|"), "BOX bcd|h  |nop")
    v.Aidpos = []int{3, 4}
    commands.CmdMark(v, "box")
    v.Aidpos = []int{1, 2}
    commands.CmdMark(v, "box")
    commands.CmdClipboard(v, "cut")
    testkit.Check(t, "BOX cut", testkit.Joined(v), "aef|g|mqr")
    v.Aidpos = []int{2, 2}
    commands.CmdClipboard(v, "paste")
    testkit.Check(t, "BOX paste at the cursor column, adding a line", testkit.Joined(v), "aef|gbcd|mh  qr| nop")
    testkit.Check(t, "untabAt a tab's filler", editor.UntabAt(v, "a\t\xFF\xFFb", 3), "a   b")
    testkit.Check(t, "untabAt a tab's start", editor.UntabAt(v, "a\t\xFF\xFFb", 2), "a\t\xFF\xFFb")
    testkit.Check(t, "untabAt past the end", editor.UntabAt(v, "ab", 5), "ab")
    // the terminal's paste: lines split at CR, LF or CRLF
    v = testkit.Aview(t, []string{"ab"})
    v.Aidpos = []int{1, 2}
    commands.PasteText(v, "X\r\nY\rZ")
    testkit.Check(t, "terminal paste", testkit.Joined(v), "aX|Y|Zb")
    // TAG and SET HIGHLIGHT
    v = testkit.Aview(t, []string{"apple", "banana", "cherry", "apricot"})
    tags := func() string {
        s := ""
        for _, l := range v.Fd.Lines {
            s += map[bool]string{true: "1", false: "0"}[l.Tag]
        }
        return s
    }
    commands.CmdTag(v, "/ap/")
    testkit.Check(t, "TAG", tags(), "1001")
    commands.CmdTag(v, "less /apr/")
    testkit.Check(t, "TAG LESS", tags(), "1000")
    commands.CmdTag(v, "more /cher/")
    testkit.Check(t, "TAG MORE", tags(), "1010")
    commands.SetHighlight(v, "tagged")
    v.Cur = 0
    testkit.Check(t, "HIGHLIGHT TAGGED", editor.LineArea(v, 1)+" "+editor.LineArea(v, 2), "HIGHLIGHT FILEAREA")
    v.Cur = 1
    testkit.Check(t, "the current line stays CURLINE", editor.LineArea(v, 1), "CURLINE")
    editor.ReplaceLine(v, 2, "BANANA")
    commands.SetHighlight(v, "altered")
    testkit.Check(t, "HIGHLIGHT ALTERED", editor.LineArea(v, 2)+" "+editor.LineArea(v, 3), "HIGHLIGHT FILEAREA")
    v.Fd.Lines[3].Sel = 3
    commands.SetHighlight(v, "select 2 5")
    testkit.Check(t, "HIGHLIGHT SELECT 2 5", editor.LineArea(v, 4)+" "+testkit.Q(v, "highlight"), "HIGHLIGHT HIGHLIGHT SELECT 2 5")
    commands.SetHighlight(v, "off")
    testkit.Check(t, "HIGHLIGHT OFF", editor.LineArea(v, 4)+" "+testkit.Q(v, "highlight"), "FILEAREA HIGHLIGHT OFF")
    commands.CmdTag(v, "")
    testkit.Check(t, "TAG alone untags", tags(), "0000")
    // SET KEY name COMMAND
    commands.SetKey(v, "c-t command top")
    testkit.Check(t, "SET KEY COMMAND", screen.KeymapOf(v).Cmd["C-T"], "top")
    commands.SetKey(v, "c-t")
    _, has := screen.KeymapOf(v).Cmd["C-T"]
    testkit.Check(t, "SET KEY name clears a command", has, false)
}

// From the style review.
func TestStyle(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    testkit.Check(t, "abbrev", utils.Abbrev("REV", "REVVIDEO", 3), true)
    testkit.Check(t, "abbrev too short", utils.Abbrev("RE", "REVVIDEO", 3), false)
    testkit.Check(t, "abbrev: empty word", utils.Abbrev("", "DISPLAY", 1), false)
    testkit.Check(t, "abbrev: any case", utils.Abbrev("Disp", "DISPLAY", 1), true)
    testkit.Check(t, "pathElements", strings.Join(config.PathElements("a::b:"), ","), "a,b")
    v := testkit.Aview(t, []string{"x"})
    _, ok := commands.CmdClipboard(v, "c")
    testkit.Check(t, "CLIPBOARD C is ambiguous", testkit.LastMsg(v, ok), "Invalid operand: c")
    commands.Clipboard = nil
    _, ok = commands.CmdClipboard(v, "p")
    testkit.Check(t, "CLIPBOARD P is PASTE", testkit.LastMsg(v, ok), "The clipboard is empty")
}

// The shared helpers from the refactoring audit.
func TestSharedHelpers(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c", "d"})
    opt := func(s string) string {
        t, ok := editor.TgtOptional(v, utils.Scan(s))
        if !ok {
            return testkit.MsgOf(v)
        }
        return utils.Itoa(t.N)
    }
    testkit.Check(t, "tgtOptional: default 1", opt(""), "1")
    testkit.Check(t, "tgtOptional: a target", opt(" :3 "), "3")
    testkit.Check(t, "tgtOptional: something after it", opt(":3 x"), "Invalid operand: x")
    a, b, _ := editor.TgtTwo(v, utils.Scan(":1 :3"))
    testkit.Check(t, "tgtTwo", fmt.Sprintf("%d,%d", a.N, b.N), "1,3")
    _, _, ok := editor.TgtTwo(v, utils.Scan(":1"))
    testkit.Check(t, "tgtTwo: one missing", testkit.LastMsg(v, ok), "Missing operand(s)")
    rg, _ := editor.RangeOf(v, &editor.Target{Kind: "ABS", N: 3, Dir: 1})
    testkit.Check(t, "rangeOf", fmt.Sprintf("%d-%d", rg.First, rg.Last), "1-2")
    _, ok = editor.RangeOf(v, &editor.Target{Kind: "NAME", Dir: 1, Name: "NOPE"})
    testkit.Check(t, "rangeOf: not found", testkit.LastMsg(v, ok), "Target not found")
    v.Fd.Lines[1].Sel = 5
    commands.SetDisplay(v, "0 0")
    rg, _ = editor.RangeOf(v, &editor.Target{Kind: "ABS", N: 4, Dir: 1})
    testkit.Check(t, "scopeLines skips lines not displayed", fmt.Sprint(editor.ScopeLines(v, rg)), "[1 3]")
    editor.SetOnoff(v, "on", &v.Number, 0)
    _, ok = editor.SetOnoff(v, "maybe", &v.Number, 0)
    testkit.Check(t, "setOnoff", fmt.Sprint(v.Number, " ", testkit.LastMsg(v, ok)), "true Invalid operand: maybe")
    editor.SetOnoff(v, "off long", &v.Msgmode, 1)
    testkit.Check(t, "setOnoff extra word", v.Msgmode, false)
    testkit.Check(t, "lower", utils.Lower("ABC def"), "abc def")
    v.VerifyL, v.Hshift = 3, 2
    testkit.Check(t, "dataCursor", editor.DataCursor(v, 4, 10).Off, 6)
    v.Msgs = nil
    editor.BadOperand(v, "zz")
    editor.MissingOperand(v)
    testkit.Check(t, "badOperand and missingOperand fail with messages", strings.Join(v.Msgs, "|"), "Invalid operand: zz|Missing operand(s)")
}

func TestJSON(t *testing.T) {
    testkit.Ut(t)
    x, ok := utils.JsonDecode("{\"a\": [1, -2.5, true, false, null], \"b\": {\"c\": \"x\\u00e9\\ud83d\\ude00\\n\\\"\"}}")
    testkit.Check(t, "json: decoded", ok, true)
    m, _ := x.(map[string]interface{})
    testkit.Check(t, "json: object", m != nil, true)
    a, _ := m["a"].([]interface{})
    testkit.Check(t, "json: array", fmt.Sprint(a[0], " ", a[1]), "1 -2.5")
    testkit.Check(t, "json: true false null", fmt.Sprint(a[2], a[3], a[4]), "true false <nil>")
    c, _ := utils.JsonGet(x, "b.c")
    testkit.Check(t, "json: \\u escapes to UTF-8 (a surrogate pair too)", c, "x\xc3\xa9\xf0\x9f\x98\x80\n\"")
    y, _ := utils.JsonDecode("// c\n{\"a\": [1, 2,], /* x */ \"b\": 3,}")
    b, _ := utils.JsonGet(y, "b")
    testkit.Check(t, "json: comments and trailing commas", fmt.Sprint(b), "3")
    _, ok = utils.JsonDecode("{\"a\" 1}")
    testkit.Check(t, "json: not JSON", ok, false)
    testkit.Check(t, "json: encode", utils.JsonEncode([]interface{}{1, "a\"b\\\t\x01", nil, true}), "[1,\"a\\\"b\\\\\\t\\u0001\",null,true]")
    z, _ := utils.JsonDecode(utils.JsonEncode(x))
    c2, _ := utils.JsonGet(z, "b.c")
    testkit.Check(t, "json: round trip", c2, c)
    _, ok = utils.JsonGet(x, "b.d")
    testkit.Check(t, "json: get missing", ok, false)
    n, _ := utils.JsonDecode("{\"p.q.r\": 1, \"p.s\": 2, \"t\": 3}")
    n = utils.JsonNest(n)
    r, _ := utils.JsonGet(n, "p.q.r")
    s, _ := utils.JsonGet(n, "p.s")
    tt, _ := utils.JsonGet(n, "t")
    testkit.Check(t, "json: nest dotted keys", fmt.Sprint(r, s, tt), "1 2 3")
}
