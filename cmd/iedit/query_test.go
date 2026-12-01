package main

// Unit tests of HELP's entries, QUERY, EXTRACT and STATUS, RANGE,
// implicit SET, GET and PUT, the column commands, UPPERCAS, SHIFT and
// REPEAT -- ported from the Icon version's unit tests.

import (
    "fmt"
    "os"
    "strings"
    "testing"
    "unicode"
)

func helpHas(lines []string, name, sect string) string {
    if _, ok := helpEntry(lines, name, sect); ok {
        return "found"
    }
    return "missing"
}

func TestHelpEntries(t *testing.T) {
    ut(t)
    b, err := os.ReadFile("docs/iedit.help")
    if err != nil {
        t.Fatal(err)
    }
    lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
    for _, x := range commands {
        check(t, "help "+x.name, helpHas(lines, x.name, "COMMANDS"), "found")
    }
    // (HELP maps COLOUR, which is accepted too, to COLOR)
    for _, x := range setOptions {
        if !strings.Contains(x.name, "COLOUR") {
            check(t, "help SET "+x.name, helpHas(lines, x.name, "SET"), "found")
        }
    }
    for _, x := range queryItems {
        if !strings.Contains(x.name, "COLOUR") {
            check(t, "help QUERY "+x.name, helpHas(lines, x.name, "QUERY"), "found")
        }
    }
    for n := range prefixNamesTbl {
        check(t, "help PREFIX "+n, helpHas(lines, n, "PREFIX"), "found")
    }
    sec, _ := helpSection(lines, []string{"set", "options"})
    check(t, "help section title", sec[0], "SET OPTIONS")
    last := sec[len(sec)-1]
    check(t, "help section end", last != "" && unicode.IsUpper(rune(last[0])), false)
    _, ok := helpSection(lines, []string{"set"})
    check(t, "help section none", ok, false)
    e, _ := helpEntry(lines, "CC", "PREFIX")
    check(t, "help CC", e[0], "  C [n]  CC  /  M [n]  MM")
    e, _ = helpEntry(lines, "NULLS", "SET")
    check(t, "help NULLS", e[0][2:7], "IMAGE")
}

// fidScan is the file name fileidArg (stopping at stop) reads from s, then
// "|" and what is left; "failed" if it fails.
func fidScan(s, stop string) string {
    sc := scan(s)
    var r string
    var ok bool
    if stop == "" {
        r, ok = fileidArg(sc)
    } else {
        r, ok = fileidArgStop(sc, cs(stop))
    }
    if !ok {
        return "failed"
    }
    return r + "|" + sc.TabEnd()
}

func TestQuery(t *testing.T) {
    ut(t)
    home := os.Getenv("HOME")
    v := aview(t, []string{"one", "\ttwo", "three"})
    v.fd.lines[1].text = tabExpand(v, v.lt(2))
    v.fname = "/home/me/src/prog.tar.gz"
    v.cur = 2
    for _, c := range [][3]string{
        {"Q ZONE", "zone", "ZONE 1 *"},
        {"Q VERSION", "versi", "VERSION IEDIT " + ieditVersion()},
        {"Q VERS is VERSHIFT", "vers", "VERSHIFT 0"},
        {"Q Z", "z", "ZONE 1 *"},
        {"Q CASE", "case", "CASE MIXED RESPECT"},
        {"Q ARBCHAR", "arb", "ARBCHAR OFF $"},
        {"Q CURLINE", "curline", "CURLINE ON M"},
        {"Q LENGTH (tabs as in the file)", "length", "LENGTH 4"},
        {"Q FNAME", "fn", "FNAME prog.tar"},
        {"Q FTYPE", "ft", "FTYPE gz"},
        {"Q FMODE", "fm", "FMODE /home/me/src/"},
        {"Q STAY", "stay", "STAY OFF"},
        {"Q SPAN", "span", "SPAN OFF BLANK 2"},
        {"Q DISPLAY", "displ", "DISPLAY 0 0"},
        {"Q VERIFY", "v", "VERIFY OFF 1 *"},
        {"Q MSGLINE", "msgl", "MSGLINE ON 2 2"},
        {"Q LINEND", "linend", "LINEND ON #"},
        {"Q PF4", "pf4", "PF4 BEFORE TABKEY"},
    } {
        check(t, c[0], q(v, c[1]), c[2])
    }
    check(t, "Q LINE / SIZE", q(v, "line")+" "+q(v, "size"), "LINE 2 SIZE 3")
    check(t, "Q TOF / EOF", q(v, "tof")+" "+q(v, "eof"), "TOF OFF EOF OFF")
    check(t, "Q TABS", q(v, "tabs")[:15], "TABS 1 5 10 15 ")
    check(t, "homePath ~/x", homePath("~/x"), home+"/x")
    check(t, "homePath ~", homePath("~"), home)
    check(t, "homePath a~/x", homePath("a~/x"), "a~/x")
    check(t, "homePath ~user", homePath("~user/x"), "~user/x")
    for _, c := range [][4]string{
        {"fileid plain", "a b.txt", "", "a b.txt|"},
        {"fileid trailing blanks", "  a b  ", "", "a b|"},
        {"fileid stop", "a b 5", " ", "a| b 5"},
        {"fileid escaped blank", "a\\ b 5", " ", "a b| 5"},
        {"fileid escaped trailing blank", "a\\ ", "", "a |"},
        {"fileid double quotes", "\"a b (c)\" 5", "(", "a b (c)| 5"},
        {"fileid single quotes", "'it''s'", "", "it|'s'"},
        {"fileid escaped quote", "'it\\'s'", "", "it's|"},
        {"fileid escaped backslash", "a\\\\b", "", "a\\b|"},
        {"fileid unclosed", "'abc", "", "failed"},
        {"fileid ~/x", "~/x", "", home + "/x|"},
        {"fileid quoted ~/x", "'~/x'", "", "~/x|"},
        {"fileid escaped ~/x", "\\~/x", "", "~/x|"},
        {"fileid (", "a b(prof x", "(", "a b|(prof x"},
    } {
        check(t, c[0], fidScan(c[1], c[2]), c[3])
    }
    old := ring
    ring = []*View{v, aview(t, []string{"z"})}
    check(t, "Q RING: how many, then each file", strings.Count(q(v, "ring"), "Size=") == 2 &&
        strings.HasPrefix(q(v, "ring"), "2 file(s) in storage"), true)
    r, _ := queryGet(v, "ring")
    check(t, "EXTRACT RING: .1 how many", r.vals[0]+" "+itoa(len(r.vals)), "2 3")
    ring = old
    check(t, "Q CURSOR INSERT", q(v, "curs ins"), "CURSOR INSERT BAR BLINK")
    check(t, "Q CURSOR OVERTYPE", q(v, "cursor over"), "CURSOR OVERTYPE BLOCK STEADY")
    setCommand(v, "curs ins under")
    check(t, "SET CURSOR INSERT UNDERLINE", q(v, "curs ins")+" "+scrCursorSeq("INSERT"), "CURSOR INSERT UNDERLINE BLINK \x1b[3 q")
    setCommand(v, "cursor overtype bar steady")
    check(t, "SET CURSOR OVERTYPE BAR STEADY", scrCursorSeq("OVERTYPE"), "\x1b[6 q")
    _, ok := setCommand(v, "curs ins round")
    check(t, "SET CURSOR bad shape", lastMsg(v, ok), "Invalid operand: round")
    _, ok = setCommand(v, "curs ins")
    check(t, "SET CURSOR one word", lastMsg(v, ok), "Missing operand(s)")
    check(t, "Q CURSOR bad", q(v, "curs sideways"), "ERROR Invalid operand: sideways")
    setCommand(v, "curs ins bar")
    check(t, "SET CURSOR INSERT BAR (blinks)", scrCursorSeq("INSERT"), "\x1b[5 q")
    setCommand(v, "curs over block steady")
    check(t, "Q PF6", q(v, "pf6"), "PF6 ONLY ?")
    pf := q(v, "pf *")
    pf = pf[strings.Index(pf, "PF09"):]
    if i := strings.Index(pf, "|"); i >= 0 {
        pf = pf[:i]
    }
    check(t, "Q PF *", pf, "PF09 ONLY   = ")
    check(t, "Q COLOR MSGLINE", q(v, "color msgline"), "COLOR MSGLINE  RED NONE HIGH PS0")
    check(t, "Q REMOTE (no effect)", q(v, "remote"), "REMOTE ON")
    setCommand(v, "remote off")
    check(t, "Q REMOTE, in capitals", q(v, "remote"), "REMOTE OFF")
    check(t, "Q SCREEN", q(v, "scr"), "SCREEN SIZE 24")
    setPoint(v, ".here")
    check(t, "Q POINT", q(v, "point"), "POINT .HERE")
    check(t, "Q POINT *", q(v, "point *"), "POINT .HERE 2")
    synonyms = nil
    setSynonym(v, "EDIT 1 XEDIT")
    check(t, "Q SYNONYM *", q(v, "syn *"), "SYNONYM EDIT 1 XEDIT")
    check(t, "Q SYNONYM name", q(v, "syn e"), "SYNONYM EDIT 1 XEDIT")
    synonyms = nil
    check(t, "Q bad", q(v, "frob"), "ERROR Invalid QUERY operand: frob")
    check(t, "Q nothing", q(v, ""), "ERROR Missing operand(s)")
    // TARGET after a LOCATE
    v.cur = 0
    cmdLocate(v, "/ree/")
    check(t, "Q TARGET: the first and last character found", q(v, "target"), "TARGET 3 3 3 5")
    // EXTRACT
    v.msgs = nil
    cmdExtract(v, "/zone/size/")
    check(t, "EXTRACT", strings.Join(v.msgs, " / "), "zone.0=2 zone.1=1 zone.2=* / size.0=1 size.1=3")
    x, _ := extractValues(v, "/curline/")
    check(t, "extractValues", x[0].title+" "+x[0].vals[2], "CURLINE three")
    // STATUS
    stay := ""
    for _, l := range statusLines(v) {
        if strings.HasPrefix(l, "STAY") {
            stay = l
            break
        }
    }
    check(t, "STATUS has the settings", stay, "STAY OFF")
    v.msgs = nil
    cmdStatus(v, "")
    check(t, "STATUS puts them in the messages", len(v.msgs) == len(statusLines(v)), true)
    // MSG, EMSG, CMSG
    v.msgs = nil
    command(v, "MSG  two blanks", false, "")
    command(v, "MSG", false, "")
    command(v, "EMSG XYZ123I no alarm", false, "")
    check(t, "MSG, EMSG", strings.Join(v.msgs, "|"), " two blanks||XYZ123I no alarm")
    command(v, "CMSG change me", false, "")
    check(t, "CMSG", v.cmdtext, "change me")
    command(v, "CMSG", false, "")
    check(t, "CMSG clears", v.cmdtext, "")
}

func TestRange(t *testing.T) {
    ut(t)
    var l []string
    for i := 1; i <= 20; i++ {
        l = append(l, "line "+itoa(i))
    }
    v := aview(t, l)
    rng := func() string { return fmt.Sprintf("%d-%d", v.rangeLo, v.rangeHi) }
    setRange(v, ":5 :10")
    check(t, "RANGE :5 :10", rng(), "5-10")
    check(t, "current line outside the range -> Top of Range", v.cur, 4)
    check(t, "Top/End of Range lines", fmt.Sprint(tofl(v), eofl(v)), "4 11")
    check(t, "Top of Range text", tofText(v), "* * * Top of Range (Line=5) * * *")
    check(t, "End of Range text", eofText(v), "* * * End of Range (Line=10) * * *")
    check(t, "Q RANGE", q(v, "range"), "RANGE 5 10")
    check(t, ":n outside the range", findt(v, ":15", 6), "11 1")
    check(t, ":n inside", findt(v, ":7", 5), "7 0")
    check(t, "string search stays inside", findt(v, "/line 12/", 5), "- 2")
    check(t, "string search inside", findt(v, "/line 9/", 5), "9 0")
    v.cur = 5
    cmdBottom(v, "")
    check(t, "BOTTOM: the last line of the range", v.cur, 10)
    cmdTop(v, "")
    check(t, "TOP: Top of Range", v.cur, 4)
    cmdForward(v, "")
    check(t, "FORWARD stops at End of Range", v.cur, 11)
    cmdForward(v, "")
    check(t, "FORWARD wraps to the range's first line", v.cur, 5)
    v.cur = 5
    chg(v, "/line/LINE/ *")
    check(t, "CHANGE * stops at the range", v.lt(10)+" "+v.lt(11), "LINE 10 line 11")
    v.cur = 10
    cmdAdd(v, "2")
    check(t, "adding at the end of the range grows it", v.rangeHi, 12)
    v.cur = 5
    cmdDelete(v, "1")
    check(t, "deleting inside shrinks it", rng(), "5-11")
    v.cur = 1
    deleteLines(v, 1, 2)
    check(t, "deleting above moves it", rng(), "3-9")
    insertLines(v, 0, []string{"new"}, nil)
    check(t, "inserting above moves it", rng(), "4-10")
    setRange(v, "")
    check(t, "RANGE alone: the whole file", fmt.Sprint(v.rangeLo, eofl(v)), fmt.Sprint(0, v.nl()+1))
    setRange(v, ":1 *")
    check(t, "RANGE :1 *", v.rangeLo, 0)
    _, ok := setRange(v, ":3")
    check(t, "RANGE with one target", lastMsg(v, ok), "Missing operand(s)")
}

// Every SET option also works without the word SET (a built-in command
// with an overlapping abbreviation would win, so check none does).
func TestImplicitSet(t *testing.T) {
    ut(t)
    for _, c := range setOptions {
        // MACRO name is the command; the LSP, IGIT, SPELL
        // and JOURNAL commands take ON and OFF themselves (and CLIPBOARD
        // SET CLIPBOARD's operands), and FUZZY takes
        // EXCLUDE; CURSOR is a command, so SET CURSOR needs the
        // SET, and so does SET ALT (ALT is ALTER)
        switch c.name {
        case "MACRO", "LSP", "IGIT", "SPELL", "JOURNAL", "CLIPBOARD", "CURSOR", "FUZZY", "ALT":
            continue
        }
        verb := c.name[:c.min]
        r := "ok"
        if cmdLookup(verb) != nil {
            r = "shadowed by " + cmdLookup(verb).name
        }
        check(t, "SET "+c.name+" implicitly", r, "ok")
    }
    v := aview(t, []string{"a"})
    mode := clipMode
    t.Cleanup(func() { clipMode = mode })
    check(t, "CLIPBOARD takes SET CLIPBOARD's operands", cmdOK(v, "clipboard term", func() string { return q(v, "clipboard")[:18] }),
        "CLIPBOARD TERMINAL")
    check(t, "zone 1 *", cmdOK(v, "zone 2 *", func() string { return itoa(v.zoneL) }), "2")
    check(t, "set zone 1 *", cmdOK(v, "set zone 1 *", func() string { return itoa(v.zoneL) }), "1")
    check(t, "screen 2 (implicitly)", cmdOK(v, "verify 1 40", func() string { return itoa(v.verifyR) }), "40")
}

func TestGetPut(t *testing.T) {
    ut(t)
    d := t.TempDir() + "/"
    v := five(t)
    v.cur = 2
    cmdPut(v, "2")
    check(t, "PUT 2 to the buffer", fmt.Sprint(len(putBuffer), " ", putBuffer[0]), "2 2")
    check(t, "PUT: the last line put is current", v.cur, 3)
    v.cur = 5
    cmdGet(v, "")
    check(t, "GET the buffer", joined(v), "1|2|3|4|5|2|3")
    check(t, "GET: the last line got is current", v.cur, 7)
    v = aview(t, []string{"a", "b", "c"})
    cmdPutd(v, "2")
    check(t, "PUTD", joined(v)+" "+itoa(v.cur), "c 1")
    v.cur = 1
    cmdGet(v, "")
    check(t, "PUTD then GET moves lines", joined(v), "c|a|b")
    // to and from files
    v = aview(t, []string{"x", "y", "z"})
    cmdPut(v, "* "+d+"out.txt")
    cmdPut(v, "1 "+d+"out.txt")
    check(t, "PUT appends to a file", fileText(d+"out.txt"), "x\ny\nz\nz\n")
    v.cur = 1
    cmdPut(v, d+"one.txt")
    check(t, "PUT fileid (target 1)", fileText(d+"one.txt"), "x\n")
    w := aview(t, []string{"top"})
    cmdGet(w, d+"out.txt 2 2")
    check(t, "GET fileid first count", joined(w), "top|y|z")
    // names with blanks: in quotes, or the blanks escaped
    v = aview(t, []string{"x", "y"})
    cmdPut(v, "'"+d+"a b.txt'")
    check(t, "PUT 'name with blank'", fileText(d+"a b.txt"), "x\n")
    cmdPut(v, "2 "+d+"a b.txt")
    check(t, "PUT target name with blank", fileText(d+"a b.txt"), "x\nx\ny\n")
    v.cur = 1
    cmdPut(v, "\""+d+"c (d).txt\"")
    check(t, "PUT \"name\"", fileText(d+"c (d).txt"), "x\n")
    w = aview(t, []string{"top"})
    cmdGet(w, "\""+d+"a b.txt\" 2 1")
    check(t, "GET \"name\" first count", joined(w), "top|x")
    cmdGet(w, d+"a\\ b.txt 3")
    check(t, "GET name\\ with\\ blank first", joined(w), "top|x|y")
    _, ok := cmdPut(v, "'abc")
    check(t, "PUT unclosed quote", lastMsg(v, ok), "No closing quote in the file name")
    _, ok = cmdGet(w, "\"abc")
    check(t, "GET unclosed quote", lastMsg(w, ok), "No closing quote in the file name")
    _, ok = cmdSave(w, "'a' b", false)
    check(t, "SAVE junk after a quoted name", lastMsg(w, ok), "Invalid operand: b")
    _, ok = cmdGet(w, d+"nope")
    check(t, "GET missing file", strings.HasPrefix(lastMsg(w, ok), "File '"+d+"nope' not found"), true)
    // character sets: lines are kept as on disk
    os.WriteFile(d+"u.txt", []byte("caf\xC3\xA9\n"), 0o644)
    w = loadFile(d+"u.txt", false)
    w.cur = 1
    cmdPut(w, "1")
    v = aview(t, []string{"a"})
    v.codec = codecFor([]string{"caf\xE9"}) // (a Latin-1 file)
    cmdGet(v, "")
    check(t, "GET UTF-8 into a Latin-1 file", encodeLine(v.codec, v.lt(2)), "caf\xE9")
}

func TestColumnCommands(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abcdefghij"})
    for _, c := range []struct {
        s    string
        want int
    }{{":4", 4}, {"+2", 6}, {"-3", 3}, {"/h/", 8}, {"-/b/", 2}} {
        cmdClocate(v, c.s)
        check(t, "CLOCATE "+c.s, v.colptr, c.want)
    }
    _, ok := cmdClocate(v, "/zz/")
    check(t, "CLOCATE not found", lastMsg(v, ok), "Target not found")
    cmdClast(v, "")
    check(t, "CLAST", v.colptr, 10)
    cmdCfirst(v, "")
    check(t, "CFIRST", v.colptr, 1)
    v.colptr = 4
    cmdCinsert(v, "XY")
    check(t, "CINSERT", v.lt(1), "abcXYdefghij")
    cmdCreplace(v, "12")
    check(t, "CREPLACE", v.lt(1), "abc12defghij")
    cmdCdelete(v, "")
    check(t, "CDELETE", v.lt(1), "abc2defghij")
    cmdCdelete(v, ":7")
    check(t, "CDELETE :7 (columns 4-6)", v.lt(1), "abcfghij")
    cmdCappend(v, "!!")
    check(t, "CAPPEND", v.lt(1)+" "+itoa(v.colptr), "abcfghij!! 9")
    v.colptr = 2
    cmdCoverlay(v, "Z_ Q")
    check(t, "COVERLAY (blank keeps, _ blanks)", v.lt(1), "aZ fQhij!!")
    cmdOverlay(v, "1 3")
    check(t, "OVERLAY from the zone start", v.lt(1), "1Z3fQhij!!")
    cmdReplace(v, "new text")
    check(t, "REPLACE", v.lt(1), "new text")
    cmdReplace(v, "")
    check(t, "REPLACE with nothing", v.lt(1), "")
    v.cur = 0
    _, ok = cmdCinsert(v, "x")
    check(t, "on Top of File", lastMsg(v, ok), "The current line is Top or End of File")
    v = aview(t, []string{"abcdef"})
    v.trunc, v.colptr = 6, 1
    cmdCinsert(v, "XX")
    check(t, "CINSERT past TRUNC", v.lt(1)+" "+msgOf(v), "XXabcd Truncated")
}

func TestCaseShiftRepeat(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abc def", "ghi", "jkl"})
    cmdUppercas(v, "2")
    check(t, "UPPERCAS 2", joined(v), "ABC DEF|GHI|jkl")
    check(t, "UPPERCAS: STAY OFF -> last line", v.cur, 2)
    v.cur = 1
    v.zoneL = 5
    cmdLowercas(v, "*")
    check(t, "LOWERCAS * within the zone", joined(v), "ABC def|GHI|jkl")
    v = aview(t, []string{"  abc", "  def", "ghi"})
    cmdShift(v, "left 2 2")
    check(t, "SHIFT LEFT 2 2", joined(v), "abc|def|ghi")
    v.cur = 1
    cmdShift(v, "r 3")
    check(t, "SHIFT RIGHT 3", joined(v), "   abc|def|ghi")
    _, ok := cmdShift(v, "up")
    check(t, "SHIFT bad", lastMsg(v, ok), "Invalid operand: UP")
    // REPEAT: NEXT 1 and =, the count fixed at the start
    v = aview(t, repeatLines(6, "a"))
    v.fd.history = []string{"c/a/b/"}
    cmdChange(v, "/a/b/")
    cmdRepeat(v, "")
    check(t, "REPEAT: once, on the next line", joined(v), "b|b|a|a|a|a")
    check(t, "REPEAT leaves the last line done current", v.cur, 2)
    cmdRepeat(v, "3")
    check(t, "REPEAT 3 (a target: the two lines before it)", joined(v), "b|b|b|b|a|a")
    v.cur = 4
    cmdRepeat(v, "*")
    check(t, "REPEAT * (to the end)", joined(v), "b|b|b|b|b|b")
    v = aview(t, repeatLines(4, "x"))
    v.cur = 4
    v.fd.history = []string{"c/x/y/"}
    cmdChange(v, "/x/y/")
    cmdRepeat(v, "-3")
    check(t, "REPEAT -3 (UP 1 and =, twice)", joined(v), "x|y|y|y")
    // (a line number or string: up to the line before it)
    v = aview(t, repeatLines(6, "a"))
    v.fd.history = []string{"c/a/b/"}
    v.cur = 0
    cmdRepeat(v, ":4")
    check(t, "REPEAT :4 from Top of File", joined(v)+" "+itoa(v.cur), "b|b|b|a|a|a 3")
    cmdRepeat(v, "/a/")
    check(t, "REPEAT /a/ (the next line is the target)", joined(v)+" "+itoa(v.cur), "b|b|b|a|a|a 3")
    v = aview(t, []string{"a", "b", "c"})
    v.fd.history = []string{"c/a/z/"}
    _, ok = cmdRepeat(v, "2")
    check(t, "REPEAT stops when the command fails", lastMsg(v, ok), "No line(s) changed")
    v.fd.history = []string{"repeat 2", "="}
    _, ok = cmdRepeat(v, "")
    check(t, "REPEAT with nothing to repeat", lastMsg(v, ok), "No command to repeat")
}

// REPEAT with a target past End of File: repeated as far as End of File,
// which becomes current, with no message (XEDIT's behavior, checked on a real one).
func TestRepeatPastEOF(t *testing.T) {
    ut(t)
    v := aview(t, []string{"one", "two", "three"})
    command(v, ":1", false, "")
    command(v, "next", false, "")
    v.fd.history = []string{"repeat 10", "next", ":1"} // (as typed)
    v.msgs = nil
    _, ok := command(v, "repeat 10", false, "")
    check(t, "REPEAT 10 on a 3-line file", fmt.Sprint(ok, " ", v.cur == eofl(v), " ", len(v.msgs)), "true true 0")
}

// EXTRACT and QUERY answer by the name asked for: /COLOUR/ gives
// colour.0 ..., as a macro written with that spelling looks for.
func TestExtractColourName(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    for _, c := range []struct{ item, want string }{
        {"color idline", "color.0=4"}, {"colour idline", "colour.0=4"},
        {"syncolour keyword", "syncolour.0=1"}, {"syncolor keyword", "syncolor.0=1"},
    } {
        v.msgs = nil
        command(v, "extract /"+c.item+"/", false, "")
        check(t, "EXTRACT /"+c.item+"/", strings.HasPrefix(msgOf(v), c.want), true)
    }
    check(t, "QUERY COLOUR", strings.HasPrefix(q(v, "colour idline"), "COLOUR IDLINE"), true)
}
