package main

// Unit tests of targets: parsing them, finding them, ranges, CHANGE's
// string matching -- ported from the Icon version's unit tests.

import (
    "fmt"
    "strings"
    "testing"
)

// ut starts a test: the editor's state as it begins, journals in a
// directory of the test's own, the grammars in the source tree.
func ut(t *testing.T) {
    t.Helper()
    t.Setenv("IEDIT_SYNTAX", "syntax")
    t.Setenv("XDG_STATE_HOME", t.TempDir())
    edInit()
    scr.rows, scr.cols = 24, 80      // (page sizes need a screen size)
    recoverBuf, putBuffer = nil, nil // (left by other tests)
    canonCache = map[string]string{} // (relative names, from other directories)
}

// check compares got with want (as they print).
func check(t *testing.T, desc string, got, want any) {
    t.Helper()
    if fmt.Sprint(got) != fmt.Sprint(want) {
        t.Errorf("%s: got %q, want %q", desc, fmt.Sprint(got), fmt.Sprint(want))
    }
}

// lastMsg is a command's result: "ok" if it succeeded, else its last
// message.
func lastMsg(v *View, ok bool) string {
    if ok {
        return "ok"
    }
    if len(v.msgs) == 0 {
        return "(no message)"
    }
    return v.msgs[len(v.msgs)-1]
}

// msgOf is the last message (after a command that gives one).
func msgOf(v *View) string {
    if len(v.msgs) == 0 {
        return ""
    }
    return v.msgs[len(v.msgs)-1]
}

// parse is target s parsed: "kind dir n name terms | rest", or "ERROR
// why".
func parse(s string) string {
    sc := scan(s)
    t, ok := tgtScan(sc)
    if !ok {
        return "ERROR " + tgtError
    }
    n := "-"
    if t.kind == "ABS" || t.kind == "REL" && !t.star {
        n = itoa(t.n)
    }
    name := "-"
    if t.name != "" {
        name = t.name
    }
    r := string(t.kind) + " " + itoa(t.dir) + " " + n + " " + name
    for _, x := range t.terms {
        neg := ""
        if x.negate {
            neg = "~"
        }
        s := x.s
        if x.rx != nil {
            s = "`" + x.rx.src + "`"
        }
        r += " [" + x.op + neg + s + "]"
    }
    return r + " |" + sc.TabEnd()
}

func TestParseTargets(t *testing.T) {
    ut(t)
    for _, c := range [][3]string{
        {":3", ":3", "ABS 1 3 - |"},
        {"5", "5", "REL 1 5 - |"},
        {"+5", "+5", "REL 1 5 - |"},
        {"-2", "-2", "REL -1 -2 - |"},
        {"*", "*", "REL 1 - - |"},
        {"-*", "-*", "REL -1 - - |"},
        {"+*", "+*", "REL 1 - - |"},
        {".here", ".here", "NAME 1 - HERE |"},
        {"/fox/", "/fox/", "STRING 1 - - [fox] |"},
        {"-/fox/", "-/fox/", "STRING -1 - - [fox] |"},
        {"~/fox/", "~/fox/", "STRING 1 - - [~fox] |"},
        {"^/fox/", "^/fox/", "STRING 1 - - [~fox] |"},
        {"not sign", "\xAC/fox/", "STRING 1 - - [~fox] |"},
        {"UTF-8 not sign", "\xC2\xAC/fox/", "STRING 1 - - [~fox] |"},
        {"combined", "/a/ & /b/ | ~/c/", "STRING 1 - - [a] [&b] [|~c] |"},
        {"no closing delimiter", "/fox", "STRING 1 - - [fox] |"},
        {"blanks kept", "/ fox /", "STRING 1 - - [ fox ] |"},
        {"rest left", "/fox/ c/x/y/", "STRING 1 - - [fox] | c/x/y/"},
        {"rest after number", "3 c/x/y/", "REL 1 3 - | c/x/y/"},
        {"other delimiter", "!fox!", "STRING 1 - - [fox] |"},
        {"null string", "//", "STRING 1 - - [] |"},
        {":x", ":x", "ERROR Invalid line number: :x"},
        {".", ".", "ERROR Invalid line name: ."},
        {"letter delimiter", "sxyzzys", "STRING 1 - - [xyzzy] |"},
        {"letter delimiter, word", "abc", "STRING 1 - - [bc] |"},
        {"& as first delimiter", "&x&", "STRING 1 - - [x] |"},
        {"letter delimiters combined", "-qaq & ~zbz", "STRING -1 - - [a] [&~b] |"},
        {"~ alone", "~", "ERROR Invalid target: ~"},
        {"+.x", "+.x", "ERROR Invalid target: +.x"},
        {"& with nothing after", "/a/ &", "ERROR Invalid target: /a/ &"},
    } {
        check(t, c[0], parse(c[1]), c[2])
    }
}

// testview is a view of six lines, for the tests.
func testview(t *testing.T) *View {
    t.Helper()
    return aview(t, []string{
        "The quick brown fox",     // 1
        "jumps over the lazy dog", // 2
        "THE END",                 // 3
        "abc$def",                 // 4
        "  indented",              // 5
        "fox again",               // 6
    })
}

// aview is a view of lines, its current line the first.
func aview(t *testing.T, lines []string) *View {
    t.Helper()
    v := loadFile("/nonexistent/target_test", false)
    if v == nil {
        t.Fatal("no view")
    }
    v.fd.lines = makeLines(lines)
    v.msgs = nil
    v.cur = 1
    return v
}

// findt is target s found from line cur: "line rc" ("- 2" if not).
func findt(v *View, s string, cur int) string {
    v.cur = cur
    t, ok := tgtScan(scan(s))
    if !ok {
        return "ERROR " + tgtError
    }
    r := findTarget(v, t)
    if r.line < 0 {
        return "- " + itoa(r.rc)
    }
    return itoa(r.line) + " " + itoa(r.rc)
}

func TestFindTargets(t *testing.T) {
    ut(t)
    v := testview(t)
    f := func(desc, s string, cur int, want string) { t.Helper(); check(t, desc, findt(v, s, cur), want) }
    f("/fox/ from TOF", "/fox/", 0, "1 0")
    f("/fox/ from 1", "/fox/", 1, "6 0")
    f("/fox/ from 6", "/fox/", 6, "- 2")
    f("/fox/ from EOF", "/fox/", 7, "- 2")
    f("-/fox/ from 6", "-/fox/", 6, "1 0")
    f("-/fox/ from 1", "-/fox/", 1, "- 2")
    f("-/fox/ from EOF", "-/fox/", 7, "6 0")
    v.wrap = true
    f("wrap /fox/ from 6", "/fox/", 6, "1 0")
    f("wrap /fox/ from EOF", "/fox/", 7, "1 0")
    f("wrap -/fox/ from 1", "-/fox/", 1, "6 0")
    f("wrap -/fox/ from TOF", "-/fox/", 0, "6 0")
    f("wrap finds current line last", "/END/", 3, "3 0")
    v.wrap = false
    f("respect /the/", "/the/", 0, "2 0")
    f("respect /THE/", "/THE/", 0, "3 0")
    v.caseIgnore = true
    f("ignore /the/", "/the/", 0, "1 0")
    v.caseIgnore = false
    f("~/o/", "~/o/", 0, "3 0")
    f("and", "/fox/ & /quick/", 0, "1 0")
    f("or", "/dog/ | /END/", 0, "2 0")
    f("and not", "/fox/ & ~/quick/", 0, "6 0")
    f("left to right", "/zzz/ & /fox/ | /END/", 0, "3 0")
    v.zoneL, v.zoneR = 1, 3
    f("zone 1 3 /fox/", "/fox/", 0, "6 0")
    f("zone 1 3 /abc/", "/abc/", 0, "4 0")
    f("zone 1 3 /quick/", "/quick/", 0, "- 2")
    v.zoneL, v.zoneR = 3, 0
    f("zone 3 * /indented/", "/indented/", 0, "5 0")
    f("zone 3 * /The/", "/The/", 0, "- 2")
    v.zoneL = 1
    f("literal $", "/c$d/", 0, "4 0")
    f("arb off /k$b/", "/k$b/", 0, "- 2")
    v.arbOn = true
    f("arb on /k$b/", "/k$b/", 0, "1 0")
    v.arbOn = false
    f(":3", ":3", 0, "3 0")
    f(":0", ":0", 4, "0 0")
    f(":99", ":99", 0, "7 1")
    f("+2", "+2", 1, "3 0")
    f("+99", "+99", 1, "7 1")
    f("-5", "-5", 2, "0 1")
    f("*", "*", 2, "7 0")
    f("-*", "-*", 2, "0 0")
    v.points["HERE"] = 4
    f(".here", ".HeRe", 0, "4 0")
    f(".none", ".none", 0, "- 2")
    f("null string matches next line", "//", 2, "3 0")
}

// arbFind is where pattern needle (with arbitrary character $) is in s:
// "column,length", or "fail".
func arbFind(s, needle string) string {
    r, _, ok := patFind(s, needle, "$", false)
    if !ok {
        return "fail"
    }
    return itoa(r.col) + "," + itoa(r.n)
}

func TestArbchar(t *testing.T) {
    ut(t)
    check(t, "arb b$e", arbFind("abcdef", "b$e"), "2,4")
    check(t, "arb $c", arbFind("abc", "$c"), "1,3")
    check(t, "arb a$", arbFind("abc", "a$"), "1,1")
    check(t, "arb x$", arbFind("abc", "x$"), "fail")
    check(t, "arb a$b$c", arbFind("xaxbxc", "a$b$c"), "2,5")
    check(t, "arb shortest", arbFind("abab", "a$b"), "1,2")
    check(t, "arb $$", arbFind("abc", "b$$c"), "2,2")
}

func TestSetTargets(t *testing.T) {
    ut(t)
    v := testview(t)
    _, ok := setCase(v, "m i")
    check(t, "case m i", ok && v.caseIgnore, true)
    _, ok = setCase(v, "u")
    check(t, "case u keeps ignore", ok && v.caseUpper && v.caseIgnore, true)
    _, ok = setCase(v, "Mixed Respect")
    check(t, "case mixed respect", ok && !v.caseUpper && !v.caseIgnore, true)
    _, ok = setCase(v, "x")
    check(t, "case bad", lastMsg(v, ok), "Invalid operand: x")
    _, ok = setZone(v, "2 *")
    check(t, "zone 2 *", fmt.Sprint(ok, v.zoneL, v.zoneR), "true 2 0")
    _, ok = setZone(v, "0 5")
    check(t, "zone 0 5", lastMsg(v, ok), "Invalid operand: 0 5")
    _, ok = setZone(v, "5 2")
    check(t, "zone 5 2", lastMsg(v, ok), "Invalid operand: 5 2")
    setArbchar(v, "on #")
    check(t, "arb on #", fmt.Sprintf("%v %s", v.arbOn, v.arbChar), "true #")
    setArbchar(v, "OFF")
    check(t, "arb off", fmt.Sprintf("%v %s", v.arbOn, v.arbChar), "false #")
    setArbchar(v, "%")
    check(t, "arb %", v.arbChar, "%")
    setWrap(v, "on")
    check(t, "wrap on", v.wrap, true)
    setWrap(v, "off")
    check(t, "wrap off", v.wrap, false)
    _, ok = setWrap(v, "maybe")
    check(t, "wrap bad", lastMsg(v, ok), "Invalid operand: maybe")
    v.cur = 2
    setPoint(v, ".a")
    check(t, "point .a", v.points["A"], 2)
    setPoint(v, ".A off")
    _, has := v.points["A"]
    check(t, "point .a off", has, false)
    _, ok = setPoint(v, ".a off")
    check(t, "point .a off again", lastMsg(v, ok), "Named line not found: .a")
    setCommand(v, "wr on")
    check(t, "set via SET", v.wrap, true)
    _, ok = setCommand(v, "frob")
    check(t, "bad SET option", lastMsg(v, ok), "Invalid SET option: frob")
}

// ranget is target s's range from line cur: "first-last stayline".
func ranget(v *View, s string, cur int) string {
    v.cur = cur
    t, ok := tgtScan(scan(s))
    if !ok {
        return "ERROR " + tgtError
    }
    r, ok := targetRange(v, t)
    if !ok {
        return "not found"
    }
    return fmt.Sprintf("%d-%d %d", r.first, r.last, r.stayline)
}

func TestTargetRanges(t *testing.T) {
    ut(t)
    v := testview(t)
    for _, c := range []struct {
        desc, s string
        cur     int
        want    string
    }{
        {"range 1", "1", 2, "2-2 2"},
        {"range 3", "3", 2, "2-4 4"},
        {"range from TOF", "2", 0, "1-1 1"},
        {"range *", "*", 2, "2-6 7"},
        {"range past EOF", "+99", 5, "5-6 7"},
        {"range -2", "-2", 4, "3-4 3"},
        {"range -*", "-*", 3, "1-3 0"},
        {"range /fox/", "/fox/", 2, "2-5 5"},
        {"range -/quick/", "-/quick/", 4, "2-4 2"},
        {"range :5", ":5", 2, "2-4 4"},
        {"range :2 backward", ":2", 5, "3-5 3"},
        {"range :3 empty", ":3", 3, "3-2 3"},
        {"range not found", "/zzz/", 1, "not found"},
        {"range -1 from EOF is empty", "-1", 7, "7-6 7"},
    } {
        check(t, c.desc, ranget(v, c.s, c.cur), c.want)
    }
}

func TestCountStay(t *testing.T) {
    ut(t)
    v := testview(t)
    v.cur = 1
    cmdCount(v, "/o/")
    check(t, "count o in 1 line", msgOf(v), "2 occurrence(s) on 1 line(s)")
    check(t, "count stay off moves", v.cur, 1)
    cmdCount(v, "/o/ *")
    check(t, "count o *", msgOf(v), "5 occurrence(s) on 3 line(s)")
    check(t, "count * stay off -> End of File", v.cur, 7)
    v.stay = true
    v.cur = 1
    cmdCount(v, "/o/ *")
    check(t, "count stay on", v.cur, 1)
    // (the Icon test had "xoxx 3", which fails -- and a failed call in
    // Icon skips the check() it is an argument of)
    cmdCount(v, "xox 3")
    check(t, "count letter delimiter", msgOf(v), "4 occurrence(s) on 2 line(s)")
    cmdCount(v, "/the/ *")
    check(t, "count case respect", msgOf(v), "1 occurrence(s) on 1 line(s)")
    v.caseIgnore = true
    cmdCount(v, "/the/ *")
    check(t, "count case ignore", msgOf(v), "3 occurrence(s) on 3 line(s)")
    v.caseIgnore = false
    _, ok := cmdCount(v, "")
    check(t, "count no string", lastMsg(v, ok), "Missing string")
    _, ok = cmdCount(v, "/o/ /zzz/")
    check(t, "count bad target", lastMsg(v, ok), "Target not found")
    _, ok = cmdCount(v, "/o/ 3 x")
    check(t, "count extra operand", lastMsg(v, ok), "Invalid operand: x")
    // SET STAY: a failed search with STAY OFF leaves End of File (Top of
    // File backward) current; STAY ON or WRAP ON do not move
    v.stay = false
    v.cur = 2
    cmdLocate(v, "/zzz/")
    check(t, "locate fail, stay off", v.cur, 7)
    v.cur = 2
    cmdLocate(v, "-/zzz/")
    check(t, "locate fail backward, stay off", v.cur, 0)
    v.stay = true
    v.cur = 2
    cmdLocate(v, "/zzz/")
    check(t, "locate fail, stay on", v.cur, 2)
    v.stay = false
    v.wrap = true
    v.cur = 2
    cmdLocate(v, "/zzz/")
    check(t, "locate fail, wrap on", v.cur, 2)
    v.wrap = false
    v.cur = 2
    cmdLocate(v, ".nosuch")
    check(t, "locate fail on a name does not move", v.cur, 2)
    cmdLocate(v, "sfoxs")
    check(t, "locate sxyzzys", v.cur, 6)
    setStay(v, "on")
    check(t, "set stay", v.stay, true)
}

func TestImplicitLocate(t *testing.T) {
    ut(t)
    for _, s := range []string{"/abc/", ".name", "+3", "-2", ":5", "  /x/", "-*", "+/abc/", "3", "*",
        "~/abc/", "^/abc/", "\xAC/abc/", "\xC2\xAC/abc/"} {
        check(t, "implicit LOCATE "+s, tgtStarts(s), true)
    }
    for _, s := range []string{"!abc!", "sxyzzys", "next 2", "?", "=", "", "$x$"} {
        check(t, "not implicit "+s, tgtStarts(s), false)
    }
}

// joined is a view's lines joined with |.
func joined(v *View) string {
    var l []string
    for _, x := range v.fd.lines {
        l = append(l, x.text)
    }
    return strings.Join(l, "|")
}

// chg is CHANGE s's result: the lines joined, or "ERROR message".
func chg(v *View, s string) string {
    if _, ok := cmdChange(v, s); !ok {
        return "ERROR " + msgOf(v)
    }
    return joined(v)
}

// makeLines is line records for the strings in texts, at selection level 0.
func makeLines(texts []string) []*Line {
    l := make([]*Line, len(texts))
    for i, t := range texts {
        l[i] = &Line{text: t}
    }
    return l
}
