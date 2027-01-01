package commands_test

// Unit tests of targets: parsing them, finding them, ranges, CHANGE's
// string matching -- ported from the Icon version's unit tests.

import (
    "fmt"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// parse is target s parsed: "kind dir n name terms | rest", or "ERROR
// why".
func parse(s string) string {
    sc := utils.Scan(s)
    t, ok := editor.TgtScan(sc)
    if !ok {
        return "ERROR " + editor.TgtError
    }
    n := "-"
    if t.Kind == "ABS" || t.Kind == "REL" && !t.Star {
        n = utils.Itoa(t.N)
    }
    name := "-"
    if t.Name != "" {
        name = t.Name
    }
    r := string(t.Kind) + " " + utils.Itoa(t.Dir) + " " + n + " " + name
    for _, x := range t.Terms {
        neg := ""
        if x.Negate {
            neg = "~"
        }
        s := x.S
        if x.Rx != nil {
            s = "`" + x.Rx.Src + "`"
        }
        r += " [" + x.Op + neg + s + "]"
    }
    return r + " |" + sc.TabEnd()
}

func TestParseTargets(t *testing.T) {
    testkit.Ut(t)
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
        testkit.Check(t, c[0], parse(c[1]), c[2])
    }
}

// testview is a view of six lines, for the tests.
func testview(t *testing.T) *editor.View {
    t.Helper()
    return testkit.Aview(t, []string{
        "The quick brown fox",     // 1
        "jumps over the lazy dog", // 2
        "THE END",                 // 3
        "abc$def",                 // 4
        "  indented",              // 5
        "fox again",               // 6
    })
}

func TestFindTargets(t *testing.T) {
    testkit.Ut(t)
    v := testview(t)
    f := func(desc, s string, cur int, want string) {
        t.Helper()
        testkit.Check(t, desc, testkit.Findt(v, s, cur), want)
    }
    f("/fox/ from TOF", "/fox/", 0, "1 0")
    f("/fox/ from 1", "/fox/", 1, "6 0")
    f("/fox/ from 6", "/fox/", 6, "- 2")
    f("/fox/ from EOF", "/fox/", 7, "- 2")
    f("-/fox/ from 6", "-/fox/", 6, "1 0")
    f("-/fox/ from 1", "-/fox/", 1, "- 2")
    f("-/fox/ from EOF", "-/fox/", 7, "6 0")
    v.Wrap = true
    f("wrap /fox/ from 6", "/fox/", 6, "1 0")
    f("wrap /fox/ from EOF", "/fox/", 7, "1 0")
    f("wrap -/fox/ from 1", "-/fox/", 1, "6 0")
    f("wrap -/fox/ from TOF", "-/fox/", 0, "6 0")
    f("wrap finds current line last", "/END/", 3, "3 0")
    v.Wrap = false
    f("respect /the/", "/the/", 0, "2 0")
    f("respect /THE/", "/THE/", 0, "3 0")
    v.CaseIgnore = true
    f("ignore /the/", "/the/", 0, "1 0")
    v.CaseIgnore = false
    f("~/o/", "~/o/", 0, "3 0")
    f("and", "/fox/ & /quick/", 0, "1 0")
    f("or", "/dog/ | /END/", 0, "2 0")
    f("and not", "/fox/ & ~/quick/", 0, "6 0")
    f("left to right", "/zzz/ & /fox/ | /END/", 0, "3 0")
    v.ZoneL, v.ZoneR = 1, 3
    f("zone 1 3 /fox/", "/fox/", 0, "6 0")
    f("zone 1 3 /abc/", "/abc/", 0, "4 0")
    f("zone 1 3 /quick/", "/quick/", 0, "- 2")
    v.ZoneL, v.ZoneR = 3, 0
    f("zone 3 * /indented/", "/indented/", 0, "5 0")
    f("zone 3 * /The/", "/The/", 0, "- 2")
    v.ZoneL = 1
    f("literal $", "/c$d/", 0, "4 0")
    f("arb off /k$b/", "/k$b/", 0, "- 2")
    v.ArbOn = true
    f("arb on /k$b/", "/k$b/", 0, "1 0")
    v.ArbOn = false
    f(":3", ":3", 0, "3 0")
    f(":0", ":0", 4, "0 0")
    f(":99", ":99", 0, "7 1")
    f("+2", "+2", 1, "3 0")
    f("+99", "+99", 1, "7 1")
    f("-5", "-5", 2, "0 1")
    f("*", "*", 2, "7 0")
    f("-*", "-*", 2, "0 0")
    v.Points["HERE"] = 4
    f(".here", ".HeRe", 0, "4 0")
    f(".none", ".none", 0, "- 2")
    f("null string matches next line", "//", 2, "3 0")
}

// arbFind is where pattern needle (with arbitrary character $) is in s:
// "column,length", or "fail".
func arbFind(s, needle string) string {
    r, _, ok := editor.PatFind(s, needle, "$", false)
    if !ok {
        return "fail"
    }
    return utils.Itoa(r.Col) + "," + utils.Itoa(r.N)
}

func TestArbchar(t *testing.T) {
    testkit.Ut(t)
    testkit.Check(t, "arb b$e", arbFind("abcdef", "b$e"), "2,4")
    testkit.Check(t, "arb $c", arbFind("abc", "$c"), "1,3")
    testkit.Check(t, "arb a$", arbFind("abc", "a$"), "1,1")
    testkit.Check(t, "arb x$", arbFind("abc", "x$"), "fail")
    testkit.Check(t, "arb a$b$c", arbFind("xaxbxc", "a$b$c"), "2,5")
    testkit.Check(t, "arb shortest", arbFind("abab", "a$b"), "1,2")
    testkit.Check(t, "arb $$", arbFind("abc", "b$$c"), "2,2")
}

func TestSetTargets(t *testing.T) {
    testkit.Ut(t)
    v := testview(t)
    _, ok := commands.SetCase(v, "m i")
    testkit.Check(t, "case m i", ok && v.CaseIgnore, true)
    _, ok = commands.SetCase(v, "u")
    testkit.Check(t, "case u keeps ignore", ok && v.CaseUpper && v.CaseIgnore, true)
    _, ok = commands.SetCase(v, "Mixed Respect")
    testkit.Check(t, "case mixed respect", ok && !v.CaseUpper && !v.CaseIgnore, true)
    _, ok = commands.SetCase(v, "x")
    testkit.Check(t, "case bad", testkit.LastMsg(v, ok), "Invalid operand: x")
    _, ok = commands.SetZone(v, "2 *")
    testkit.Check(t, "zone 2 *", fmt.Sprint(ok, v.ZoneL, v.ZoneR), "true 2 0")
    _, ok = commands.SetZone(v, "0 5")
    testkit.Check(t, "zone 0 5", testkit.LastMsg(v, ok), "Invalid operand: 0 5")
    _, ok = commands.SetZone(v, "5 2")
    testkit.Check(t, "zone 5 2", testkit.LastMsg(v, ok), "Invalid operand: 5 2")
    commands.SetArbchar(v, "on #")
    testkit.Check(t, "arb on #", fmt.Sprintf("%v %s", v.ArbOn, v.ArbChar), "true #")
    commands.SetArbchar(v, "OFF")
    testkit.Check(t, "arb off", fmt.Sprintf("%v %s", v.ArbOn, v.ArbChar), "false #")
    commands.SetArbchar(v, "%")
    testkit.Check(t, "arb %", v.ArbChar, "%")
    commands.SetWrap(v, "on")
    testkit.Check(t, "wrap on", v.Wrap, true)
    commands.SetWrap(v, "off")
    testkit.Check(t, "wrap off", v.Wrap, false)
    _, ok = commands.SetWrap(v, "maybe")
    testkit.Check(t, "wrap bad", testkit.LastMsg(v, ok), "Invalid operand: maybe")
    v.Cur = 2
    commands.SetPoint(v, ".a")
    testkit.Check(t, "point .a", v.Points["A"], 2)
    commands.SetPoint(v, ".A off")
    _, has := v.Points["A"]
    testkit.Check(t, "point .a off", has, false)
    _, ok = commands.SetPoint(v, ".a off")
    testkit.Check(t, "point .a off again", testkit.LastMsg(v, ok), "Named line not found: .a")
    commands.SetCommand(v, "wr on")
    testkit.Check(t, "set via SET", v.Wrap, true)
    _, ok = commands.SetCommand(v, "frob")
    testkit.Check(t, "bad SET option", testkit.LastMsg(v, ok), "Invalid SET option: frob")
}

// ranget is target s's range from line cur: "first-last stayline".
func ranget(v *editor.View, s string, cur int) string {
    v.Cur = cur
    t, ok := editor.TgtScan(utils.Scan(s))
    if !ok {
        return "ERROR " + editor.TgtError
    }
    r, ok := editor.TargetRange(v, t)
    if !ok {
        return "not found"
    }
    return fmt.Sprintf("%d-%d %d", r.First, r.Last, r.Stayline)
}

func TestTargetRanges(t *testing.T) {
    testkit.Ut(t)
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
        testkit.Check(t, c.desc, ranget(v, c.s, c.cur), c.want)
    }
}

func TestCountStay(t *testing.T) {
    testkit.Ut(t)
    v := testview(t)
    v.Cur = 1
    commands.CmdCount(v, "/o/")
    testkit.Check(t, "count o in 1 line", testkit.MsgOf(v), "2 occurrence(s) on 1 line(s)")
    testkit.Check(t, "count stay off moves", v.Cur, 1)
    commands.CmdCount(v, "/o/ *")
    testkit.Check(t, "count o *", testkit.MsgOf(v), "5 occurrence(s) on 3 line(s)")
    testkit.Check(t, "count * stay off -> End of File", v.Cur, 7)
    v.Stay = true
    v.Cur = 1
    commands.CmdCount(v, "/o/ *")
    testkit.Check(t, "count stay on", v.Cur, 1)
    // (the Icon test had "xoxx 3", which fails -- and a failed call in
    // Icon skips the check() it is an argument of)
    commands.CmdCount(v, "xox 3")
    testkit.Check(t, "count letter delimiter", testkit.MsgOf(v), "4 occurrence(s) on 2 line(s)")
    commands.CmdCount(v, "/the/ *")
    testkit.Check(t, "count case respect", testkit.MsgOf(v), "1 occurrence(s) on 1 line(s)")
    v.CaseIgnore = true
    commands.CmdCount(v, "/the/ *")
    testkit.Check(t, "count case ignore", testkit.MsgOf(v), "3 occurrence(s) on 3 line(s)")
    v.CaseIgnore = false
    _, ok := commands.CmdCount(v, "")
    testkit.Check(t, "count no string", testkit.LastMsg(v, ok), "Missing string")
    _, ok = commands.CmdCount(v, "/o/ /zzz/")
    testkit.Check(t, "count bad target", testkit.LastMsg(v, ok), "Target not found")
    _, ok = commands.CmdCount(v, "/o/ 3 x")
    testkit.Check(t, "count extra operand", testkit.LastMsg(v, ok), "Invalid operand: x")
    // SET STAY: a failed search with STAY OFF leaves End of File (Top of
    // File backward) current; STAY ON or WRAP ON do not move
    v.Stay = false
    v.Cur = 2
    commands.CmdLocate(v, "/zzz/")
    testkit.Check(t, "locate fail, stay off", v.Cur, 7)
    v.Cur = 2
    commands.CmdLocate(v, "-/zzz/")
    testkit.Check(t, "locate fail backward, stay off", v.Cur, 0)
    v.Stay = true
    v.Cur = 2
    commands.CmdLocate(v, "/zzz/")
    testkit.Check(t, "locate fail, stay on", v.Cur, 2)
    v.Stay = false
    v.Wrap = true
    v.Cur = 2
    commands.CmdLocate(v, "/zzz/")
    testkit.Check(t, "locate fail, wrap on", v.Cur, 2)
    v.Wrap = false
    v.Cur = 2
    commands.CmdLocate(v, ".nosuch")
    testkit.Check(t, "locate fail on a name does not move", v.Cur, 2)
    commands.CmdLocate(v, "sfoxs")
    testkit.Check(t, "locate sxyzzys", v.Cur, 6)
    commands.SetStay(v, "on")
    testkit.Check(t, "set stay", v.Stay, true)
}

func TestImplicitLocate(t *testing.T) {
    testkit.Ut(t)
    for _, s := range []string{"/abc/", ".name", "+3", "-2", ":5", "  /x/", "-*", "+/abc/", "3", "*",
        "~/abc/", "^/abc/", "\xAC/abc/", "\xC2\xAC/abc/"} {
        testkit.Check(t, "implicit LOCATE "+s, editor.TgtStarts(s), true)
    }
    for _, s := range []string{"!abc!", "sxyzzys", "next 2", "?", "=", "", "$x$"} {
        testkit.Check(t, "not implicit "+s, editor.TgtStarts(s), false)
    }
}
