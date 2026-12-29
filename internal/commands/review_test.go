package commands_test

import (
    "fmt"
    "math"
    "os"
    "strings"
    "syscall"
    "testing"
    "time"
    "unicode/utf8"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/fuzzy"
    "iedit/internal/git"
    "iedit/internal/lsp"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/tables"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// Regular expressions: what is before the column searched from counts
// (^, \b), and characters other than ASCII match as themselves.
func TestRegexContext(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"x"})
    for _, c := range []struct {
        s, re string
        frm   int
        want  string
    }{
        {"foofoo", "^foo", 2, "no"},
        {"foofoo", "^foo", 1, "1+3"},
        {"foofoo", "(^foo)", 2, "no"},
        {"xx bar", "^foo|bar", 2, "4+3"},
        {"barfoobar", "\\bbar", 2, "no"},
        {"bar foo bar", "\\bbar", 2, "9+3"},
        {"foobar", "\\Bbar", 4, "4+3"},
        {"a\t\xffb", "b", 1, "4+1"},
    } {
        r, ok := editor.ReFind(v, c.s, &editor.RxTerm{Src: c.re}, c.frm)
        got := "no"
        if ok {
            got = fmt.Sprint(r.Col, "+", r.N)
        }
        testkit.Check(t, fmt.Sprintf("%q in %q from %d", c.re, c.s, c.frm), got, c.want)
    }
    w := testkit.Aview(t, []string{"x", "y"})
    w.Fd.Lines[1].Text, _ = editor.FromUTF8(w, "café crème")
    testkit.Bc(w, "set regex on")
    w.Cur = 1
    cmd, _ := editor.FromUTF8(w, "locate `[éè]me`")
    testkit.Check(t, "a class of accented letters", testkit.Bc(w, cmd)+fmt.Sprint(" ", w.Cur), testkit.Joined(w)+" 2")
    r, ok := editor.ReFind(w, w.Lt(2), &editor.RxTerm{Src: "\\w+"}, 5)
    // (\w is ASCII letters: "cr", then è)
    testkit.Check(t, "columns stay the file's", fmt.Sprint(r.Col, " ", r.N, " ", ok), "6 2 true")
}

// With VARBLANK OFF, blanks in a string are themselves, ARBCHAR or not.
func TestArbcharBlanks(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"x", "foo$bar", "foo x bar"})
    testkit.Bc(v, "set arbchar on")
    v.Cur = 1
    testkit.Check(t, "blanks kept around the ARBCHAR", testkit.Bc(v, "locate /foo $ bar/")+fmt.Sprint(" ", v.Cur), testkit.Joined(v)+" 3")
    v.Cur = 1
    testkit.Bc(v, "set varblank on")
    testkit.Check(t, "VARBLANK ON still", testkit.Bc(v, "locate /foo  x bar/")+fmt.Sprint(" ", v.Cur), testkit.Joined(v)+" 3")
}

// MOVE takes a line's name and tag with it, through UNDO and REDO too;
// SORT its selection level and tag, and UNDO puts them back.
func TestMoveSortUndoAttrs(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c", "d"})
    testkit.Bc(v, "point .xx")
    v.Ln(1).Tag = true
    testkit.Bc(v, "move 1 :3")
    where := func() string {
        tagged := ""
        for l := 1; l <= v.Nl(); l++ {
            if v.Ln(l).Tag {
                tagged += v.Lt(l)
            }
        }
        return fmt.Sprint(testkit.Joined(v), " .xx=", v.Points["XX"], " tagged=", tagged)
    }
    testkit.Check(t, "moved", where(), "b|c|a|d .xx=3 tagged=a")
    testkit.Bc(v, "undo")
    testkit.Check(t, "undone", where(), "a|b|c|d .xx=1 tagged=a")
    testkit.Bc(v, "redo")
    testkit.Check(t, "redone", where(), "b|c|a|d .xx=3 tagged=a")

    w := testkit.Aview(t, []string{"c", "a", "b"})
    w.Ln(1).Sel, w.Ln(1).Tag = 5, true
    sels := func() string {
        return fmt.Sprintf("%s %d%d%d %v %v", testkit.Joined(w), w.Ln(1).Sel, w.Ln(2).Sel, w.Ln(3).Sel, w.Ln(1).Tag, w.Ln(3).Tag)
    }
    testkit.Bc(w, "sort * a 1 1")
    testkit.Check(t, "sorted", sels(), "a|b|c 005 false true")
    testkit.Bc(w, "undo")
    testkit.Check(t, "sort undone", sels(), "c|a|b 500 true false")
    w.Cur = 1 // (SORT, STAY OFF, left the last line sorted current)
    testkit.Check(t, "a far column is the line's end", testkit.Bc(w, "sort * a 1 999999999"), "a|b|c")
}

// DD, CC and MM may start or end on Top or End of File, as in XEDIT:
// the lines between are the block.  The other block prefix commands
// closed there are refused, not a crash; a count of 0 does nothing.
func TestPrefixBlockAtEOF(t *testing.T) {
    testkit.Ut(t)
    for _, c := range []struct {
        name, want string
        in         []testkit.Pin
    }{
        {"DD 2 to End of File", "a", []testkit.Pin{{L: 2, Text: "dd", Shadow: false}, {L: 4, Text: "dd", Shadow: false}}},
        {"DD Top of File to 2", "c", []testkit.Pin{{L: 0, Text: "dd", Shadow: false}, {L: 2, Text: "dd", Shadow: false}}},
        {"CC 2 to End of File, F 1", "a|b|c|b|c", []testkit.Pin{{L: 2, Text: "cc", Shadow: false}, {L: 4, Text: "cc", Shadow: false}, {L: 1, Text: "f", Shadow: false}}},
        {"CC Top of File to 1, F 3", "a|b|c|a", []testkit.Pin{{L: 0, Text: "cc", Shadow: false}, {L: 1, Text: "cc", Shadow: false}, {L: 3, Text: "f", Shadow: false}}},
        {"MM 2 to End of File, P 1", "b|c|a", []testkit.Pin{{L: 2, Text: "mm", Shadow: false}, {L: 4, Text: "mm", Shadow: false}, {L: 1, Text: "p", Shadow: false}}},
    } {
        v := testkit.Aview(t, []string{"a", "b", "c"})
        testkit.Check(t, c.name, testkit.Pfx(v, c.in...), c.want)
    }
    for _, c := range []struct{ p, want string }{
        {"\"\"", "a|b|c|b|c"}, {"<<", "a||"}, {">>", "a| b| c"},
    } {
        v := testkit.Aview(t, []string{"a", "b", "c"})
        testkit.Check(t, c.p+" 2 to End of File", testkit.Pfx(v, testkit.Pin{L: 2, Text: c.p, Shadow: false}, testkit.Pin{L: 4, Text: c.p, Shadow: false}), c.want)
    }
    v := testkit.Aview(t, []string{"a", "b", "c"})
    testkit.Pfx(v, testkit.Pin{L: 2, Text: "xx", Shadow: false}, testkit.Pin{L: 4, Text: "xx", Shadow: false})
    testkit.Check(t, "XX 2 to End of File: excluded", fmt.Sprint(v.Ln(1).Sel, v.Ln(2).Sel, v.Ln(3).Sel), "0 1 1")
    // alone on Top or End of File: ignored, no message
    for _, p := range []string{"d", "m", "c", "x", "\"", "<", ">"} {
        for _, l := range []int{0, 4} {
            v := testkit.Aview(t, []string{"a", "b", "c"})
            got := testkit.Pfx(v, testkit.Pin{L: l, Text: p, Shadow: false}, testkit.Pin{L: 2, Text: "f", Shadow: false})
            if p != "m" && p != "c" {
                got = testkit.Pfx(v, testkit.Pin{L: l, Text: p, Shadow: false})
            }
            testkit.Check(t, fmt.Sprintf("%s on line %d", p, l), got+" / "+testkit.LastMsg(v, false), "a|b|c / (no message)")
        }
    }
    for _, p := range []string{"a0", "d0", "\"0", "<0"} {
        v := testkit.Aview(t, []string{"a"})
        testkit.Check(t, p, testkit.Pfx(v, testkit.Pin{L: 1, Text: p, Shadow: false})+fmt.Sprint(" alt=", v.Fd.Alt), "a alt=0")
    }
    v = testkit.Aview(t, []string{"a", "b"})
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "\"99999999", Shadow: false})
    testkit.Check(t, "\"n adds no more than A would", v.Nl(), 2+editor.MAX_ADD)
}

// Shifting right past TRUNC: cut with SPILL OFF ("Truncated"), what goes
// past it on a line of its own with SPILL ON or WORD -- by SHIFT, by the
// > prefix and by SHIFT ... BLOCK alike.
func TestShiftSpill(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    for _, c := range []struct{ spill, want string }{
        {"off", "   abc def|x"},
        {"on", "   abc def|gh|x"},
        {"word", "   abc|def gh|x"},
    } {
        run := func(how string, f func(v *editor.View)) {
            v := testkit.Aview(t, []string{"abc def gh", "x"})
            testkit.Bc(v, "set trunc 10")
            testkit.Bc(v, "set spill "+c.spill)
            f(v)
            testkit.Check(t, how+" with SPILL "+c.spill, testkit.Joined(v), c.want)
        }
        run("SHIFT RIGHT", func(v *editor.View) { testkit.Bc(v, "shift right 3 1") })
        run("prefix >", func(v *editor.View) { testkit.Pfx(v, testkit.Pin{L: 1, Text: ">3", Shadow: false}) })
        run("SHIFT BLOCK", func(v *editor.View) {
            testkit.MarkEnds(v, "LINE", 1, 0, 1, 0)
            testkit.MarkEnds(v, "LINE", 1, 0, 1, 0)
            testkit.Bc(v, "shift right 3 block")
        })
    }
    v := testkit.Aview(t, []string{"abc def gh"})
    testkit.Bc(v, "set trunc 10")
    testkit.Bc(v, "shift right 3 1")
    testkit.Check(t, "SPILL OFF says so", testkit.MsgOf(v), "Truncated")
}

// integer takes numbers as Icon writes them, and nothing else.
func TestIntegerStrict(t *testing.T) {
    for _, c := range []struct {
        s    string
        want string
    }{
        {"NaN", "no"}, {"-nan", "no"}, {"Inf", "no"}, {"--5", "no"}, {"+-5", "no"},
        {"1_0", "no"}, {"0x1p3", "no"}, {"1e", "no"}, {".", "no"}, {"1.2.3", "no"},
        {"5", "5"}, {"-5", "-5"}, {"1.5", "1"}, {"-2.9", "-2"}, {".5", "0"}, {"2e3", "2000"},
        {"16r1F", "31"}, {" 7 ", "7"},
        // (too big for 64 bits: as large as can be, not wrapped)
        {"99999999999999999999", fmt.Sprint(min(1<<62, math.MaxInt))},
    } {
        n, ok := utils.Integer(c.s)
        got := "no"
        if ok {
            got = fmt.Sprint(n)
        }
        testkit.Check(t, "integer("+c.s+")", got, c.want)
    }
    _, ok := utils.SubnOK("hello", 1, -1)
    testkit.Check(t, "subnOK with a negative length", ok, false)
}

// CANCEL, like QUIT, ends what was to run after it: CANCEL#UP 1.
func TestCancelStops(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b"})
    v.Cur = 2
    r, ok := editor.RunCommands(v, []string{"cancel", "up 1"})
    testkit.Check(t, "CANCEL is what comes back", fmt.Sprint(r, " ", ok), "CANCEL true")
    testkit.Check(t, "UP was not run", v.Cur, 2)
}

// TYPE: a target with blanks in it, and columns past a line's end.
func TestTypeColumns(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc", "defgh", "a b", "z"})
    testkit.Bc(v, "type 2 2 10")
    testkit.Check(t, "columns past the end", strings.Join(v.Msgs, "|"), "bc|efgh")
    v.Cur = 1
    testkit.Bc(v, "type /a b/")
    testkit.Check(t, "a target with a blank", strings.Join(v.Msgs, "|"), "abc|defgh")
    testkit.Check(t, "too many operands", testkit.Bc(v, "type 1 1 2 3"), "ERROR Invalid operand: 3")
}

func TestTypeAll(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c"})
    testkit.Bc(v, "type *")
    testkit.Check(t, "TYPE *", strings.Join(v.Msgs, "|"), "a|b|c")
    testkit.Bc(v, ":2")
    testkit.Bc(v, "type")
    testkit.Check(t, "TYPE alone", strings.Join(v.Msgs, "|"), "b")
}

// Column targets as XEDIT has them: * (+*) one right of the zone, -* one
// left; nothing after :n; HEX ON strings.  CDELETE * deletes to the end;
// CDELETE -n keeps the pointer on its character.
func TestColumnTargets(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abcdef"})
    v.Colptr = 3
    testkit.Check(t, "CDELETE *", testkit.Bc(v, "cdelete *"), "ab")
    v = testkit.Aview(t, []string{"abcdef"})
    v.Colptr = 5
    testkit.Check(t, "CDELETE -2", testkit.Bc(v, "cdelete -2")+fmt.Sprint(" colptr=", v.Colptr), "abef colptr=3")
    testkit.Check(t, "CLOCATE :5 garbage", testkit.Bc(v, "clocate :5 garbage"), "ERROR Invalid column target: :5 garbage")
    v.Colptr = 4
    testkit.Bc(v, "clocate -*")
    tol, _ := commands.QTol(v, "")
    testkit.Check(t, "CLOCATE -*", fmt.Sprint(v.Colptr, " ", tol.Vals), "0 [ON]")
    testkit.Bc(v, "clocate *")
    testkit.Check(t, "CLOCATE *", v.Colptr, 5)
    v = testkit.Aview(t, []string{"abcabc"})
    testkit.Bc(v, "set hex on")
    v.Colptr = 1
    testkit.Bc(v, "clocate /x'63'/")
    testkit.Check(t, "CLOCATE with HEX ON", v.Colptr, 3)
    testkit.Bc(v, "count /x'62'/ 1")
    testkit.Check(t, "COUNT with HEX ON", testkit.MsgOf(v), "2 occurrence(s) on 1 line(s)")
}

// As XEDIT: on Top or End of File a column target moves the column
// pointer (in the zone; a string is looked for in the lines after); a
// sign may have blanks after it, for line and column targets (L + 2 is
// L +2, CL - 3 is CL -3, CL - * is CL -*), not a string search.
func TestColumnTargetsEdgesAndSigns(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abcdefghij", "second line here", "third", "fourth"})
    ok := func(c string) string {
        v.Msgs = nil
        if _, ok := editor.Command(v, c, false, ""); !ok {
            return "ERROR " + testkit.MsgOf(v)
        }
        return "OK"
    }
    v.Cur, v.Colptr = 0, 1
    testkit.Check(t, "CL :3 on Top of File", ok("clocate :3")+fmt.Sprint(" ", v.Cur, " ", v.Colptr), "OK 0 3")
    testkit.Check(t, "CL /line/ from Top of File", ok("cl /line/")+fmt.Sprint(" ", v.Cur, " ", v.Colptr), "OK 2 8")
    v.Cur = 5
    testkit.Check(t, "CL :4 on End of File", ok("cl :4")+fmt.Sprint(" ", v.Cur, " ", v.Colptr), "OK 5 4")
    testkit.Bc(v, "set zone 2 6")
    testkit.Check(t, "... outside the zone", ok("cl :9"), "ERROR Column 9 is outside the zone")
    testkit.Bc(v, "set zone 1 *")
    v.Cur, v.Colptr = 2, 8
    testkit.Check(t, "CL + 3", ok("cl + 3")+fmt.Sprint(" ", v.Colptr), "OK 11")
    testkit.Check(t, "CL - 2", ok("cl - 2")+fmt.Sprint(" ", v.Colptr), "OK 9")
    testkit.Check(t, "CL - *", ok("cl - *")+fmt.Sprint(" ", v.Colptr), "OK 0")
    testkit.Check(t, "CL + *", ok("cl + *")+fmt.Sprint(" ", v.Colptr), "OK 17")
    testkit.Check(t, "L + 2", testkit.Findt(v, "+ 2", 1), "3 0")
    testkit.Check(t, "L - 1", testkit.Findt(v, "- 1", 3), "2 0")
    testkit.Check(t, "L + *", testkit.Findt(v, "+ *", 1), "5 0")
    // (as XEDIT: up to the truncation column, however long the line --
    // TRUNC *: as far as you like; one past it, or past ZONE's end)
    v.Cur = 3
    testkit.Check(t, "CL :20 past a short line", ok("cl :20")+fmt.Sprint(" ", v.Colptr), "OK 20")
    testkit.Check(t, "CINSERT there pads", ok("cinsert X")+" "+v.Lt(3), "OK third              X")
    testkit.Bc(v, "set trunc 10")
    testkit.Check(t, "TRUNC 10: CL :11", ok("cl :11")+fmt.Sprint(" ", v.Colptr), "OK 11")
    testkit.Check(t, "... CL :12", ok("cl :12"), "ERROR Column 12 is outside the zone")
}

// PUT, PUTD, GET and RECOVER.
func TestPutGetRecover(t *testing.T) {
    testkit.Ut(t)
    t.Chdir(t.TempDir()) // (PUT writes files)
    v := testkit.Aview(t, []string{"a", "b", "c"})
    testkit.Bc(v, "set regex on")
    v.Cur = 1
    testkit.Bc(v, "put `^c`")
    _, err := os.Stat("`^c`")
    testkit.Check(t, "a regular expression is a target, not a file", fmt.Sprint(err != nil, " ", commands.PutBuffer), "true [a b]")
    testkit.Check(t, "GET \"\"", testkit.Bc(v, `get ""`), "ERROR No file name given")
    testkit.Bc(v, "set bfsline crlf")
    testkit.Bc(v, ":1")
    testkit.Bc(v, "put 2 out.txt")
    b, _ := os.ReadFile("out.txt")
    testkit.Check(t, "PUT ends lines as the file's are", fmt.Sprintf("%q", b), `"a\r\nb\r\n"`)
    testkit.Bc(v, "set stay on")
    testkit.Bc(v, ":1")
    testkit.Bc(v, "put 2")
    testkit.Check(t, "PUT with STAY ON", v.Cur, 1)

    // what RECOVER brings back is in the file's order
    w := testkit.Aview(t, []string{"1", "2", "3", "4", "5"})
    w.Ln(2).Sel, w.Ln(4).Sel = 1, 1
    testkit.Bc(w, "set scope display")
    testkit.Bc(w, "set display 0 0")
    testkit.Bc(w, ":1")
    testkit.Bc(w, "delete *")
    testkit.Bc(w, "set display 0 *")
    testkit.Check(t, "scoped DELETE", testkit.Joined(w), "2|4")
    testkit.Bc(w, ":1")
    testkit.Bc(w, "recover *")
    testkit.Check(t, "RECOVER after it", testkit.Joined(w), "1|3|5|2|4")
    x := testkit.Aview(t, []string{"1", "2", "3"})
    testkit.Bc(x, ":1")
    testkit.Bc(x, "putd *")
    testkit.Bc(x, "input z")
    testkit.Bc(x, "recover *")
    testkit.Check(t, "RECOVER after PUTD", testkit.Joined(x), "1|2|3|z")

    // RECOVER inside SET RANGE
    y := testkit.Aview(t, []string{"a", "b", "c", "d"})
    testkit.Bc(y, ":3")
    testkit.Bc(y, "delete 1")
    testkit.Bc(y, "set range :2 :3")
    testkit.Bc(y, ":2")
    testkit.Bc(y, "top")
    testkit.Bc(y, "recover")
    testkit.Check(t, "RECOVER within the range", testkit.Joined(y), "a|c|b|d")
}

// Smaller command faults: REPEAT's abbreviation, a file name with an
// escaped leading blank, TAG's keywords, ALTER, a lower case ARBCHAR,
// EXPAND -*, SOS, DUPLICAT 0 and SHIFT 0, the block of a closed file.
func TestCommandOdds(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    testkit.Check(t, "REP is not REPEAT", fmt.Sprint(commands.IsRepeat("REP"), commands.IsRepeat("REPE")), "false true")
    n, _ := editor.FileidArgStop(utils.Scan(`\ foo.go (NOPROFILE`), utils.Cs(" "))
    testkit.Check(t, "an escaped leading blank", n, " foo.go")

    v := testkit.Aview(t, []string{"a", "b", "ab"})
    testkit.Bc(v, "tag mo /a/")
    testkit.Check(t, "TAG Mo", testkit.MsgOf(v), "2 line(s) tagged")
    testkit.Check(t, "TAG MORE without a target", testkit.Bc(v, "tag more "), "ERROR "+testkit.MsgOf(v))
    testkit.Check(t, "... leaves the tags", v.Ln(1).Tag, true)

    v = testkit.Aview(t, []string{"ABA"})
    testkit.Bc(v, "alter 41 e9 1 *")
    testkit.Check(t, "ALTER to a code above 127 in UTF-8", editor.ToUTF8(v, v.Lt(1)), "éBé")
    v = testkit.Aview(t, []string{"x", "abc", "ABC"})
    testkit.Bc(v, "set case mixed ignore")
    v.Cur = 1
    testkit.Bc(v, "alter a b 2 *")
    testkit.Check(t, "ALTER matches its characters exactly", testkit.Joined(v), "x|bbc|ABC")
    v = testkit.Aview(t, []string{"q", "abc", "q", "ABC"})
    testkit.Bc(v, "set case mixed ignore")
    v.Cur = 1
    testkit.Bc(v, "alter q z /ABC/ *")
    testkit.Check(t, "... and its target as CASE says", testkit.Joined(v), "z|abc|q|ABC")

    v = testkit.Aview(t, []string{"x", "foo bar"})
    testkit.Bc(v, "set arbchar on x")
    testkit.Bc(v, "set case mixed ignore")
    v.Cur = 1
    testkit.Check(t, "a lower case ARBCHAR with CASE IGNORE", testkit.Bc(v, "locate /fxr/")+fmt.Sprint(" ", v.Cur), testkit.Joined(v)+" 2")

    v = testkit.Aview(t, []string{"a\tbbbbbbbbbbbb", "c", "e"})
    testkit.Bc(v, "set tabs 1 9")
    testkit.Bc(v, "set trunc 12")
    testkit.Bc(v, "set spill on")
    v.Cur = 3
    testkit.Bc(v, "expand -*")
    testkit.Check(t, "EXPAND -* leaves the current line", fmt.Sprint(v.Cur), "0")

    v = testkit.Aview(t, []string{"abcdefghijkl"})
    testkit.Bc(v, "set tabs 1 5 9")
    v.VerifyL = 1
    testkit.Bc(v, "sos tabf 3", 1, 2)
    testkit.Check(t, "SOS TABF 3 with 2 stops left", v.Cursor != nil, true)
    v = testkit.Aview(t, []string{"a"})
    v.Mask = "  >"
    testkit.Bc(v, "sos lineadd", 1, 1)
    testkit.Check(t, "SOS LINEADD gives the mask", testkit.Joined(v), "a|  >")

    v = testkit.Aview(t, []string{"a"})
    testkit.Bc(v, "duplicat 0")
    testkit.Bc(v, "shift left 0")
    testkit.Check(t, "DUPLICAT 0 and SHIFT 0 change nothing", fmt.Sprint(testkit.Joined(v), " alt=", v.Fd.Alt), "a alt=0")

    a := testkit.Aview(t, []string{"a", "b"})
    b := editor.LoadFile("other.txt", true)
    old := editor.Ring
    editor.Ring = []*editor.View{a, b}
    t.Cleanup(func() { editor.Ring = old })
    testkit.MarkEnds(a, "LINE", 1, 0, 1, 0)
    commands.RingRemove(a)
    testkit.Check(t, "the block goes with its file", commands.Blk == nil, true)
}

// showSpan scrolls sideways only as far as it must.
func TestShowSpan(t *testing.T) {
    v := &editor.View{VerifyL: 1, DataLen: 40}
    editor.ShowSpan(v, 71, 6)
    testkit.Check(t, "right to show 71-76", v.Hshift, 36)
    editor.ShowSpan(v, 50, 3)
    testkit.Check(t, "already shown", v.Hshift, 36)
    editor.ShowSpan(v, 10, 3)
    testkit.Check(t, "back left", v.Hshift, 9)
    editor.ShowSpan(v, 100, 80)
    testkit.Check(t, "too wide: from its start", v.Hshift, 99)
}

// Completion after a blank (the command line is kept without it), and
// of a name with characters other than ASCII.
func TestCompleteAfterBlankUTF8(t *testing.T) {
    testkit.Ut(t) // (the editor as it starts: not what a test before left)
    t.Chdir(t.TempDir())
    os.WriteFile("crème.txt", nil, 0o644)
    v := &editor.View{Fd: &editor.FData{}, Codec: editor.NewCodec("UTF8")}
    commands.Complete(v, "xedit", 7) // ("xedit " with the cursor after the blank)
    got := editor.ToUTF8(v, v.Cmdtext)
    testkit.Check(t, "after a blank", got, "xedit crème.txt")
    v.Cmdtext = ""
    line, _ := editor.FromUTF8(v, "xedit cr")
    commands.Complete(v, line, len(line)+1)
    testkit.Check(t, "a UTF-8 name, in the file's characters", editor.ToUTF8(v, v.Cmdtext), "xedit crème.txt")
    testkit.Check(t, "the cursor after it", v.Cursor != nil, true)
}

// A field saved twice for bracket coloring (both brackets in it) gets
// its own colors back, not the first bracket's.
func TestBracketRestoreOrder(t *testing.T) {
    f := &editor.Field{}
    orig := f.Runs
    syntax.BhSaved = []syntax.BhSave{{F: f, Runs: orig}, {F: f, Runs: []editor.Run{{Off: 1, N: 1, Attr: "7"}}}}
    old := editor.Scr.Fields
    editor.Scr.Fields = nil
    t.Cleanup(func() { editor.Scr.Fields = old })
    syntax.BracketHook()
    testkit.Check(t, "the field's own colors back", len(f.Runs), 0)
}

// Markdown in the help: *one* *two*, markers that do not pair, and a
// heading found by words inside its markers.
func TestMarkdownInline(t *testing.T) {
    testkit.Check(t, "two in a row", syntax.MdInline("*one* *two* end"), "one two end")
    testkit.Check(t, "markers must pair", syntax.MdInline("*foo_ bar"), "*foo_ bar")
    testkit.Check(t, "_a_ still", syntax.MdInline("an _em_ word"), "an em word")
    sec, ok := syntax.MdSection("# Top\n## The `SET TABS` command\nbody\n## Next\n", []string{"tabs", "command"})
    testkit.Check(t, "a heading with code in it", fmt.Sprint(ok, " ", sec), "true ## The `SET TABS` command\nbody")
}

// The character set: UTF-8 as the standard has it; a character with no
// place left comes in as "?", not as bytes standing for others; a C1
// control is not sent to the terminal.
func TestCodecSafety(t *testing.T) {
    for _, c := range []struct {
        s    string
        want int
    }{
        {"\xC3\xA9", 2}, {"\xE2\x82\xAC", 3}, {"\xF0\x9F\x98\x80", 4}, {"\xF4\x8F\xBF\xBF", 4},
        {"\xE0\x80\x80", 0}, {"\xED\xA0\x80", 0}, {"\xF0\x80\x80\x80", 0}, {"\xF4\x90\x80\x80", 0},
        {"\xC0\x80", 0},
    } {
        testkit.Check(t, fmt.Sprintf("utf8CharLen(%q)", c.s), editor.Utf8CharLen(c.s, 0), c.want)
    }
    v := &editor.View{Fd: &editor.FData{}, Codec: editor.NewCodec("UTF8")}
    for r := 0x100; r < 0x100+127; r++ {
        editor.FromUTF8(v, string(rune(r)))
    }
    first, _ := editor.FromUTF8(v, "Ā")
    got := editor.FromUTF8Or(v, "a中Āb")
    testkit.Check(t, "no place left: ?", got, "a?"+first+"b")
    testkit.Check(t, "decodeOr likewise", editor.DecodeOr(v.Codec, "中"), "?")
    w := &editor.View{Fd: &editor.FData{}, Codec: editor.NewCodec("UTF8")}
    b, _ := editor.FromUTF8(w, "\u009b")
    _, ok := editor.CodecGlyph(w.Codec, b[0])
    testkit.Check(t, "a C1 control is not shown", ok, false)
}

// journalLeft makes view v's journal as an editor that ended without
// saving would leave it.
func journalLeft(v *editor.View) {
    editor.JournalFlush(v)
    if v.Fd.Journal.File != nil {
        v.Fd.Journal.File.Close()
        v.Fd.Journal.File = nil
    }
}

// Journals: a file named NAME.recover keeps its journal when NAME's is
// set aside; a CR in a line comes back; a journal that is not one, or a
// Z -1, does not wipe the file; nothing recovered keeps it; two kept are
// offered one after the other.
func TestJournalRecoverSafety(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    a, b := d+"/a", d+"/a.recover"
    testkit.WriteFile(t, a, "one\n")
    testkit.WriteFile(t, b, "bee\n")
    vb := editor.LoadFile(b, false)
    vb.Cur = 1
    editor.ReplaceLine(vb, 1, "BEE")
    editor.JournalFlush(vb) // (a.recover's journal, live)
    va := editor.LoadFile(a, false)
    editor.ReplaceLine(va, 1, "ONE\r")
    journalLeft(va)
    va2 := editor.LoadFile(a, false) // (a's set aside)
    testkit.Check(t, "a.recover's journal is still its own", editor.JournalHeader(vb.Fd.Journal.Path)["FILE"], editor.Canonical(b))
    editor.Command(va2, "journal recover", false, "")
    testkit.Check(t, "a CR in a line comes back", fmt.Sprintf("%q", va2.Lt(1)), `"ONE\r"`)

    // a journal that is not one, and one with Z -1
    w := editor.LoadFile(d+"/w", false)
    j := w.Fd.Journal
    p, _ := editor.RecoverSlot(j)
    os.WriteFile(p, []byte("not a journal\n"), 0o600)
    editor.JournalOffer(w, j)
    editor.InsertLines(w, 0, []string{"keep"}, nil)
    _, ok := commands.CmdJournal(w, "recover")
    testkit.Check(t, "not a journal", testkit.LastMsg(w, ok), "Not a journal: "+p)
    os.WriteFile(p, []byte("IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nZ -1\n"), 0o600)
    _, ok = commands.CmdJournal(w, "recover")
    testkit.Check(t, "Z -1: nothing, the file kept", fmt.Sprint(testkit.LastMsg(w, ok), " ", testkit.Joined(w)),
        "No changes could be recovered from "+p+"; it is kept (JOURNAL DISCARD forgets it) keep")
    _, err := os.Stat(p)
    testkit.Check(t, "... and so is the journal", err == nil, true)

    // two sessions' kept: one after the other
    p2 := p + ".2"
    os.WriteFile(p, []byte("IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nR 1\nfirst\n"), 0o600)
    os.WriteFile(p2, []byte("IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nR 1\nsecond\n"), 0o600)
    editor.JournalOffer(w, j)
    editor.Command(w, "journal recover", false, "")
    testkit.Check(t, "the first", w.Lt(1), "first")
    editor.Command(w, "journal recover", false, "")
    testkit.Check(t, "then the second", w.Lt(1), "second")
    testkit.Check(t, "then none", j.Recover, "")
}

// A journal write that fails (a disk full) is taken off, and the next
// write is the whole file.
func TestJournalWriteFails(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f", "a\nb\n")
    v := editor.LoadFile(d+"/f", false)
    v.Cur = 1
    editor.ReplaceLine(v, 1, "A")
    editor.JournalFlush(v)
    j := v.Fd.Journal
    good := j.File
    ro, _ := os.Open(j.Path) // (writes to it fail)
    j.File = ro
    editor.ReplaceLine(v, 2, "B")
    editor.JournalFlush(v)
    testkit.Check(t, "a failed write is said", testkit.HasMsg(v.Msgs, "Unable to write the journal"), true)
    testkit.Check(t, "the whole file next", j.Gap, true)
    ro.Close()
    j.File = good
    editor.ReplaceLine(v, 1, "AA")
    editor.JournalFlush(v)
    journalLeft(v)
    w := editor.LoadFile(d+"/f", false)
    editor.Command(w, "journal recover", false, "")
    testkit.Check(t, "all of it recovered", testkit.Joined(w), "AA|B")
}

// Column commands inside a tab: the text goes in at that column (the tab
// made blanks), not at the next tab stop; with TABSIN OFF, byte FF is a
// character and is left alone.
func TestColumnsInTabs(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    mk := func() *editor.View {
        v := testkit.Aview(t, []string{"x"})
        testkit.Bc(v, "set tabsin on 8")
        v.Fd.Lines[0].Text = editor.TabExpand(v, "a\tb")
        v.Cur = 1
        return v
    }
    raw := func(v *editor.View) string { return strings.ReplaceAll(v.Lt(1), "\xFF", "~") }
    v := mk()
    v.Colptr = 4
    testkit.Bc(v, "cinsert XY")
    testkit.Check(t, "CINSERT inside a tab", raw(v), "a  XY     b")
    v = mk()
    v.Colptr = 3
    testkit.Bc(v, "creplace Z")
    testkit.Check(t, "CREPLACE inside a tab", raw(v), "a Z     b")
    v = mk()
    v.Colptr = 4
    testkit.Bc(v, "coverlay QR")
    testkit.Check(t, "COVERLAY inside a tab", raw(v), "a  QR   b")
    v = mk()
    testkit.Bc(v, "cinsert -")
    testkit.Check(t, "outside a tab, the tab stays", strings.ContainsRune(v.Lt(1), '\t'), true)
    w := testkit.Aview(t, []string{"\xFF\xFF"})
    testkit.Check(t, "TABSIN OFF: FF is a character", editor.UntabCover(w, "a\xFFb", 2), "a\xFFb")
}

// FUZZY's matches in a name with characters other than ASCII are marked
// on the characters, not on the bytes.
func TestCharPositions(t *testing.T) {
    _, pos, ok := fuzzy.MatchUTF8("cmx", "crème/x.go", false)
    testkit.Check(t, "after an é", fmt.Sprint(pos, ok), "[1 4 7] true")
    _, pos, ok = fuzzy.MatchUTF8("ac", "abc", false)
    testkit.Check(t, "ASCII as it is", fmt.Sprint(pos, ok), "[1 3] true")
}

// ALT counts what changes the file, and only that.
func TestAltCounting(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    v := testkit.Aview(t, []string{"abc", "x"})
    testkit.Bc(v, "set trunc 3")
    testkit.Bc(v, "set spill on")
    testkit.Bc(v, "change /c/c d/")
    testkit.Check(t, "CHANGE that only spills is a change", fmt.Sprint(testkit.Joined(v), " alt=", v.Fd.Alt), "abc|d|x alt=1")
    w := testkit.Aview(t, []string{"abc", "q", "Xbc"})
    w.Colptr = 2
    testkit.Bc(w, "set stream on")
    testkit.Bc(w, "cdelete /b/")
    testkit.Check(t, "CDELETE over lines, the first as it was", fmt.Sprint(testkit.Joined(w), " alt=", w.Fd.Alt), "abc alt=1")
    y := testkit.Aview(t, []string{"abc", "abc"})
    testkit.Bc(y, "mark box", 1, 1)
    testkit.Bc(y, "mark box", 1, 2)
    y.Fd.Alt = 0
    y.Aidpos = nil
    y.Cur, y.Colptr = 2, 1
    testkit.Bc(y, "overlaybox")
    testkit.Check(t, "OVERLAYBOX that changes nothing", y.Fd.Alt, 0)
}

// The trust file: a directory name with a line end cannot add a line of
// its own; the file is private; HOME with a trailing / is HOME.
func TestTrustFile(t *testing.T) {
    testkit.Ut(t)
    config.TrustSave("/tmp/x\nyes /tmp/evil", "no")
    config.TrustSave("/tmp/ok", "yes")
    tr := config.TrustRead()
    testkit.Check(t, "no line slipped in", fmt.Sprint(tr["/tmp/evil"], "|", tr["/tmp/ok"]), "|yes")
    p, _ := config.TrustFile()
    fi, _ := os.Stat(p)
    testkit.Check(t, "private", fi.Mode().Perm(), os.FileMode(0o600))
    h := t.TempDir()
    os.MkdirAll(h+"/proj/sub", 0o755)
    os.Mkdir(h+"/.iedit", 0o755) // (in HOME itself: not a project)
    t.Setenv("HOME", h+"/")
    _, ok := config.ProjectDir(h + "/proj/sub")
    testkit.Check(t, "HOME/ stops the search at HOME", ok, false)
}

// JSON: \u takes four hexadecimal digits; a surrogate pair is one
// character, a lone surrogate U+FFFD; dotted keys nest the same way every
// time.
func TestJSONStrict(t *testing.T) {
    str := func(s string) string {
        x, ok := utils.JsonDecode(s)
        if !ok {
            return "bad"
        }
        return fmt.Sprintf("%q", x)
    }
    testkit.Check(t, "a pair", str(`"😀"`), `"😀"`)
    testkit.Check(t, "a high surrogate alone", str(`"\ud83dx"`), `"�x"`)
    testkit.Check(t, "a high one, then not a low one", str(`"\ud83dA"`), `"�A"`)
    testkit.Check(t, "a low one alone", str(`"\ude00"`), `"�"`)
    testkit.Check(t, "blanks in \\u", str(`"\u 41 "`), "bad")
    for i := 0; i < 20; i++ {
        x := utils.JsonNest(testkit.Jdec(t, `{"a": {"c": 2}, "a.b": 1}`))
        testkit.Check(t, "nested the same way", utils.JsonEncode(x), `{"a":{"b":1,"c":2}}`)
    }
}

// A language server's headers: the name in any case; a bad length ends
// the reading rather than misreading what follows.  lspRoot of a
// relative path ends.
func TestLspHeaders(t *testing.T) {
    read := func(in string) []string {
        ch := make(chan []byte, 8)
        lsp.Reader(strings.NewReader(in), ch)
        var out []string
        for b := range ch {
            out = append(out, string(b))
        }
        return out
    }
    testkit.Check(t, "content-length in lower case", fmt.Sprint(read("content-length: 2\r\n\r\n{}")), "[{}]")
    testkit.Check(t, "a length that is not a number", fmt.Sprint(read("Content-Length: x\r\n\r\n{}")), "[]")
    done := make(chan string)
    go func() { done <- lsp.Root("foo.go", []string{"no-such-marker"}) }()
    select {
    case r := <-done:
        testkit.Check(t, "lspRoot of a relative path", r, ".")
    case <-time.After(2 * time.Second):
        t.Fatal("lspRoot did not end")
    }
}

// A signature's parameter given as UTF-16 offsets into a label that is
// not all ASCII.
func TestLspSigLabelUTF16(t *testing.T) {
    sig := testkit.Jdec(t, `{"label": "f(é, x)", "parameters": [{"label": [2, 3]}, {"label": [5, 6]}]}`)
    testkit.Check(t, "the second parameter", lsp.SigLabel(sig, 2, "utf-16"), "f(é, >>x<<)")
    testkit.Check(t, "the first", lsp.SigLabel(sig, 1, "utf-16"), "f(>>é<<, x)")
}

// git: a repository with no commits is one; a CRLF file is not changed in
// every line; a warning is not taken as output.
func TestGitRepoKinds(t *testing.T) {
    testkit.Ut(t)
    d, run := testkit.GitSandbox(t)
    testkit.WriteFile(t, d+"/f.txt", "a\r\nb\r\n")
    v := editor.LoadFile(d+"/f.txt", false)
    g := git.Read(v)
    testkit.Check(t, "no commits yet: a repository", fmt.Sprint(g.HasDir, " ", g.Branch, " ", g.State), "true main NOBASE")
    run("add", "f.txt")
    run("commit", "-q", "-m", "one")
    v = editor.LoadFile(d+"/f.txt", false)
    g = git.Read(v)
    git.Diff(v, g)
    testkit.Check(t, "a CRLF file unchanged has no markers", fmt.Sprint(g.State, " ", len(g.Marks)), "OK 0")
}

// A directory is not a program, whatever its mode.
func TestIsExecDir(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    os.Mkdir(d+"/m.iedit", 0o755)
    testkit.Check(t, "a directory", macro.IsExec(d+"/m.iedit"), false)
    testkit.WriteFile(t, d+"/x", "#!/bin/sh\n")
    os.Chmod(d+"/x", 0o755)
    testkit.Check(t, "a program", macro.IsExec(d+"/x"), true)
    // macroFile and runMacro skip executable directories too
    t.Setenv("IEDIT_PATH", d)
    v := testkit.Aview(t, []string{"a"})
    _, has := macro.File("m")
    testkit.Check(t, "macroFile ignores directory", has, false)
    testkit.WriteFile(t, d+"/m.xedit", "/* */\n'MSG from xedit'\n")
    f, has := macro.File("m")
    testkit.Check(t, "macroFile falls through to m.xedit", has && strings.HasSuffix(f, "/m.xedit"), true)
    _, ok := macro.RunMacro(v, d+"/m.iedit", "m", "")
    testkit.Check(t, "runMacro rejects directory", testkit.LastMsg(v, ok), "Macro is not executable: "+d+"/m.iedit")
}

// A clipboard program that does not finish in time is ended with what it
// started (its process group), not alone.
func TestClipRunTimeoutGroup(t *testing.T) {
    old := commands.ClipWait
    commands.ClipWait = 300 * time.Millisecond
    t.Cleanup(func() { commands.ClipWait = old })
    pf := t.TempDir() + "/pid"
    commands.ClipRun([]string{"sh", "-c", "sleep 30 & echo $! > " + pf + "; wait"}, "", false)
    b, _ := os.ReadFile(pf)
    pid, _ := utils.Integer(strings.TrimSpace(string(b)))
    if pid <= 0 {
        t.Fatal("no pid")
    }
    time.Sleep(100 * time.Millisecond)
    alive := syscall.Kill(pid, 0) == nil
    if alive {
        syscall.Kill(pid, syscall.SIGKILL)
    }
    testkit.Check(t, "what it started is gone", alive, false)
}

// Grammars: doubled("'") takes 'it”s' whole; a rule named fold_x is a
// rule, not the fold directive; len(*n) with n -1 fails, not crashes.
func TestSynGrammarOdds(t *testing.T) {
    tables.Init()
    syn := testkit.SynTestLoad(t, `syntax T
state INIT
   doubled("'")                       => STRING
   "n" (span("-0123456789") $ n) ":" len(*n)   => KEYWORD
fold_x ::= "f"
   fold_x                             => NUMBER
`)
    got, _ := testkit.SynTestRuns(syn, "'it''s' x", "INIT")
    testkit.Check(t, "doubled quotes inside", got, "'it''s'=STRING")
    got, _ = testkit.SynTestRuns(syn, "f", "INIT")
    testkit.Check(t, "a rule named fold_x", got, "f=NUMBER")
    got, _ = testkit.SynTestRuns(syn, "n-1:abc", "INIT")
    testkit.Check(t, "len(-1) fails", got, "")
}

// A fail rule that matches at the end of the line (rpos(0)) goes back to
// its branch point, as one in the line does.
func TestSynFailAtEOL(t *testing.T) {
    tables.Init()
    syn := testkit.SynTestLoad(t, `syntax T
state INIT
   &("(")                        => none -> branch P OPEN CLOSED
   span(letters)                 => KEYWORD
state OPEN
   "("                           => PAREN
   span(letters)                 => PARAM
   rpos(0)                       => none -> fail P
state CLOSED
   "("                           => STRING
   span(letters)                 => NUMBER
`)
    runs, _ := testkit.SynTestRuns(syn, "(ab", "INIT")
    testkit.Check(t, "back at the end of the line", runs, "(=STRING ab=NUMBER")
}

// What iedit-synconv now writes for a greedy repeat at the end of a
// pattern loads, and takes all there are.
func TestSynGreedyTail(t *testing.T) {
    tables.Init()
    syn := testkit.SynTestLoad(t, `syntax T
state INIT
   span(digits) arbno("_" span(digits)) ~("_" span(digits))   => NUMBER
`)
    got, _ := testkit.SynTestRuns(syn, "1_000_000 x", "INIT")
    testkit.Check(t, "all of it", got, "1_000_000=NUMBER")
}

// SET and QUERY checks: PF keys 1-24; ON|OFF options; a color with a
// bad word changes nothing; FNAME ..; SYNONYM LINEND2; a profile's ;.
func TestSetChecks(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    _, ok := commands.QPf(v, "99")
    testkit.Check(t, "QUERY PF99", ok, false)
    testkit.Check(t, "SET MACRO bogus", testkit.Bc(v, "set macro bogus"), "ERROR Invalid operand: bogus")
    testkit.Bc(v, "set color filearea red blinkyy")
    testkit.Bc(v, "query color filearea")
    testkit.Check(t, "a bad color changes nothing", strings.Contains(testkit.MsgOf(v), "RED"), false)
    testkit.Check(t, "SET FNAME ..", strings.HasPrefix(testkit.Bc(v, "set fname .."), "ERROR"), true)
    testkit.Bc(v, "set synonym linend2 top")
    testkit.Bc(v, "query synonym linend2")
    testkit.Check(t, "SYNONYM LINEND2", strings.Contains(utils.Upper(testkit.MsgOf(v)), "TOP"), true)
    l, _ := macro.ProfileCommand("SET LINEND ON ;")
    testkit.Check(t, "an unquoted ; kept", l, "SET LINEND ON ;")
    l, _ = macro.ProfileCommand("'top';")
    testkit.Check(t, "a quoted command's ; dropped", l, "top")
}

// SET FILLER and SET NONDISP with no operand are a blank; SET ENTER
// IGNORE is kept (Enter does nothing in the file area: screen test).
func TestSetBlanksAndEnterIgnore(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    testkit.Bc(v, "set filler x")
    testkit.Bc(v, "set filler")
    testkit.Check(t, "FILLER", v.Filler, " ")
    old := editor.NondispChar
    t.Cleanup(func() { editor.NondispChar = old })
    testkit.Bc(v, "set nondisp")
    testkit.Check(t, "NONDISP", editor.NondispChar, " ")
    testkit.Bc(v, "set enter ignore")
    q, _ := commands.QEnter(v, "")
    testkit.Check(t, "QUERY ENTER", strings.Join(q.Vals, " "), "IGNORE ")
}

// Keys: the cursor and editing keys do functions SET KEY can give any
// key; NONE takes a key's away; a key named alone does its own again.
func TestKeyFunctions(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    fn := func(k string) string {
        screen.UseKeys(screen.KeymapOf(v))
        return screen.KeyFunction(k)
    }
    testkit.Check(t, "UP's own", fn("UP"), "CURSORUP")
    testkit.Bc(v, "set key c-b cursorleft")
    testkit.Check(t, "C-B given CURSORLEFT", fn("C-B"), "CURSORLEFT")
    testkit.Bc(v, "set key up none")
    testkit.Check(t, "UP given nothing", fn("UP"), "NONE")
    testkit.Bc(v, "set key up")
    testkit.Check(t, "UP alone: its own again", fn("UP"), "CURSORUP")
    testkit.Check(t, "a bad function", testkit.Bc(v, "set key up flyaway"), "ERROR Invalid operand: flyaway")
}

// A profile's commands are taken in the file's characters: é in one
// is the file's é.  PRESERVE keeps AUTOINDENT and GUTTER.
func TestProfileUTF8AndPreserve(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"x"})
    v.Fd.Lines[0].Text, _ = editor.FromUTF8(v, "café")
    p := t.TempDir() + "/prof"
    testkit.WriteFile(t, p, "change /é/E/ 1\n")
    macro.RunProfileArgs(v, p, "")
    testkit.Check(t, "the profile's é", editor.ToUTF8(v, v.Lt(1)), "cafE")
    testkit.Bc(v, "set autoindent off")
    testkit.Bc(v, "set gutter on right")
    testkit.Bc(v, "preserve")
    testkit.Bc(v, "set autoindent on")
    testkit.Bc(v, "set gutter on left")
    testkit.Bc(v, "restore")
    testkit.Check(t, "PRESERVE keeps them", fmt.Sprint(v.Autoindent, " ", v.Gutter), "false RIGHT")
}

// QUERY values are UTF-8 (as EXTRACT gives them), shown in the file's
// characters: a mask, a synonym, LASTLORC with é in them.
func TestQueryUTF8(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"x"})
    cmd := func(s string) string { c, _ := editor.FromUTF8(v, s); return testkit.Bc(v, c) }
    cmd("set synonym caf 3 change /é/e/")
    r, _ := commands.QueryGet(v, "synonym caf")
    testkit.Check(t, "SYNONYM's value in UTF-8", strings.Join(r.Vals[:3], " "), "CAF 3 change /é/e/")
    v.Msgs = nil
    testkit.Bc(v, "query synonym caf")
    testkit.Check(t, "shown in the file's characters", editor.ToUTF8(v, testkit.MsgOf(v)), "SYNONYM CAF 3 change /é/e/")
    v.Mask, _ = editor.FromUTF8(v, "é>")
    r, _ = commands.QueryGet(v, "mask")
    testkit.Check(t, "MASK in UTF-8", strings.Join(r.Vals, " "), "é>")
}

// SPAN ON BLANK *: a string across lines is found, and searching a long
// file does not take each line with all that follows it.
func TestSpanFast(t *testing.T) {
    testkit.Ut(t)
    lines := testkit.RepeatLines(5000, "some text on a line")
    lines[4000] = "the end of one"
    lines[4001] = "and the start of the next"
    v := testkit.Aview(t, lines)
    testkit.Bc(v, "set span on blank *")
    v.Cur = 1
    t0 := time.Now()
    testkit.Bc(v, "locate /one and the/")
    testkit.Check(t, "found across lines", v.Cur, 4001)
    testkit.Check(t, "quickly", time.Since(t0) < 2*time.Second, true)
}

// ARBCHAR: a string with several of it that does not match a long line
// is found not to match quickly (each place tried once).
func TestArbcharFast(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"x", strings.Repeat("xyzw", 100), "xQyQzQwQv"})
    testkit.Bc(v, "set arbchar on")
    v.Cur = 1
    t0 := time.Now()
    testkit.Bc(v, "locate /x$y$z$w$v/")
    testkit.Check(t, "found where it is", v.Cur, 3)
    testkit.Check(t, "quickly", time.Since(t0) < 2*time.Second, true)
    r, gaps, ok := editor.PatFind("aXbYc", "a$b$c", "$", false)
    testkit.Check(t, "the gaps still", fmt.Sprint(r.Col, r.N, ok, gaps), "1 5 true [[2 3] [4 5]]")
}

// Far past what has been colored (SYNC_MAX lines), a change above a line
// shown changes its colors: they are not kept from before.
func TestSynFarEdit(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, testkit.RepeatLines(60000, "int x = 1;"))
    testkit.Bc(v, "set syntax c")
    v.Fd.SynFrom = 1
    before, _ := syntax.Runs(v, 50000)
    v.Cur = 49995
    editor.ReplaceLine(v, 49995, "/* a comment not ended")
    after, _ := syntax.Runs(v, 50000)
    testkit.Check(t, "colored as the comment it is now in",
        fmt.Sprint(after), "[{1 10 COMMENT}]")
    testkit.Check(t, "not as before", fmt.Sprint(after) != fmt.Sprint(before), true)
}

// A file deep enough that its escaped path is too long for a name still
// gets a journal and an emergency copy; short names are as before.
func TestLongStateNames(t *testing.T) {
    testkit.Ut(t)
    testkit.Check(t, "short as before", editor.PathFileName("/a/b%c"), "%a%b%%c")
    d := t.TempDir()
    p := d
    for i := 0; i < 12; i++ {
        p += "/" + strings.Repeat("d", 30)
    }
    os.MkdirAll(p, 0o755)
    testkit.WriteFile(t, p+"/f.txt", "a\n")
    v := editor.LoadFile(p+"/f.txt", false)
    v.Cur = 1
    editor.ReplaceLine(v, 1, "changed")
    editor.JournalFlush(v)
    _, err := os.Stat(v.Fd.Journal.Path)
    testkit.Check(t, "the journal is written", err == nil, true)
    testkit.Check(t, "its name fits", len(editor.BasePart(v.Fd.Journal.Path)) <= 255, true)
    testkit.Bc(v, "set journal off")
    v.Fd.Alt = 1
    c := editor.EmergencyCopy(v)
    _, err = os.Stat(c)
    testkit.Check(t, "the emergency copy is written", c != "" && err == nil, true)
}

// Renaming a file to a name with an earlier session's journal does not
// offer that journal to this file (its changes are to the other text):
// it is kept, and offered when that file itself is opened.
func TestRenameKeepsOthersJournal(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/b", "bee\n")
    vb := editor.LoadFile(d+"/b", false)
    vb.Cur = 1
    editor.ReplaceLine(vb, 1, "BEE changed")
    journalLeft(vb)
    testkit.WriteFile(t, d+"/a", "a one\na two\n")
    va := editor.LoadFile(d+"/a", false)
    oldJ, _ := editor.JournalPath(d + "/a")
    va.Cur = 1
    editor.ReplaceLine(va, 1, "A edited")
    editor.JournalFlush(va)
    va.Msgs = nil
    editor.Command(va, "set fname b", false, "")
    testkit.Check(t, "not offered", testkit.HasMsg(va.Msgs, "JOURNAL RECOVER"), false)
    _, ok := commands.CmdJournal(va, "recover")
    testkit.Check(t, "nothing to recover here", testkit.LastMsg(va, ok)+" "+testkit.Joined(va), "Nothing to recover A edited|a two")
    _, err := os.Stat(oldJ)
    testkit.Check(t, "old journal removed", err != nil, true)
    testkit.Check(t, "new journal names b", editor.JournalHeader(va.Fd.Journal.Path)["FILE"], editor.Canonical(d+"/b"))
    journalLeft(va) // (as if this editor were gone, not saved)
    w := editor.LoadFile(d+"/b", false)
    testkit.Check(t, "offered when b is opened", testkit.HasMsg(w.Msgs, "JOURNAL RECOVER"), true)
    commands.CmdJournal(w, "recover")
    testkit.Check(t, "first recovers b's own earlier session", testkit.Joined(w), "BEE changed")
    commands.CmdJournal(w, "recover")
    testkit.Check(t, "second recovers renamed file's full text, not mixed", testkit.Joined(w), "A edited|a two")

    // Renamed before any edit, to a file not yet on disk, then edited on
    // line 2: its journal still starts with Z so all lines recover on the
    // empty target.
    va2 := editor.LoadFile(d+"/a", false)
    editor.Command(va2, "set fname c", false, "")
    _, err = os.Stat(va2.Fd.Journal.Path)
    testkit.Check(t, "no journal before an edit", err != nil, true)
    editor.ReplaceLine(va2, 2, "A TWO")
    journalLeft(va2)
    wc := editor.LoadFile(d+"/c", false)
    commands.CmdJournal(wc, "recover")
    testkit.Check(t, "renamed-then-edited recovers whole buffer onto missing target", testkit.Joined(wc), "a one|A TWO")
}

// /etc/iedit (SYSCONFDIR): in the path just before the editor's own,
// after the user's; not if others can write to it; not with
// $IEDIT_CONFIG_PATH; the user's profile comes before its.
func TestSysConfDir(t *testing.T) {
    testkit.Ut(t)
    sys := t.TempDir() + "/etc-iedit"
    os.MkdirAll(sys+"/macros", 0o755)
    old := config.SysConfDirX
    config.SysConfDirX, config.Nosys = sys, false
    t.Cleanup(func() { config.SysConfDirX, config.Nosys = old, true })
    home := t.TempDir()
    t.Setenv("HOME", home)
    t.Setenv("XDG_CONFIG_HOME", home+"/cfg")
    os.MkdirAll(home+"/cfg/iedit", 0o755)
    t.Chdir(t.TempDir())
    config.ConfigTrust = nil
    t.Setenv("IEDIT_CONFIG_PATH", "")
    p := config.ConfigPath()
    testkit.Check(t, "after the user's, before the editor's own",
        fmt.Sprint(p[len(p)-3:]), fmt.Sprint([]string{home + "/cfg/iedit", sys, config.EdDir()}))
    testkit.Check(t, "its macros directory searched", strings.Contains(strings.Join(macro.Dirs(), ":"), sys+"/macros"), true)
    testkit.WriteFile(t, sys+"/profile.iedit", "set stay on\n")
    testkit.Check(t, "its profile", macro.ProfileName(""), sys+"/profile.iedit")
    testkit.WriteFile(t, home+"/cfg/iedit/profile.iedit", "set stay on\n")
    testkit.Check(t, "the user's before it", macro.ProfileName(""), home+"/cfg/iedit/profile.iedit")
    // (IEDIT fileid (NOSYS: the profile is not its)
    os.Remove(home + "/cfg/iedit/profile.iedit")
    testkit.WriteFile(t, sys+"/profile.iedit", "set fname fromsys\n")
    testkit.WriteFile(t, "a.txt", "x\n")
    v := editor.LoadFile("a.txt", false)
    editor.Ring = []*editor.View{v}
    t.Cleanup(func() { editor.Ring, screen.RingSwitch = nil, nil })
    editor.Command(v, "iedit b.txt (nosys", false, "")
    testkit.Check(t, "(NOSYS: not its profile", editor.RingFind("b.txt") != nil, true)
    editor.Command(v, "iedit c.txt", false, "")
    testkit.Check(t, "its profile run otherwise", editor.RingFind("c.txt") == nil && editor.RingFind("fromsys.txt") != nil, true)
    testkit.Check(t, "(NOSYS leaves -nosys as it was", config.Nosys, false)
    os.Chmod(sys, 0o777)
    _, ok := config.SysConfDir()
    testkit.Check(t, "not if others can write to it", ok, false)
    os.Chmod(sys, 0o755)
    config.Nosys = true
    _, ok = config.SysConfDir()
    testkit.Check(t, "not with -nosys", ok, false)
    config.Nosys = false
    t.Setenv("IEDIT_CONFIG_PATH", home+"/x")
    testkit.Check(t, "not with IEDIT_CONFIG_PATH", strings.Contains(strings.Join(config.ConfigPath(), ":"), sys), false)
}

// SET IGIT ON: the branch in the status row, before "I E D I T"; another
// branch checked out is seen; a detached HEAD shows its commit; nothing
// with SET IGIT OFF, or where there is no room beside the cursor's
// position.
func TestGitBranchStatus(t *testing.T) {
    testkit.Ut(t)
    d, run := testkit.GitSandbox(t)
    testkit.WriteFile(t, d+"/f.txt", "a\n")
    run("add", "f.txt")
    run("commit", "-q", "-m", "one")
    v := editor.LoadFile(d+"/f.txt", false)
    stat := func(cols int) string {
        fs, _, _ := screen.Layout(v, 1, 1, 12, cols, "draw")
        for _, f := range fs {
            if f.Id.Kind == "STAT" {
                return f.Text
            }
        }
        return ""
    }
    testkit.Check(t, "SET IGIT OFF: no branch", stat(60), "I E D I T  1 File")
    v.Git = "HEAD"
    testkit.Check(t, "the branch", stat(60), "main  I E D I T  1 File")
    run("checkout", "-q", "-b", "feature")
    testkit.Check(t, "another branch checked out", stat(60), "feature  I E D I T  1 File")
    run("checkout", "-q", "--detach")
    h, _, _ := git.Lines(d, "", false, "rev-parse", "--short", "HEAD")
    testkit.Check(t, "a detached HEAD", stat(60), "("+h[0]+")  I E D I T  1 File")
    testkit.Check(t, "no room beside the cursor's position", stat(40), "I E D I T  1 File")
}

// A file name typed with a non-ASCII character is the file system's
// (UTF-8), whatever the file's character set: SAVE zé.txt was written as
// z\200.txt (the editor's own code for é).  IEDIT finds it again; a name
// from the pick list (already UTF-8) is not converted twice.
func TestTypedFileNames(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    editor.Ring = nil
    t.Cleanup(func() { editor.Ring, screen.RingSwitch = nil, nil })
    for _, c := range []struct{ kind, text string }{{"UTF8", "a"}, {"LATIN1", "caf\xe9"}} {
        testkit.WriteFile(t, d+"/f.txt", c.text+"\n")
        v := editor.LoadFile("f.txt", false)
        if v.Codec.Kind != c.kind {
            t.Fatalf("%s: the file is %s", c.kind, v.Codec.Kind)
        }
        editor.Ring = []*editor.View{v}
        typed := editor.FromUTF8Or(v, "zé.txt")
        _, ok := editor.Command(v, "save "+typed, false, "")
        testkit.Check(t, c.kind+": SAVE zé.txt", fmt.Sprint(ok, " ", utils.FileExists(d+"/zé.txt")), "true true")
        os.WriteFile(d+"/zé.txt", []byte("x\n"), 0o644)
        _, ok = editor.Command(v, "save "+typed, false, "")
        testkit.Check(t, c.kind+": SAVE over it: its name in the message", fmt.Sprint(ok, " ", editor.ToUTF8(v, testkit.MsgOf(v))),
            "false 'zé.txt' already exists; use FFILE or SSAVE")
        editor.Command(v, "xedit "+typed+" (noprof", false, "")
        testkit.Check(t, c.kind+": XEDIT zé.txt finds it", editor.RingFind("zé.txt") != nil, true)
        ents, _ := os.ReadDir(d)
        for _, e := range ents {
            if !utf8.ValidString(e.Name()) {
                t.Errorf("%s: a file name not UTF-8: %q", c.kind, e.Name())
            }
        }
        os.Remove(d + "/zé.txt")
        editor.Ring = nil
    }
    // (the pick list's route: the name already UTF-8)
    testkit.WriteFile(t, d+"/ü.txt", "u\n")
    v := editor.LoadFile("f.txt", false)
    editor.Ring = []*editor.View{v}
    commands.IeditPath(v, commands.FileidQuote("ü.txt")+" (noprof")
    testkit.Check(t, "a picked name: not converted again", editor.RingFind("ü.txt") != nil, true)
}
