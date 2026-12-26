package main

import (
    "fmt"
    "math"
    "os"
    "os/exec"
    "strings"
    "syscall"
    "testing"
    "time"
    "unicode/utf8"
)

// Regular expressions: what is before the column searched from counts
// (^, \b), and characters other than ASCII match as themselves.
func TestRegexContext(t *testing.T) {
    ut(t)
    v := aview(t, []string{"x"})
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
        r, ok := reFind(v, c.s, &RxTerm{src: c.re}, c.frm)
        got := "no"
        if ok {
            got = fmt.Sprint(r.col, "+", r.n)
        }
        check(t, fmt.Sprintf("%q in %q from %d", c.re, c.s, c.frm), got, c.want)
    }
    w := aview(t, []string{"x", "y"})
    w.fd.lines[1].text, _ = fromUTF8(w, "café crème")
    bc(w, "set regex on")
    w.cur = 1
    cmd, _ := fromUTF8(w, "locate `[éè]me`")
    check(t, "a class of accented letters", bc(w, cmd)+fmt.Sprint(" ", w.cur), joined(w)+" 2")
    r, ok := reFind(w, w.lt(2), &RxTerm{src: "\\w+"}, 5)
    // (\w is ASCII letters: "cr", then è)
    check(t, "columns stay the file's", fmt.Sprint(r.col, " ", r.n, " ", ok), "6 2 true")
}

// With VARBLANK OFF, blanks in a string are themselves, ARBCHAR or not.
func TestArbcharBlanks(t *testing.T) {
    ut(t)
    v := aview(t, []string{"x", "foo$bar", "foo x bar"})
    bc(v, "set arbchar on")
    v.cur = 1
    check(t, "blanks kept around the ARBCHAR", bc(v, "locate /foo $ bar/")+fmt.Sprint(" ", v.cur), joined(v)+" 3")
    v.cur = 1
    bc(v, "set varblank on")
    check(t, "VARBLANK ON still", bc(v, "locate /foo  x bar/")+fmt.Sprint(" ", v.cur), joined(v)+" 3")
}

// MOVE takes a line's name and tag with it, through UNDO and REDO too;
// SORT its selection level and tag, and UNDO puts them back.
func TestMoveSortUndoAttrs(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c", "d"})
    bc(v, "point .xx")
    v.ln(1).tag = true
    bc(v, "move 1 :3")
    where := func() string {
        tagged := ""
        for l := 1; l <= v.nl(); l++ {
            if v.ln(l).tag {
                tagged += v.lt(l)
            }
        }
        return fmt.Sprint(joined(v), " .xx=", v.points["XX"], " tagged=", tagged)
    }
    check(t, "moved", where(), "b|c|a|d .xx=3 tagged=a")
    bc(v, "undo")
    check(t, "undone", where(), "a|b|c|d .xx=1 tagged=a")
    bc(v, "redo")
    check(t, "redone", where(), "b|c|a|d .xx=3 tagged=a")

    w := aview(t, []string{"c", "a", "b"})
    w.ln(1).sel, w.ln(1).tag = 5, true
    sels := func() string {
        return fmt.Sprintf("%s %d%d%d %v %v", joined(w), w.ln(1).sel, w.ln(2).sel, w.ln(3).sel, w.ln(1).tag, w.ln(3).tag)
    }
    bc(w, "sort * a 1 1")
    check(t, "sorted", sels(), "a|b|c 005 false true")
    bc(w, "undo")
    check(t, "sort undone", sels(), "c|a|b 500 true false")
    w.cur = 1 // (SORT, STAY OFF, left the last line sorted current)
    check(t, "a far column is the line's end", bc(w, "sort * a 1 999999999"), "a|b|c")
}

// DD, CC and MM may start or end on Top or End of File, as in XEDIT:
// the lines between are the block.  The other block prefix commands
// closed there are refused, not a crash; a count of 0 does nothing.
func TestPrefixBlockAtEOF(t *testing.T) {
    ut(t)
    for _, c := range []struct {
        name, want string
        in         []pin
    }{
        {"DD 2 to End of File", "a", []pin{{2, "dd", false}, {4, "dd", false}}},
        {"DD Top of File to 2", "c", []pin{{0, "dd", false}, {2, "dd", false}}},
        {"CC 2 to End of File, F 1", "a|b|c|b|c", []pin{{2, "cc", false}, {4, "cc", false}, {1, "f", false}}},
        {"CC Top of File to 1, F 3", "a|b|c|a", []pin{{0, "cc", false}, {1, "cc", false}, {3, "f", false}}},
        {"MM 2 to End of File, P 1", "b|c|a", []pin{{2, "mm", false}, {4, "mm", false}, {1, "p", false}}},
    } {
        v := aview(t, []string{"a", "b", "c"})
        check(t, c.name, pfx(v, c.in...), c.want)
    }
    for _, c := range []struct{ p, want string }{
        {"\"\"", "a|b|c|b|c"}, {"<<", "a||"}, {">>", "a| b| c"},
    } {
        v := aview(t, []string{"a", "b", "c"})
        check(t, c.p+" 2 to End of File", pfx(v, pin{2, c.p, false}, pin{4, c.p, false}), c.want)
    }
    v := aview(t, []string{"a", "b", "c"})
    pfx(v, pin{2, "xx", false}, pin{4, "xx", false})
    check(t, "XX 2 to End of File: excluded", fmt.Sprint(v.ln(1).sel, v.ln(2).sel, v.ln(3).sel), "0 1 1")
    // alone on Top or End of File: ignored, no message
    for _, p := range []string{"d", "m", "c", "x", "\"", "<", ">"} {
        for _, l := range []int{0, 4} {
            v := aview(t, []string{"a", "b", "c"})
            got := pfx(v, pin{l, p, false}, pin{2, "f", false})
            if p != "m" && p != "c" {
                got = pfx(v, pin{l, p, false})
            }
            check(t, fmt.Sprintf("%s on line %d", p, l), got+" / "+lastMsg(v, false), "a|b|c / (no message)")
        }
    }
    for _, p := range []string{"a0", "d0", "\"0", "<0"} {
        v := aview(t, []string{"a"})
        check(t, p, pfx(v, pin{1, p, false})+fmt.Sprint(" alt=", v.fd.alt), "a alt=0")
    }
    v = aview(t, []string{"a", "b"})
    pfx(v, pin{1, "\"99999999", false})
    check(t, "\"n adds no more than A would", v.nl(), 2+MAX_ADD)
}

// Shifting right past TRUNC: cut with SPILL OFF ("Truncated"), what goes
// past it on a line of its own with SPILL ON or WORD -- by SHIFT, by the
// > prefix and by SHIFT ... BLOCK alike.
func TestShiftSpill(t *testing.T) {
    ut(t)
    internalClip(t)
    for _, c := range []struct{ spill, want string }{
        {"off", "   abc def|x"},
        {"on", "   abc def|gh|x"},
        {"word", "   abc|def gh|x"},
    } {
        run := func(how string, f func(v *View)) {
            v := aview(t, []string{"abc def gh", "x"})
            bc(v, "set trunc 10")
            bc(v, "set spill "+c.spill)
            f(v)
            check(t, how+" with SPILL "+c.spill, joined(v), c.want)
        }
        run("SHIFT RIGHT", func(v *View) { bc(v, "shift right 3 1") })
        run("prefix >", func(v *View) { pfx(v, pin{1, ">3", false}) })
        run("SHIFT BLOCK", func(v *View) {
            bc(v, "mark line 1 1")
            bc(v, "mark line 1 1")
            bc(v, "shift right 3 block")
        })
    }
    v := aview(t, []string{"abc def gh"})
    bc(v, "set trunc 10")
    bc(v, "shift right 3 1")
    check(t, "SPILL OFF says so", msgOf(v), "Truncated")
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
        n, ok := integer(c.s)
        got := "no"
        if ok {
            got = fmt.Sprint(n)
        }
        check(t, "integer("+c.s+")", got, c.want)
    }
    _, ok := subnOK("hello", 1, -1)
    check(t, "subnOK with a negative length", ok, false)
}

// CANCEL, like QUIT, ends what was to run after it: CANCEL#UP 1.
func TestCancelStops(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b"})
    v.cur = 2
    r, ok := runCommands(v, []string{"cancel", "up 1"})
    check(t, "CANCEL is what comes back", fmt.Sprint(r, " ", ok), "CANCEL true")
    check(t, "UP was not run", v.cur, 2)
}

// TYPE: a target with blanks in it, and columns past a line's end.
func TestTypeColumns(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abc", "defgh", "a b", "z"})
    bc(v, "type 2 2 10")
    check(t, "columns past the end", strings.Join(v.msgs, "|"), "bc|efgh")
    v.cur = 1
    bc(v, "type /a b/")
    check(t, "a target with a blank", strings.Join(v.msgs, "|"), "abc|defgh")
    check(t, "too many operands", bc(v, "type 1 1 2 3"), "ERROR Invalid operand: 3")
}

func TestTypeAll(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c"})
    bc(v, "type *")
    check(t, "TYPE *", strings.Join(v.msgs, "|"), "a|b|c")
    bc(v, ":2")
    bc(v, "type")
    check(t, "TYPE alone", strings.Join(v.msgs, "|"), "b")
}

// Column targets as XEDIT has them: * (+*) one right of the zone, -* one
// left; nothing after :n; HEX ON strings.  CDELETE * deletes to the end;
// CDELETE -n keeps the pointer on its character.
func TestColumnTargets(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abcdef"})
    v.colptr = 3
    check(t, "CDELETE *", bc(v, "cdelete *"), "ab")
    v = aview(t, []string{"abcdef"})
    v.colptr = 5
    check(t, "CDELETE -2", bc(v, "cdelete -2")+fmt.Sprint(" colptr=", v.colptr), "abef colptr=3")
    check(t, "CLOCATE :5 garbage", bc(v, "clocate :5 garbage"), "ERROR Invalid column target: :5 garbage")
    v.colptr = 4
    bc(v, "clocate -*")
    tol, _ := qTol(v, "")
    check(t, "CLOCATE -*", fmt.Sprint(v.colptr, " ", tol.vals), "0 [ON]")
    bc(v, "clocate *")
    check(t, "CLOCATE *", v.colptr, 5)
    v = aview(t, []string{"abcabc"})
    bc(v, "set hex on")
    v.colptr = 1
    bc(v, "clocate /x'63'/")
    check(t, "CLOCATE with HEX ON", v.colptr, 3)
    bc(v, "count /x'62'/ 1")
    check(t, "COUNT with HEX ON", msgOf(v), "2 occurrence(s) on 1 line(s)")
}

// As XEDIT: on Top or End of File a column target moves the column
// pointer (in the zone; a string is looked for in the lines after); a
// sign may have blanks after it, for line and column targets (L + 2 is
// L +2, CL - 3 is CL -3, CL - * is CL -*), not a string search.
func TestColumnTargetsEdgesAndSigns(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abcdefghij", "second line here", "third", "fourth"})
    ok := func(c string) string {
        v.msgs = nil
        if _, ok := command(v, c, false, ""); !ok {
            return "ERROR " + msgOf(v)
        }
        return "OK"
    }
    v.cur, v.colptr = 0, 1
    check(t, "CL :3 on Top of File", ok("clocate :3")+fmt.Sprint(" ", v.cur, " ", v.colptr), "OK 0 3")
    check(t, "CL /line/ from Top of File", ok("cl /line/")+fmt.Sprint(" ", v.cur, " ", v.colptr), "OK 2 8")
    v.cur = 5
    check(t, "CL :4 on End of File", ok("cl :4")+fmt.Sprint(" ", v.cur, " ", v.colptr), "OK 5 4")
    bc(v, "set zone 2 6")
    check(t, "... outside the zone", ok("cl :9"), "ERROR Column 9 is outside the zone")
    bc(v, "set zone 1 *")
    v.cur, v.colptr = 2, 8
    check(t, "CL + 3", ok("cl + 3")+fmt.Sprint(" ", v.colptr), "OK 11")
    check(t, "CL - 2", ok("cl - 2")+fmt.Sprint(" ", v.colptr), "OK 9")
    check(t, "CL - *", ok("cl - *")+fmt.Sprint(" ", v.colptr), "OK 0")
    check(t, "CL + *", ok("cl + *")+fmt.Sprint(" ", v.colptr), "OK 17")
    check(t, "L + 2", findt(v, "+ 2", 1), "3 0")
    check(t, "L - 1", findt(v, "- 1", 3), "2 0")
    check(t, "L + *", findt(v, "+ *", 1), "5 0")
    // (as XEDIT: up to the truncation column, however long the line --
    // TRUNC *: as far as you like; one past it, or past ZONE's end)
    v.cur = 3
    check(t, "CL :20 past a short line", ok("cl :20")+fmt.Sprint(" ", v.colptr), "OK 20")
    check(t, "CINSERT there pads", ok("cinsert X")+" "+v.lt(3), "OK third              X")
    bc(v, "set trunc 10")
    check(t, "TRUNC 10: CL :11", ok("cl :11")+fmt.Sprint(" ", v.colptr), "OK 11")
    check(t, "... CL :12", ok("cl :12"), "ERROR Column 12 is outside the zone")
}

// PUT, PUTD, GET and RECOVER.
func TestPutGetRecover(t *testing.T) {
    ut(t)
    t.Chdir(t.TempDir()) // (PUT writes files)
    v := aview(t, []string{"a", "b", "c"})
    bc(v, "set regex on")
    v.cur = 1
    bc(v, "put `^c`")
    _, err := os.Stat("`^c`")
    check(t, "a regular expression is a target, not a file", fmt.Sprint(err != nil, " ", putBuffer), "true [a b]")
    check(t, "GET \"\"", bc(v, `get ""`), "ERROR No file name given")
    bc(v, "set bfsline crlf")
    bc(v, ":1")
    bc(v, "put 2 out.txt")
    b, _ := os.ReadFile("out.txt")
    check(t, "PUT ends lines as the file's are", fmt.Sprintf("%q", b), `"a\r\nb\r\n"`)
    bc(v, "set stay on")
    bc(v, ":1")
    bc(v, "put 2")
    check(t, "PUT with STAY ON", v.cur, 1)

    // what RECOVER brings back is in the file's order
    w := aview(t, []string{"1", "2", "3", "4", "5"})
    w.ln(2).sel, w.ln(4).sel = 1, 1
    bc(w, "set scope display")
    bc(w, "set display 0 0")
    bc(w, ":1")
    bc(w, "delete *")
    bc(w, "set display 0 *")
    check(t, "scoped DELETE", joined(w), "2|4")
    bc(w, ":1")
    bc(w, "recover *")
    check(t, "RECOVER after it", joined(w), "1|3|5|2|4")
    x := aview(t, []string{"1", "2", "3"})
    bc(x, ":1")
    bc(x, "putd *")
    bc(x, "input z")
    bc(x, "recover *")
    check(t, "RECOVER after PUTD", joined(x), "1|2|3|z")

    // RECOVER inside SET RANGE
    y := aview(t, []string{"a", "b", "c", "d"})
    bc(y, ":3")
    bc(y, "delete 1")
    bc(y, "set range :2 :3")
    bc(y, ":2")
    bc(y, "top")
    bc(y, "recover")
    check(t, "RECOVER within the range", joined(y), "a|c|b|d")
}

// Smaller command faults: REPEAT's abbreviation, a file name with an
// escaped leading blank, TAG's keywords, ALTER, a lower case ARBCHAR,
// EXPAND -*, SOS, DUPLICAT 0 and SHIFT 0, the block of a closed file.
func TestCommandOdds(t *testing.T) {
    ut(t)
    internalClip(t)
    check(t, "REP is not REPEAT", fmt.Sprint(isRepeat("REP"), isRepeat("REPE")), "false true")
    n, _ := fileidArgStop(scan(`\ foo.go (NOPROFILE`), cs(" "))
    check(t, "an escaped leading blank", n, " foo.go")

    v := aview(t, []string{"a", "b", "ab"})
    bc(v, "tag mo /a/")
    check(t, "TAG Mo", msgOf(v), "2 line(s) tagged")
    check(t, "TAG MORE without a target", bc(v, "tag more "), "ERROR "+msgOf(v))
    check(t, "... leaves the tags", v.ln(1).tag, true)

    v = aview(t, []string{"ABA"})
    bc(v, "alter 41 e9 1 *")
    check(t, "ALTER to a code above 127 in UTF-8", toUTF8(v, v.lt(1)), "éBé")
    v = aview(t, []string{"x", "abc", "ABC"})
    bc(v, "set case mixed ignore")
    v.cur = 1
    bc(v, "alter a b 2 *")
    check(t, "ALTER matches its characters exactly", joined(v), "x|bbc|ABC")
    v = aview(t, []string{"q", "abc", "q", "ABC"})
    bc(v, "set case mixed ignore")
    v.cur = 1
    bc(v, "alter q z /ABC/ *")
    check(t, "... and its target as CASE says", joined(v), "z|abc|q|ABC")

    v = aview(t, []string{"x", "foo bar"})
    bc(v, "set arbchar on x")
    bc(v, "set case mixed ignore")
    v.cur = 1
    check(t, "a lower case ARBCHAR with CASE IGNORE", bc(v, "locate /fxr/")+fmt.Sprint(" ", v.cur), joined(v)+" 2")

    v = aview(t, []string{"a\tbbbbbbbbbbbb", "c", "e"})
    bc(v, "set tabs 1 9")
    bc(v, "set trunc 12")
    bc(v, "set spill on")
    v.cur = 3
    bc(v, "expand -*")
    check(t, "EXPAND -* leaves the current line", fmt.Sprint(v.cur), "0")

    v = aview(t, []string{"abcdefghijkl"})
    bc(v, "set tabs 1 5 9")
    v.verifyL = 1
    bc(v, "sos tabf 3", 1, 2)
    check(t, "SOS TABF 3 with 2 stops left", v.cursor != nil, true)
    v = aview(t, []string{"a"})
    v.mask = "  >"
    bc(v, "sos lineadd", 1, 1)
    check(t, "SOS LINEADD gives the mask", joined(v), "a|  >")

    v = aview(t, []string{"a"})
    bc(v, "duplicat 0")
    bc(v, "shift left 0")
    check(t, "DUPLICAT 0 and SHIFT 0 change nothing", fmt.Sprint(joined(v), " alt=", v.fd.alt), "a alt=0")

    a := aview(t, []string{"a", "b"})
    b := loadFile("other.txt", true)
    old := ring
    ring = []*View{a, b}
    t.Cleanup(func() { ring = old })
    bc(a, "mark line 1 1")
    ringRemove(a)
    check(t, "the block goes with its file", blk == nil, true)
}

// showSpan scrolls sideways only as far as it must.
func TestShowSpan(t *testing.T) {
    v := &View{verifyL: 1, dataLen: 40}
    showSpan(v, 71, 6)
    check(t, "right to show 71-76", v.hshift, 36)
    showSpan(v, 50, 3)
    check(t, "already shown", v.hshift, 36)
    showSpan(v, 10, 3)
    check(t, "back left", v.hshift, 9)
    showSpan(v, 100, 80)
    check(t, "too wide: from its start", v.hshift, 99)
}

// Completion after a blank (the command line is kept without it), and
// of a name with characters other than ASCII.
func TestCompleteAfterBlankUTF8(t *testing.T) {
    ut(t) // (the editor as it starts: not what a test before left)
    t.Chdir(t.TempDir())
    os.WriteFile("crème.txt", nil, 0o644)
    v := &View{fd: &FData{}, codec: newCodec("UTF8")}
    complete(v, "xedit", 7) // ("xedit " with the cursor after the blank)
    got := toUTF8(v, v.cmdtext)
    check(t, "after a blank", got, "xedit crème.txt")
    v.cmdtext = ""
    line, _ := fromUTF8(v, "xedit cr")
    complete(v, line, len(line)+1)
    check(t, "a UTF-8 name, in the file's characters", toUTF8(v, v.cmdtext), "xedit crème.txt")
    check(t, "the cursor after it", v.cursor != nil, true)
}

// A field saved twice for bracket coloring (both brackets in it) gets
// its own colors back, not the first bracket's.
func TestBracketRestoreOrder(t *testing.T) {
    f := &Field{}
    orig := f.runs
    bhSaved = []bhSave{{f, orig}, {f, []Run{{1, 1, "7"}}}}
    old := scr.fields
    scr.fields = nil
    t.Cleanup(func() { scr.fields = old })
    bracketHook()
    check(t, "the field's own colors back", len(f.runs), 0)
}

// Markdown in the help: *one* *two*, markers that do not pair, and a
// heading found by words inside its markers.
func TestMarkdownInline(t *testing.T) {
    check(t, "two in a row", mdInline("*one* *two* end"), "one two end")
    check(t, "markers must pair", mdInline("*foo_ bar"), "*foo_ bar")
    check(t, "_a_ still", mdInline("an _em_ word"), "an em word")
    sec, ok := mdSection("# Top\n## The `SET TABS` command\nbody\n## Next\n", []string{"tabs", "command"})
    check(t, "a heading with code in it", fmt.Sprint(ok, " ", sec), "true ## The `SET TABS` command\nbody")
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
        check(t, fmt.Sprintf("utf8CharLen(%q)", c.s), utf8CharLen(c.s, 0), c.want)
    }
    v := &View{fd: &FData{}, codec: newCodec("UTF8")}
    for r := 0x100; r < 0x100+127; r++ {
        fromUTF8(v, string(rune(r)))
    }
    first, _ := fromUTF8(v, "Ā")
    got := fromUTF8Or(v, "a中Āb")
    check(t, "no place left: ?", got, "a?"+first+"b")
    check(t, "decodeOr likewise", decodeOr(v.codec, "中"), "?")
    w := &View{fd: &FData{}, codec: newCodec("UTF8")}
    b, _ := fromUTF8(w, "\u009b")
    _, ok := codecGlyph(w.codec, b[0])
    check(t, "a C1 control is not shown", ok, false)
}

// journalLeft makes view v's journal as an editor that ended without
// saving would leave it.
func journalLeft(v *View) {
    journalFlush(v)
    if v.fd.journal.file != nil {
        v.fd.journal.file.Close()
        v.fd.journal.file = nil
    }
}

// Journals: a file named NAME.recover keeps its journal when NAME's is
// set aside; a CR in a line comes back; a journal that is not one, or a
// Z -1, does not wipe the file; nothing recovered keeps it; two kept are
// offered one after the other.
func TestJournalRecoverSafety(t *testing.T) {
    ut(t)
    d := t.TempDir()
    a, b := d+"/a", d+"/a.recover"
    writeFile(t, a, "one\n")
    writeFile(t, b, "bee\n")
    vb := loadFile(b, false)
    vb.cur = 1
    replaceLine(vb, 1, "BEE")
    journalFlush(vb) // (a.recover's journal, live)
    va := loadFile(a, false)
    replaceLine(va, 1, "ONE\r")
    journalLeft(va)
    va2 := loadFile(a, false) // (a's set aside)
    check(t, "a.recover's journal is still its own", journalHeader(vb.fd.journal.path)["FILE"], canonical(b))
    command(va2, "journal recover", false, "")
    check(t, "a CR in a line comes back", fmt.Sprintf("%q", va2.lt(1)), `"ONE\r"`)

    // a journal that is not one, and one with Z -1
    w := loadFile(d+"/w", false)
    j := w.fd.journal
    p, _ := recoverSlot(j)
    os.WriteFile(p, []byte("not a journal\n"), 0o600)
    journalOffer(w, j)
    insertLines(w, 0, []string{"keep"}, nil)
    _, ok := cmdJournal(w, "recover")
    check(t, "not a journal", lastMsg(w, ok), "Not a journal: "+p)
    os.WriteFile(p, []byte("IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nZ -1\n"), 0o600)
    _, ok = cmdJournal(w, "recover")
    check(t, "Z -1: nothing, the file kept", fmt.Sprint(lastMsg(w, ok), " ", joined(w)),
        "No changes could be recovered from "+p+"; it is kept (JOURNAL DISCARD forgets it) keep")
    _, err := os.Stat(p)
    check(t, "... and so is the journal", err == nil, true)

    // two sessions' kept: one after the other
    p2 := p + ".2"
    os.WriteFile(p, []byte("IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nR 1\nfirst\n"), 0o600)
    os.WriteFile(p2, []byte("IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nR 1\nsecond\n"), 0o600)
    journalOffer(w, j)
    command(w, "journal recover", false, "")
    check(t, "the first", w.lt(1), "first")
    command(w, "journal recover", false, "")
    check(t, "then the second", w.lt(1), "second")
    check(t, "then none", j.recover, "")
}

// A journal write that fails (a disk full) is taken off, and the next
// write is the whole file.
func TestJournalWriteFails(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/f", "a\nb\n")
    v := loadFile(d+"/f", false)
    v.cur = 1
    replaceLine(v, 1, "A")
    journalFlush(v)
    j := v.fd.journal
    good := j.file
    ro, _ := os.Open(j.path) // (writes to it fail)
    j.file = ro
    replaceLine(v, 2, "B")
    journalFlush(v)
    check(t, "a failed write is said", hasMsg(v.msgs, "Unable to write the journal"), true)
    check(t, "the whole file next", j.gap, true)
    ro.Close()
    j.file = good
    replaceLine(v, 1, "AA")
    journalFlush(v)
    journalLeft(v)
    w := loadFile(d+"/f", false)
    command(w, "journal recover", false, "")
    check(t, "all of it recovered", joined(w), "AA|B")
}

// Column commands inside a tab: the text goes in at that column (the tab
// made blanks), not at the next tab stop; with TABSIN OFF, byte FF is a
// character and is left alone.
func TestColumnsInTabs(t *testing.T) {
    ut(t)
    internalClip(t)
    mk := func() *View {
        v := aview(t, []string{"x"})
        bc(v, "set tabsin on 8")
        v.fd.lines[0].text = tabExpand(v, "a\tb")
        v.cur = 1
        return v
    }
    raw := func(v *View) string { return strings.ReplaceAll(v.lt(1), "\xFF", "~") }
    v := mk()
    v.colptr = 4
    bc(v, "cinsert XY")
    check(t, "CINSERT inside a tab", raw(v), "a  XY     b")
    v = mk()
    v.colptr = 3
    bc(v, "creplace Z")
    check(t, "CREPLACE inside a tab", raw(v), "a Z     b")
    v = mk()
    v.colptr = 4
    bc(v, "coverlay QR")
    check(t, "COVERLAY inside a tab", raw(v), "a  QR   b")
    v = mk()
    bc(v, "cinsert -")
    check(t, "outside a tab, the tab stays", strings.ContainsRune(v.lt(1), '\t'), true)
    w := aview(t, []string{"\xFF\xFF"})
    check(t, "TABSIN OFF: FF is a character", untabCover(w, "a\xFFb", 2), "a\xFFb")
}

// FUZZY's matches in a name with characters other than ASCII are marked
// on the characters, not on the bytes.
func TestCharPositions(t *testing.T) {
    _, pos, ok := fuzzyMatchUTF8("cmx", "crème/x.go", false)
    check(t, "after an é", fmt.Sprint(pos, ok), "[1 4 7] true")
    _, pos, ok = fuzzyMatchUTF8("ac", "abc", false)
    check(t, "ASCII as it is", fmt.Sprint(pos, ok), "[1 3] true")
}

// ALT counts what changes the file, and only that.
func TestAltCounting(t *testing.T) {
    ut(t)
    internalClip(t)
    v := aview(t, []string{"abc", "x"})
    bc(v, "set trunc 3")
    bc(v, "set spill on")
    bc(v, "change /c/c d/")
    check(t, "CHANGE that only spills is a change", fmt.Sprint(joined(v), " alt=", v.fd.alt), "abc|d|x alt=1")
    w := aview(t, []string{"abc", "q", "Xbc"})
    w.colptr = 2
    bc(w, "set stream on")
    bc(w, "cdelete /b/")
    check(t, "CDELETE over lines, the first as it was", fmt.Sprint(joined(w), " alt=", w.fd.alt), "abc alt=1")
    y := aview(t, []string{"abc", "abc"})
    bc(y, "mark box", 1, 1)
    bc(y, "mark box", 1, 2)
    y.fd.alt = 0
    y.aidpos = nil
    y.cur, y.colptr = 2, 1
    bc(y, "overlaybox")
    check(t, "OVERLAYBOX that changes nothing", y.fd.alt, 0)
}

// The trust file: a directory name with a line end cannot add a line of
// its own; the file is private; HOME with a trailing / is HOME.
func TestTrustFile(t *testing.T) {
    ut(t)
    trustSave("/tmp/x\nyes /tmp/evil", "no")
    trustSave("/tmp/ok", "yes")
    tr := trustRead()
    check(t, "no line slipped in", fmt.Sprint(tr["/tmp/evil"], "|", tr["/tmp/ok"]), "|yes")
    p, _ := trustFile()
    fi, _ := os.Stat(p)
    check(t, "private", fi.Mode().Perm(), os.FileMode(0o600))
    h := t.TempDir()
    os.MkdirAll(h+"/proj/sub", 0o755)
    os.Mkdir(h+"/.iedit", 0o755) // (in HOME itself: not a project)
    t.Setenv("HOME", h+"/")
    _, ok := projectDir(h + "/proj/sub")
    check(t, "HOME/ stops the search at HOME", ok, false)
}

// JSON: \u takes four hexadecimal digits; a surrogate pair is one
// character, a lone surrogate U+FFFD; dotted keys nest the same way every
// time.
func TestJSONStrict(t *testing.T) {
    str := func(s string) string {
        x, ok := jsonDecode(s)
        if !ok {
            return "bad"
        }
        return fmt.Sprintf("%q", x)
    }
    check(t, "a pair", str(`"😀"`), `"😀"`)
    check(t, "a high surrogate alone", str(`"\ud83dx"`), `"�x"`)
    check(t, "a high one, then not a low one", str(`"\ud83dA"`), `"�A"`)
    check(t, "a low one alone", str(`"\ude00"`), `"�"`)
    check(t, "blanks in \\u", str(`"\u 41 "`), "bad")
    for i := 0; i < 20; i++ {
        x := jsonNest(jdec(t, `{"a": {"c": 2}, "a.b": 1}`))
        check(t, "nested the same way", jsonEncode(x), `{"a":{"b":1,"c":2}}`)
    }
}

// A language server's headers: the name in any case; a bad length ends
// the reading rather than misreading what follows.  lspRoot of a
// relative path ends.
func TestLspHeaders(t *testing.T) {
    read := func(in string) []string {
        ch := make(chan []byte, 8)
        lspReader(strings.NewReader(in), ch)
        var out []string
        for b := range ch {
            out = append(out, string(b))
        }
        return out
    }
    check(t, "content-length in lower case", fmt.Sprint(read("content-length: 2\r\n\r\n{}")), "[{}]")
    check(t, "a length that is not a number", fmt.Sprint(read("Content-Length: x\r\n\r\n{}")), "[]")
    done := make(chan string)
    go func() { done <- lspRoot("foo.go", []string{"no-such-marker"}) }()
    select {
    case r := <-done:
        check(t, "lspRoot of a relative path", r, ".")
    case <-time.After(2 * time.Second):
        t.Fatal("lspRoot did not end")
    }
}

// A signature's parameter given as UTF-16 offsets into a label that is
// not all ASCII.
func TestLspSigLabelUTF16(t *testing.T) {
    sig := jdec(t, `{"label": "f(é, x)", "parameters": [{"label": [2, 3]}, {"label": [5, 6]}]}`)
    check(t, "the second parameter", lspSigLabel(sig, 2, "utf-16"), "f(é, >>x<<)")
    check(t, "the first", lspSigLabel(sig, 1, "utf-16"), "f(>>é<<, x)")
}

// gitSandbox runs git commands in a new repository of its own, with no
// configuration of the user's.
func gitSandbox(t *testing.T) (string, func(args ...string)) {
    t.Helper()
    if _, err := exec.LookPath("git"); err != nil {
        t.Skip("no git")
    }
    d := t.TempDir()
    t.Setenv("HOME", d)
    t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
    t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
    for _, k := range []string{"AUTHOR", "COMMITTER"} {
        t.Setenv("GIT_"+k+"_NAME", "T")
        t.Setenv("GIT_"+k+"_EMAIL", "t@example.invalid")
    }
    run := func(args ...string) {
        c := exec.Command("git", append([]string{"-C", d}, args...)...)
        if out, err := c.CombinedOutput(); err != nil {
            t.Fatalf("git %v: %v %s", args, err, out)
        }
    }
    run("init", "-q", "-b", "main")
    return d, run
}

// git: a repository with no commits is one; a CRLF file is not changed in
// every line; a warning is not taken as output.
func TestGitRepoKinds(t *testing.T) {
    ut(t)
    d, run := gitSandbox(t)
    writeFile(t, d+"/f.txt", "a\r\nb\r\n")
    v := loadFile(d+"/f.txt", false)
    g := gitRead(v)
    check(t, "no commits yet: a repository", fmt.Sprint(g.hasDir, " ", g.branch, " ", g.state), "true main NOBASE")
    run("add", "f.txt")
    run("commit", "-q", "-m", "one")
    v = loadFile(d+"/f.txt", false)
    g = gitRead(v)
    gitDiff(v, g)
    check(t, "a CRLF file unchanged has no markers", fmt.Sprint(g.state, " ", len(g.marks)), "OK 0")
}

// A directory is not a program, whatever its mode.
func TestIsExecDir(t *testing.T) {
    ut(t)
    d := t.TempDir()
    os.Mkdir(d+"/m.iedit", 0o755)
    check(t, "a directory", isExec(d+"/m.iedit"), false)
    writeFile(t, d+"/x", "#!/bin/sh\n")
    os.Chmod(d+"/x", 0o755)
    check(t, "a program", isExec(d+"/x"), true)
    // macroFile and runMacro skip executable directories too
    t.Setenv("IEDIT_PATH", d)
    v := aview(t, []string{"a"})
    _, has := macroFile("m")
    check(t, "macroFile ignores directory", has, false)
    writeFile(t, d+"/m.xedit", "/* */\n'MSG from xedit'\n")
    f, has := macroFile("m")
    check(t, "macroFile falls through to m.xedit", has && strings.HasSuffix(f, "/m.xedit"), true)
    _, ok := runMacro(v, d+"/m.iedit", "m", "")
    check(t, "runMacro rejects directory", lastMsg(v, ok), "Macro is not executable: "+d+"/m.iedit")
}

// A clipboard program that does not finish in time is ended with what it
// started (its process group), not alone.
func TestClipRunTimeoutGroup(t *testing.T) {
    old := clipWait
    clipWait = 300 * time.Millisecond
    t.Cleanup(func() { clipWait = old })
    pf := t.TempDir() + "/pid"
    clipRun([]string{"sh", "-c", "sleep 30 & echo $! > " + pf + "; wait"}, "", false)
    b, _ := os.ReadFile(pf)
    pid, _ := integer(strings.TrimSpace(string(b)))
    if pid <= 0 {
        t.Fatal("no pid")
    }
    time.Sleep(100 * time.Millisecond)
    alive := syscall.Kill(pid, 0) == nil
    if alive {
        syscall.Kill(pid, syscall.SIGKILL)
    }
    check(t, "what it started is gone", alive, false)
}

// Grammars: doubled("'") takes 'it”s' whole; a rule named fold_x is a
// rule, not the fold directive; len(*n) with n -1 fails, not crashes.
func TestSynGrammarOdds(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   doubled("'")                       => STRING
   "n" (span("-0123456789") $ n) ":" len(*n)   => KEYWORD
fold_x ::= "f"
   fold_x                             => NUMBER
`)
    got, _ := synTestRuns(syn, "'it''s' x", "INIT")
    check(t, "doubled quotes inside", got, "'it''s'=STRING")
    got, _ = synTestRuns(syn, "f", "INIT")
    check(t, "a rule named fold_x", got, "f=NUMBER")
    got, _ = synTestRuns(syn, "n-1:abc", "INIT")
    check(t, "len(-1) fails", got, "")
}

// A fail rule that matches at the end of the line (rpos(0)) goes back to
// its branch point, as one in the line does.
func TestSynFailAtEOL(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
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
    runs, _ := synTestRuns(syn, "(ab", "INIT")
    check(t, "back at the end of the line", runs, "(=STRING ab=NUMBER")
}

// What iedit-synconv now writes for a greedy repeat at the end of a
// pattern loads, and takes all there are.
func TestSynGreedyTail(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   span(digits) arbno("_" span(digits)) ~("_" span(digits))   => NUMBER
`)
    got, _ := synTestRuns(syn, "1_000_000 x", "INIT")
    check(t, "all of it", got, "1_000_000=NUMBER")
}

// SET and QUERY checks: PF keys 1-24; ON|OFF options; a color with a
// bad word changes nothing; FNAME ..; SYNONYM LINEND2; a profile's ;.
func TestSetChecks(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    _, ok := qPf(v, "99")
    check(t, "QUERY PF99", ok, false)
    check(t, "SET MACRO bogus", bc(v, "set macro bogus"), "ERROR Invalid operand: bogus")
    bc(v, "set color filearea red blinkyy")
    bc(v, "query color filearea")
    check(t, "a bad color changes nothing", strings.Contains(msgOf(v), "RED"), false)
    check(t, "SET FNAME ..", strings.HasPrefix(bc(v, "set fname .."), "ERROR"), true)
    bc(v, "set synonym linend2 top")
    bc(v, "query synonym linend2")
    check(t, "SYNONYM LINEND2", strings.Contains(upper(msgOf(v)), "TOP"), true)
    l, _ := profileCommand("SET LINEND ON ;")
    check(t, "an unquoted ; kept", l, "SET LINEND ON ;")
    l, _ = profileCommand("'top';")
    check(t, "a quoted command's ; dropped", l, "top")
}

// SET FILLER and SET NONDISP with no operand are a blank; SET ENTER
// IGNORE is kept (Enter does nothing in the file area: screen test).
func TestSetBlanksAndEnterIgnore(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    bc(v, "set filler x")
    bc(v, "set filler")
    check(t, "FILLER", v.filler, " ")
    old := nondispChar
    t.Cleanup(func() { nondispChar = old })
    bc(v, "set nondisp")
    check(t, "NONDISP", nondispChar, " ")
    bc(v, "set enter ignore")
    q, _ := qEnter(v, "")
    check(t, "QUERY ENTER", strings.Join(q.vals, " "), "IGNORE ")
}

// Keys: the cursor and editing keys do functions SET KEY can give any
// key; NONE takes a key's away; a key named alone does its own again.
func TestKeyFunctions(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    fn := func(k string) string {
        useKeys(keymapOf(v))
        return keyFunction(k)
    }
    check(t, "UP's own", fn("UP"), "CURSORUP")
    bc(v, "set key c-b cursorleft")
    check(t, "C-B given CURSORLEFT", fn("C-B"), "CURSORLEFT")
    bc(v, "set key up none")
    check(t, "UP given nothing", fn("UP"), "NONE")
    bc(v, "set key up")
    check(t, "UP alone: its own again", fn("UP"), "CURSORUP")
    check(t, "a bad function", bc(v, "set key up flyaway"), "ERROR Invalid operand: flyaway")
}

// A profile's commands are taken in the file's characters: é in one
// is the file's é.  PRESERVE keeps AUTOINDENT and GUTTER.
func TestProfileUTF8AndPreserve(t *testing.T) {
    ut(t)
    v := aview(t, []string{"x"})
    v.fd.lines[0].text, _ = fromUTF8(v, "café")
    p := t.TempDir() + "/prof"
    writeFile(t, p, "change /é/E/ 1\n")
    runProfileArgs(v, p, "")
    check(t, "the profile's é", toUTF8(v, v.lt(1)), "cafE")
    bc(v, "set autoindent off")
    bc(v, "set gutter on right")
    bc(v, "preserve")
    bc(v, "set autoindent on")
    bc(v, "set gutter on left")
    bc(v, "restore")
    check(t, "PRESERVE keeps them", fmt.Sprint(v.autoindent, " ", v.gutter), "false RIGHT")
}

// QUERY values are UTF-8 (as EXTRACT gives them), shown in the file's
// characters: a mask, a synonym, LASTLORC with é in them.
func TestQueryUTF8(t *testing.T) {
    ut(t)
    v := aview(t, []string{"x"})
    cmd := func(s string) string { c, _ := fromUTF8(v, s); return bc(v, c) }
    cmd("set synonym caf 3 change /é/e/")
    r, _ := queryGet(v, "synonym caf")
    check(t, "SYNONYM's value in UTF-8", strings.Join(r.vals[:3], " "), "CAF 3 change /é/e/")
    v.msgs = nil
    bc(v, "query synonym caf")
    check(t, "shown in the file's characters", toUTF8(v, msgOf(v)), "SYNONYM CAF 3 change /é/e/")
    v.mask, _ = fromUTF8(v, "é>")
    r, _ = queryGet(v, "mask")
    check(t, "MASK in UTF-8", strings.Join(r.vals, " "), "é>")
}

// SPAN ON BLANK *: a string across lines is found, and searching a long
// file does not take each line with all that follows it.
func TestSpanFast(t *testing.T) {
    ut(t)
    lines := repeatLines(5000, "some text on a line")
    lines[4000] = "the end of one"
    lines[4001] = "and the start of the next"
    v := aview(t, lines)
    bc(v, "set span on blank *")
    v.cur = 1
    t0 := time.Now()
    bc(v, "locate /one and the/")
    check(t, "found across lines", v.cur, 4001)
    check(t, "quickly", time.Since(t0) < 2*time.Second, true)
}

// ARBCHAR: a string with several of it that does not match a long line
// is found not to match quickly (each place tried once).
func TestArbcharFast(t *testing.T) {
    ut(t)
    v := aview(t, []string{"x", strings.Repeat("xyzw", 100), "xQyQzQwQv"})
    bc(v, "set arbchar on")
    v.cur = 1
    t0 := time.Now()
    bc(v, "locate /x$y$z$w$v/")
    check(t, "found where it is", v.cur, 3)
    check(t, "quickly", time.Since(t0) < 2*time.Second, true)
    r, gaps, ok := patFind("aXbYc", "a$b$c", "$", false)
    check(t, "the gaps still", fmt.Sprint(r.col, r.n, ok, gaps), "1 5 true [[2 3] [4 5]]")
}

// Far past what has been colored (SYNC_MAX lines), a change above a line
// shown changes its colors: they are not kept from before.
func TestSynFarEdit(t *testing.T) {
    ut(t)
    v := aview(t, repeatLines(60000, "int x = 1;"))
    bc(v, "set syntax c")
    v.fd.synFrom = 1
    before, _ := synRuns(v, 50000)
    v.cur = 49995
    replaceLine(v, 49995, "/* a comment not ended")
    after, _ := synRuns(v, 50000)
    check(t, "colored as the comment it is now in",
        fmt.Sprint(after), "[{1 10 COMMENT}]")
    check(t, "not as before", fmt.Sprint(after) != fmt.Sprint(before), true)
}

// A file deep enough that its escaped path is too long for a name still
// gets a journal and an emergency copy; short names are as before.
func TestLongStateNames(t *testing.T) {
    ut(t)
    check(t, "short as before", pathFileName("/a/b%c"), "%a%b%%c")
    d := t.TempDir()
    p := d
    for i := 0; i < 12; i++ {
        p += "/" + strings.Repeat("d", 30)
    }
    os.MkdirAll(p, 0o755)
    writeFile(t, p+"/f.txt", "a\n")
    v := loadFile(p+"/f.txt", false)
    v.cur = 1
    replaceLine(v, 1, "changed")
    journalFlush(v)
    _, err := os.Stat(v.fd.journal.path)
    check(t, "the journal is written", err == nil, true)
    check(t, "its name fits", len(basePart(v.fd.journal.path)) <= 255, true)
    bc(v, "set journal off")
    v.fd.alt = 1
    c := emergencyCopy(v)
    _, err = os.Stat(c)
    check(t, "the emergency copy is written", c != "" && err == nil, true)
}

// Renaming a file to a name with an earlier session's journal does not
// offer that journal to this file (its changes are to the other text):
// it is kept, and offered when that file itself is opened.
func TestRenameKeepsOthersJournal(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/b", "bee\n")
    vb := loadFile(d+"/b", false)
    vb.cur = 1
    replaceLine(vb, 1, "BEE changed")
    journalLeft(vb)
    writeFile(t, d+"/a", "a one\na two\n")
    va := loadFile(d+"/a", false)
    oldJ, _ := journalPath(d + "/a")
    va.cur = 1
    replaceLine(va, 1, "A edited")
    journalFlush(va)
    va.msgs = nil
    command(va, "set fname b", false, "")
    check(t, "not offered", hasMsg(va.msgs, "JOURNAL RECOVER"), false)
    _, ok := cmdJournal(va, "recover")
    check(t, "nothing to recover here", lastMsg(va, ok)+" "+joined(va), "Nothing to recover A edited|a two")
    _, err := os.Stat(oldJ)
    check(t, "old journal removed", err != nil, true)
    check(t, "new journal names b", journalHeader(va.fd.journal.path)["FILE"], canonical(d+"/b"))
    journalLeft(va) // (as if this editor were gone, not saved)
    w := loadFile(d+"/b", false)
    check(t, "offered when b is opened", hasMsg(w.msgs, "JOURNAL RECOVER"), true)
    cmdJournal(w, "recover")
    check(t, "first recovers b's own earlier session", joined(w), "BEE changed")
    cmdJournal(w, "recover")
    check(t, "second recovers renamed file's full text, not mixed", joined(w), "A edited|a two")

    // Renamed before any edit, to a file not yet on disk, then edited on
    // line 2: its journal still starts with Z so all lines recover on the
    // empty target.
    va2 := loadFile(d+"/a", false)
    command(va2, "set fname c", false, "")
    _, err = os.Stat(va2.fd.journal.path)
    check(t, "no journal before an edit", err != nil, true)
    replaceLine(va2, 2, "A TWO")
    journalLeft(va2)
    wc := loadFile(d+"/c", false)
    cmdJournal(wc, "recover")
    check(t, "renamed-then-edited recovers whole buffer onto missing target", joined(wc), "a one|A TWO")
}

// /etc/iedit (SYSCONFDIR): in the path just before the editor's own,
// after the user's; not if others can write to it; not with
// $IEDIT_CONFIG_PATH; the user's profile comes before its.
func TestSysConfDir(t *testing.T) {
    ut(t)
    sys := t.TempDir() + "/etc-iedit"
    os.MkdirAll(sys+"/macros", 0o755)
    old := sysConfDirX
    sysConfDirX, nosys = sys, false
    t.Cleanup(func() { sysConfDirX, nosys = old, true })
    home := t.TempDir()
    t.Setenv("HOME", home)
    t.Setenv("XDG_CONFIG_HOME", home+"/cfg")
    os.MkdirAll(home+"/cfg/iedit", 0o755)
    t.Chdir(t.TempDir())
    configTrust = nil
    t.Setenv("IEDIT_CONFIG_PATH", "")
    p := configPath()
    check(t, "after the user's, before the editor's own",
        fmt.Sprint(p[len(p)-3:]), fmt.Sprint([]string{home + "/cfg/iedit", sys, edDir()}))
    check(t, "its macros directory searched", strings.Contains(strings.Join(macroDirs(), ":"), sys+"/macros"), true)
    writeFile(t, sys+"/profile.iedit", "set stay on\n")
    check(t, "its profile", profileName(""), sys+"/profile.iedit")
    writeFile(t, home+"/cfg/iedit/profile.iedit", "set stay on\n")
    check(t, "the user's before it", profileName(""), home+"/cfg/iedit/profile.iedit")
    // (IEDIT fileid (NOSYS: the profile is not its)
    os.Remove(home + "/cfg/iedit/profile.iedit")
    writeFile(t, sys+"/profile.iedit", "set fname fromsys\n")
    writeFile(t, "a.txt", "x\n")
    v := loadFile("a.txt", false)
    ring = []*View{v}
    t.Cleanup(func() { ring, ringSwitch = nil, nil })
    command(v, "iedit b.txt (nosys", false, "")
    check(t, "(NOSYS: not its profile", ringFind("b.txt") != nil, true)
    command(v, "iedit c.txt", false, "")
    check(t, "its profile run otherwise", ringFind("c.txt") == nil && ringFind("fromsys.txt") != nil, true)
    check(t, "(NOSYS leaves -nosys as it was", nosys, false)
    os.Chmod(sys, 0o777)
    _, ok := sysConfDir()
    check(t, "not if others can write to it", ok, false)
    os.Chmod(sys, 0o755)
    nosys = true
    _, ok = sysConfDir()
    check(t, "not with -nosys", ok, false)
    nosys = false
    t.Setenv("IEDIT_CONFIG_PATH", home+"/x")
    check(t, "not with IEDIT_CONFIG_PATH", strings.Contains(strings.Join(configPath(), ":"), sys), false)
}

// SET IGIT ON: the branch in the status row, before "I E D I T"; another
// branch checked out is seen; a detached HEAD shows its commit; nothing
// with SET IGIT OFF, or where there is no room beside the cursor's
// position.
func TestGitBranchStatus(t *testing.T) {
    ut(t)
    d, run := gitSandbox(t)
    writeFile(t, d+"/f.txt", "a\n")
    run("add", "f.txt")
    run("commit", "-q", "-m", "one")
    v := loadFile(d+"/f.txt", false)
    stat := func(cols int) string {
        fs, _, _ := layout(v, 1, 1, 12, cols, "draw")
        for _, f := range fs {
            if f.id.kind == "STAT" {
                return f.text
            }
        }
        return ""
    }
    check(t, "SET IGIT OFF: no branch", stat(60), "I E D I T  1 File")
    v.git = "HEAD"
    check(t, "the branch", stat(60), "main  I E D I T  1 File")
    run("checkout", "-q", "-b", "feature")
    check(t, "another branch checked out", stat(60), "feature  I E D I T  1 File")
    run("checkout", "-q", "--detach")
    h, _, _ := gitLines(d, "", false, "rev-parse", "--short", "HEAD")
    check(t, "a detached HEAD", stat(60), "("+h[0]+")  I E D I T  1 File")
    check(t, "no room beside the cursor's position", stat(40), "I E D I T  1 File")
}

// A file name typed with a non-ASCII character is the file system's
// (UTF-8), whatever the file's character set: SAVE zé.txt was written as
// z\200.txt (the editor's own code for é).  IEDIT finds it again; a name
// from the pick list (already UTF-8) is not converted twice.
func TestTypedFileNames(t *testing.T) {
    ut(t)
    d := t.TempDir()
    t.Chdir(d)
    ring = nil
    t.Cleanup(func() { ring, ringSwitch = nil, nil })
    for _, c := range []struct{ kind, text string }{{"UTF8", "a"}, {"LATIN1", "caf\xe9"}} {
        writeFile(t, d+"/f.txt", c.text+"\n")
        v := loadFile("f.txt", false)
        if v.codec.kind != c.kind {
            t.Fatalf("%s: the file is %s", c.kind, v.codec.kind)
        }
        ring = []*View{v}
        typed := fromUTF8Or(v, "zé.txt")
        _, ok := command(v, "save "+typed, false, "")
        check(t, c.kind+": SAVE zé.txt", fmt.Sprint(ok, " ", fileExists(d+"/zé.txt")), "true true")
        os.WriteFile(d+"/zé.txt", []byte("x\n"), 0o644)
        _, ok = command(v, "save "+typed, false, "")
        check(t, c.kind+": SAVE over it: its name in the message", fmt.Sprint(ok, " ", toUTF8(v, msgOf(v))),
            "false 'zé.txt' already exists; use FFILE or SSAVE")
        command(v, "xedit "+typed+" (noprof", false, "")
        check(t, c.kind+": XEDIT zé.txt finds it", ringFind("zé.txt") != nil, true)
        ents, _ := os.ReadDir(d)
        for _, e := range ents {
            if !utf8.ValidString(e.Name()) {
                t.Errorf("%s: a file name not UTF-8: %q", c.kind, e.Name())
            }
        }
        os.Remove(d + "/zé.txt")
        ring = nil
    }
    // (the pick list's route: the name already UTF-8)
    writeFile(t, d+"/ü.txt", "u\n")
    v := loadFile("f.txt", false)
    ring = []*View{v}
    ieditPath(v, fileidQuote("ü.txt")+" (noprof")
    check(t, "a picked name: not converted again", ringFind("ü.txt") != nil, true)
}
