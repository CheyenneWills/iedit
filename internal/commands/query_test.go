package commands_test

// Unit tests of HELP's entries, QUERY, EXTRACT and STATUS, RANGE,
// implicit SET, GET and PUT, the column commands, UPPERCAS, SHIFT and
// REPEAT -- ported from the Icon version's unit tests.

import (
    "fmt"
    "os"
    "strings"
    "testing"
    "unicode"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func helpHas(lines []string, name, sect string) string {
    if _, ok := commands.HelpEntry(lines, name, sect); ok {
        return "found"
    }
    return "missing"
}

func TestHelpEntries(t *testing.T) {
    testkit.Ut(t)
    b, err := os.ReadFile("docs/iedit.help")
    if err != nil {
        t.Fatal(err)
    }
    lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
    for _, x := range editor.Commands {
        testkit.Check(t, "help "+x.Name, helpHas(lines, x.Name, "COMMANDS"), "found")
    }
    // (HELP maps COLOUR, which is accepted too, to COLOR)
    for _, x := range editor.SetOptions {
        if !strings.Contains(x.Name, "COLOUR") {
            testkit.Check(t, "help SET "+x.Name, helpHas(lines, x.Name, "SET"), "found")
        }
    }
    for _, x := range commands.QueryItems {
        if !strings.Contains(x.Name, "COLOUR") {
            testkit.Check(t, "help QUERY "+x.Name, helpHas(lines, x.Name, "QUERY"), "found")
        }
    }
    for n := range commands.PrefixNamesTbl {
        testkit.Check(t, "help PREFIX "+n, helpHas(lines, n, "PREFIX"), "found")
    }
    sec, _ := commands.HelpSection(lines, []string{"set", "options"})
    testkit.Check(t, "help section title", sec[0], "SET OPTIONS")
    last := sec[len(sec)-1]
    testkit.Check(t, "help section end", last != "" && unicode.IsUpper(rune(last[0])), false)
    _, ok := commands.HelpSection(lines, []string{"set"})
    testkit.Check(t, "help section none", ok, false)
    e, _ := commands.HelpEntry(lines, "CC", "PREFIX")
    testkit.Check(t, "help CC", e[0], "  C [n]  CC  /  M [n]  MM")
    e, _ = commands.HelpEntry(lines, "NULLS", "SET")
    testkit.Check(t, "help NULLS", e[0][2:7], "IMAGE")
}

// fidScan is the file name fileidArg (stopping at stop) reads from s, then
// "|" and what is left; "failed" if it fails.
func fidScan(s, stop string) string {
    sc := utils.Scan(s)
    var r string
    var ok bool
    if stop == "" {
        r, ok = editor.FileidArg(sc)
    } else {
        r, ok = editor.FileidArgStop(sc, utils.Cs(stop))
    }
    if !ok {
        return "failed"
    }
    return r + "|" + sc.TabEnd()
}

func TestQuery(t *testing.T) {
    testkit.Ut(t)
    home := os.Getenv("HOME")
    v := testkit.Aview(t, []string{"one", "\ttwo", "three"})
    v.Fd.Lines[1].Text = editor.TabExpand(v, v.Lt(2))
    v.Fname = "/home/me/src/prog.tar.gz"
    v.Cur = 2
    for _, c := range [][3]string{
        {"Q ZONE", "zone", "ZONE 1 *"},
        {"Q VERSION", "versi", "VERSION IEDIT " + config.IeditVersion()},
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
        testkit.Check(t, c[0], testkit.Q(v, c[1]), c[2])
    }
    testkit.Check(t, "Q LINE / SIZE", testkit.Q(v, "line")+" "+testkit.Q(v, "size"), "LINE 2 SIZE 3")
    testkit.Check(t, "Q TOF / EOF", testkit.Q(v, "tof")+" "+testkit.Q(v, "eof"), "TOF OFF EOF OFF")
    testkit.Check(t, "Q TABS", testkit.Q(v, "tabs")[:15], "TABS 1 5 10 15 ")
    testkit.Check(t, "homePath ~/x", config.HomePath("~/x"), home+"/x")
    testkit.Check(t, "homePath ~", config.HomePath("~"), home)
    testkit.Check(t, "homePath a~/x", config.HomePath("a~/x"), "a~/x")
    testkit.Check(t, "homePath ~user", config.HomePath("~user/x"), "~user/x")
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
        testkit.Check(t, c[0], fidScan(c[1], c[2]), c[3])
    }
    old := editor.Ring
    editor.Ring = []*editor.View{v, testkit.Aview(t, []string{"z"})}
    testkit.Check(t, "Q RING: how many, then each file", strings.Count(testkit.Q(v, "ring"), "Size=") == 2 &&
        strings.HasPrefix(testkit.Q(v, "ring"), "2 file(s) in storage"), true)
    r, _ := commands.QueryGet(v, "ring")
    testkit.Check(t, "EXTRACT RING: .1 how many", r.Vals[0]+" "+utils.Itoa(len(r.Vals)), "2 3")
    editor.Ring = old
    testkit.Check(t, "Q CURSOR INSERT", testkit.Q(v, "curs ins"), "CURSOR INSERT BAR BLINK")
    testkit.Check(t, "Q CURSOR OVERTYPE", testkit.Q(v, "cursor over"), "CURSOR OVERTYPE BLOCK STEADY")
    commands.SetCommand(v, "curs ins under")
    testkit.Check(t, "SET CURSOR INSERT UNDERLINE", testkit.Q(v, "curs ins")+" "+screen.CursorSeq("INSERT"), "CURSOR INSERT UNDERLINE BLINK \x1b[3 q")
    commands.SetCommand(v, "cursor overtype bar steady")
    testkit.Check(t, "SET CURSOR OVERTYPE BAR STEADY", screen.CursorSeq("OVERTYPE"), "\x1b[6 q")
    _, ok := commands.SetCommand(v, "curs ins round")
    testkit.Check(t, "SET CURSOR bad shape", testkit.LastMsg(v, ok), "Invalid operand: round")
    _, ok = commands.SetCommand(v, "curs ins")
    testkit.Check(t, "SET CURSOR one word", testkit.LastMsg(v, ok), "Missing operand(s)")
    testkit.Check(t, "Q CURSOR bad", testkit.Q(v, "curs sideways"), "ERROR Invalid operand: sideways")
    commands.SetCommand(v, "curs ins bar")
    testkit.Check(t, "SET CURSOR INSERT BAR (blinks)", screen.CursorSeq("INSERT"), "\x1b[5 q")
    commands.SetCommand(v, "curs over block steady")
    testkit.Check(t, "Q PF6", testkit.Q(v, "pf6"), "PF6 ONLY ?")
    pf := testkit.Q(v, "pf *")
    pf = pf[strings.Index(pf, "PF09"):]
    if i := strings.Index(pf, "|"); i >= 0 {
        pf = pf[:i]
    }
    testkit.Check(t, "Q PF *", pf, "PF09 ONLY   = ")
    testkit.Check(t, "Q COLOR MSGLINE", testkit.Q(v, "color msgline"), "COLOR MSGLINE  RED NONE HIGH PS0")
    testkit.Check(t, "Q REMOTE (no effect)", testkit.Q(v, "remote"), "REMOTE ON")
    commands.SetCommand(v, "remote off")
    testkit.Check(t, "Q REMOTE, in capitals", testkit.Q(v, "remote"), "REMOTE OFF")
    testkit.Check(t, "Q SCREEN", testkit.Q(v, "scr"), "SCREEN SIZE 24")
    commands.SetPoint(v, ".here")
    testkit.Check(t, "Q POINT", testkit.Q(v, "point"), "POINT .HERE")
    testkit.Check(t, "Q POINT *", testkit.Q(v, "point *"), "POINT .HERE 2")
    editor.Synonyms = nil
    commands.SetSynonym(v, "EDIT 1 XEDIT")
    testkit.Check(t, "Q SYNONYM *", testkit.Q(v, "syn *"), "SYNONYM EDIT 1 XEDIT")
    testkit.Check(t, "Q SYNONYM name", testkit.Q(v, "syn e"), "SYNONYM EDIT 1 XEDIT")
    editor.Synonyms = nil
    testkit.Check(t, "Q bad", testkit.Q(v, "frob"), "ERROR Invalid QUERY operand: frob")
    testkit.Check(t, "Q nothing", testkit.Q(v, ""), "ERROR Missing operand(s)")
    // TARGET after a LOCATE
    v.Cur = 0
    commands.CmdLocate(v, "/ree/")
    testkit.Check(t, "Q TARGET: the first and last character found", testkit.Q(v, "target"), "TARGET 3 3 3 5")
    // EXTRACT
    v.Msgs = nil
    commands.CmdExtract(v, "/zone/size/")
    testkit.Check(t, "EXTRACT", strings.Join(v.Msgs, " / "), "zone.0=2 zone.1=1 zone.2=* / size.0=1 size.1=3")
    x, _ := commands.ExtractValues(v, "/curline/")
    testkit.Check(t, "extractValues", x[0].Title+" "+x[0].Vals[2], "CURLINE three")
    // STATUS
    stay := ""
    for _, l := range commands.StatusLines(v) {
        if strings.HasPrefix(l, "STAY") {
            stay = l
            break
        }
    }
    testkit.Check(t, "STATUS has the settings", stay, "STAY OFF")
    v.Msgs = nil
    commands.CmdStatus(v, "")
    testkit.Check(t, "STATUS puts them in the messages", len(v.Msgs) == len(commands.StatusLines(v)), true)
    // MSG, EMSG, CMSG
    v.Msgs = nil
    editor.Command(v, "MSG  two blanks", false, "")
    editor.Command(v, "MSG", false, "")
    editor.Command(v, "EMSG XYZ123I no alarm", false, "")
    testkit.Check(t, "MSG, EMSG", strings.Join(v.Msgs, "|"), " two blanks||XYZ123I no alarm")
    editor.Command(v, "CMSG change me", false, "")
    testkit.Check(t, "CMSG", v.Cmdtext, "change me")
    editor.Command(v, "CMSG", false, "")
    testkit.Check(t, "CMSG clears", v.Cmdtext, "")
}

func TestRange(t *testing.T) {
    testkit.Ut(t)
    var l []string
    for i := 1; i <= 20; i++ {
        l = append(l, "line "+utils.Itoa(i))
    }
    v := testkit.Aview(t, l)
    rng := func() string { return fmt.Sprintf("%d-%d", v.RangeLo, v.RangeHi) }
    commands.SetRange(v, ":5 :10")
    testkit.Check(t, "RANGE :5 :10", rng(), "5-10")
    testkit.Check(t, "current line outside the range -> Top of Range", v.Cur, 4)
    testkit.Check(t, "Top/End of Range lines", fmt.Sprint(editor.Tofl(v), editor.Eofl(v)), "4 11")
    testkit.Check(t, "Top of Range text", screen.TofText(v), "* * * Top of Range (Line=5) * * *")
    testkit.Check(t, "End of Range text", screen.EofText(v), "* * * End of Range (Line=10) * * *")
    testkit.Check(t, "Q RANGE", testkit.Q(v, "range"), "RANGE 5 10")
    testkit.Check(t, ":n outside the range", testkit.Findt(v, ":15", 6), "11 1")
    testkit.Check(t, ":n inside", testkit.Findt(v, ":7", 5), "7 0")
    testkit.Check(t, "string search stays inside", testkit.Findt(v, "/line 12/", 5), "- 2")
    testkit.Check(t, "string search inside", testkit.Findt(v, "/line 9/", 5), "9 0")
    v.Cur = 5
    commands.CmdBottom(v, "")
    testkit.Check(t, "BOTTOM: the last line of the range", v.Cur, 10)
    commands.CmdTop(v, "")
    testkit.Check(t, "TOP: Top of Range", v.Cur, 4)
    commands.CmdForward(v, "")
    testkit.Check(t, "FORWARD stops at End of Range", v.Cur, 11)
    commands.CmdForward(v, "")
    testkit.Check(t, "FORWARD wraps to the range's first line", v.Cur, 5)
    v.Cur = 5
    testkit.Chg(v, "/line/LINE/ *")
    testkit.Check(t, "CHANGE * stops at the range", v.Lt(10)+" "+v.Lt(11), "LINE 10 line 11")
    v.Cur = 10
    commands.CmdAdd(v, "2")
    testkit.Check(t, "adding at the end of the range grows it", v.RangeHi, 12)
    v.Cur = 5
    commands.CmdDelete(v, "1")
    testkit.Check(t, "deleting inside shrinks it", rng(), "5-11")
    v.Cur = 1
    editor.DeleteLines(v, 1, 2)
    testkit.Check(t, "deleting above moves it", rng(), "3-9")
    editor.InsertLines(v, 0, []string{"new"}, nil)
    testkit.Check(t, "inserting above moves it", rng(), "4-10")
    commands.SetRange(v, "")
    testkit.Check(t, "RANGE alone: the whole file", fmt.Sprint(v.RangeLo, editor.Eofl(v)), fmt.Sprint(0, v.Nl()+1))
    commands.SetRange(v, ":1 *")
    testkit.Check(t, "RANGE :1 *", v.RangeLo, 0)
    _, ok := commands.SetRange(v, ":3")
    testkit.Check(t, "RANGE with one target", testkit.LastMsg(v, ok), "Missing operand(s)")
}

// Every SET option also works without the word SET (a built-in command
// with an overlapping abbreviation would win, so check none does).
func TestImplicitSet(t *testing.T) {
    testkit.Ut(t)
    for _, c := range editor.SetOptions {
        // MACRO name is the command; the LSP, IGIT, SPELL
        // and JOURNAL commands take ON and OFF themselves (and CLIPBOARD
        // SET CLIPBOARD's operands), and FUZZY takes
        // EXCLUDE; CURSOR is a command, so SET CURSOR needs the
        // SET, and so does SET ALT (ALT is ALTER)
        switch c.Name {
        case "MACRO", "LSP", "IGIT", "SPELL", "JOURNAL", "CLIPBOARD", "CURSOR", "FUZZY", "ALT":
            continue
        }
        verb := c.Name[:c.Min]
        r := "ok"
        if editor.CmdLookup(verb) != nil {
            r = "shadowed by " + editor.CmdLookup(verb).Name
        }
        testkit.Check(t, "SET "+c.Name+" implicitly", r, "ok")
    }
    v := testkit.Aview(t, []string{"a"})
    mode := commands.ClipMode
    t.Cleanup(func() { commands.ClipMode = mode })
    testkit.Check(t, "CLIPBOARD takes SET CLIPBOARD's operands", testkit.CmdOK(v, "clipboard term", func() string { return testkit.Q(v, "clipboard")[:18] }),
        "CLIPBOARD TERMINAL")
    testkit.Check(t, "zone 1 *", testkit.CmdOK(v, "zone 2 *", func() string { return utils.Itoa(v.ZoneL) }), "2")
    testkit.Check(t, "set zone 1 *", testkit.CmdOK(v, "set zone 1 *", func() string { return utils.Itoa(v.ZoneL) }), "1")
    testkit.Check(t, "screen 2 (implicitly)", testkit.CmdOK(v, "verify 1 40", func() string { return utils.Itoa(v.VerifyR) }), "40")
}

func TestGetPut(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir() + "/"
    v := five(t)
    v.Cur = 2
    commands.CmdPut(v, "2")
    testkit.Check(t, "PUT 2 to the buffer", fmt.Sprint(len(commands.PutBuffer), " ", commands.PutBuffer[0]), "2 2")
    testkit.Check(t, "PUT: the last line put is current", v.Cur, 3)
    v.Cur = 5
    commands.CmdGet(v, "")
    testkit.Check(t, "GET the buffer", testkit.Joined(v), "1|2|3|4|5|2|3")
    testkit.Check(t, "GET: the last line got is current", v.Cur, 7)
    v = testkit.Aview(t, []string{"a", "b", "c"})
    commands.CmdPutd(v, "2")
    testkit.Check(t, "PUTD", testkit.Joined(v)+" "+utils.Itoa(v.Cur), "c 1")
    v.Cur = 1
    commands.CmdGet(v, "")
    testkit.Check(t, "PUTD then GET moves lines", testkit.Joined(v), "c|a|b")
    // to and from files
    v = testkit.Aview(t, []string{"x", "y", "z"})
    commands.CmdPut(v, "* "+d+"out.txt")
    commands.CmdPut(v, "1 "+d+"out.txt")
    testkit.Check(t, "PUT appends to a file", testkit.FileText(d+"out.txt"), "x\ny\nz\nz\n")
    v.Cur = 1
    commands.CmdPut(v, d+"one.txt")
    testkit.Check(t, "PUT fileid (target 1)", testkit.FileText(d+"one.txt"), "x\n")
    w := testkit.Aview(t, []string{"top"})
    commands.CmdGet(w, d+"out.txt 2 2")
    testkit.Check(t, "GET fileid first count", testkit.Joined(w), "top|y|z")
    // names with blanks: in quotes, or the blanks escaped
    v = testkit.Aview(t, []string{"x", "y"})
    commands.CmdPut(v, "'"+d+"a b.txt'")
    testkit.Check(t, "PUT 'name with blank'", testkit.FileText(d+"a b.txt"), "x\n")
    commands.CmdPut(v, "2 "+d+"a b.txt")
    testkit.Check(t, "PUT target name with blank", testkit.FileText(d+"a b.txt"), "x\nx\ny\n")
    v.Cur = 1
    commands.CmdPut(v, "\""+d+"c (d).txt\"")
    testkit.Check(t, "PUT \"name\"", testkit.FileText(d+"c (d).txt"), "x\n")
    w = testkit.Aview(t, []string{"top"})
    commands.CmdGet(w, "\""+d+"a b.txt\" 2 1")
    testkit.Check(t, "GET \"name\" first count", testkit.Joined(w), "top|x")
    commands.CmdGet(w, d+"a\\ b.txt 3")
    testkit.Check(t, "GET name\\ with\\ blank first", testkit.Joined(w), "top|x|y")
    _, ok := commands.CmdPut(v, "'abc")
    testkit.Check(t, "PUT unclosed quote", testkit.LastMsg(v, ok), "No closing quote in the file name")
    _, ok = commands.CmdGet(w, "\"abc")
    testkit.Check(t, "GET unclosed quote", testkit.LastMsg(w, ok), "No closing quote in the file name")
    _, ok = commands.CmdSave(w, "'a' b", false)
    testkit.Check(t, "SAVE junk after a quoted name", testkit.LastMsg(w, ok), "Invalid operand: b")
    _, ok = commands.CmdGet(w, d+"nope")
    testkit.Check(t, "GET missing file", strings.HasPrefix(testkit.LastMsg(w, ok), "File '"+d+"nope' not found"), true)
    // character sets: lines are kept as on disk
    os.WriteFile(d+"u.txt", []byte("caf\xC3\xA9\n"), 0o644)
    w = editor.LoadFile(d+"u.txt", false)
    w.Cur = 1
    commands.CmdPut(w, "1")
    v = testkit.Aview(t, []string{"a"})
    v.Codec = editor.CodecFor([]string{"caf\xE9"}) // (a Latin-1 file)
    commands.CmdGet(v, "")
    testkit.Check(t, "GET UTF-8 into a Latin-1 file", editor.EncodeLine(v.Codec, v.Lt(2)), "caf\xE9")
}

func TestColumnCommands(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abcdefghij"})
    for _, c := range []struct {
        s    string
        want int
    }{{":4", 4}, {"+2", 6}, {"-3", 3}, {"/h/", 8}, {"-/b/", 2}} {
        commands.CmdClocate(v, c.s)
        testkit.Check(t, "CLOCATE "+c.s, v.Colptr, c.want)
    }
    _, ok := commands.CmdClocate(v, "/zz/")
    testkit.Check(t, "CLOCATE not found", testkit.LastMsg(v, ok), "Target not found")
    commands.CmdClast(v, "")
    testkit.Check(t, "CLAST", v.Colptr, 10)
    commands.CmdCfirst(v, "")
    testkit.Check(t, "CFIRST", v.Colptr, 1)
    v.Colptr = 4
    commands.CmdCinsert(v, "XY")
    testkit.Check(t, "CINSERT", v.Lt(1), "abcXYdefghij")
    commands.CmdCreplace(v, "12")
    testkit.Check(t, "CREPLACE", v.Lt(1), "abc12defghij")
    commands.CmdCdelete(v, "")
    testkit.Check(t, "CDELETE", v.Lt(1), "abc2defghij")
    commands.CmdCdelete(v, ":7")
    testkit.Check(t, "CDELETE :7 (columns 4-6)", v.Lt(1), "abcfghij")
    commands.CmdCappend(v, "!!")
    testkit.Check(t, "CAPPEND", v.Lt(1)+" "+utils.Itoa(v.Colptr), "abcfghij!! 9")
    v.Colptr = 2
    commands.CmdCoverlay(v, "Z_ Q")
    testkit.Check(t, "COVERLAY (blank keeps, _ blanks)", v.Lt(1), "aZ fQhij!!")
    commands.CmdOverlay(v, "1 3")
    testkit.Check(t, "OVERLAY from the zone start", v.Lt(1), "1Z3fQhij!!")
    commands.CmdReplace(v, "new text")
    testkit.Check(t, "REPLACE", v.Lt(1), "new text")
    commands.CmdReplace(v, "")
    testkit.Check(t, "REPLACE with nothing", v.Lt(1), "")
    v.Cur = 0
    _, ok = commands.CmdCinsert(v, "x")
    testkit.Check(t, "on Top of File", testkit.LastMsg(v, ok), "The current line is Top or End of File")
    v = testkit.Aview(t, []string{"abcdef"})
    v.Trunc, v.Colptr = 6, 1
    commands.CmdCinsert(v, "XX")
    testkit.Check(t, "CINSERT past TRUNC", v.Lt(1)+" "+testkit.MsgOf(v), "XXabcd Truncated")
}

func TestCaseShiftRepeat(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc def", "ghi", "jkl"})
    commands.CmdUppercas(v, "2")
    testkit.Check(t, "UPPERCAS 2", testkit.Joined(v), "ABC DEF|GHI|jkl")
    testkit.Check(t, "UPPERCAS: STAY OFF -> last line", v.Cur, 2)
    v.Cur = 1
    v.ZoneL = 5
    commands.CmdLowercas(v, "*")
    testkit.Check(t, "LOWERCAS * within the zone", testkit.Joined(v), "ABC def|GHI|jkl")
    v = testkit.Aview(t, []string{"  abc", "  def", "ghi"})
    commands.CmdShift(v, "left 2 2")
    testkit.Check(t, "SHIFT LEFT 2 2", testkit.Joined(v), "abc|def|ghi")
    v.Cur = 1
    commands.CmdShift(v, "r 3")
    testkit.Check(t, "SHIFT RIGHT 3", testkit.Joined(v), "   abc|def|ghi")
    _, ok := commands.CmdShift(v, "up")
    testkit.Check(t, "SHIFT bad", testkit.LastMsg(v, ok), "Invalid operand: UP")
    // REPEAT: NEXT 1 and =, the count fixed at the start
    v = testkit.Aview(t, testkit.RepeatLines(6, "a"))
    v.Fd.History = []string{"c/a/b/"}
    commands.CmdChange(v, "/a/b/")
    commands.CmdRepeat(v, "")
    testkit.Check(t, "REPEAT: once, on the next line", testkit.Joined(v), "b|b|a|a|a|a")
    testkit.Check(t, "REPEAT leaves the last line done current", v.Cur, 2)
    commands.CmdRepeat(v, "3")
    testkit.Check(t, "REPEAT 3 (a target: the two lines before it)", testkit.Joined(v), "b|b|b|b|a|a")
    v.Cur = 4
    commands.CmdRepeat(v, "*")
    testkit.Check(t, "REPEAT * (to the end)", testkit.Joined(v), "b|b|b|b|b|b")
    v = testkit.Aview(t, testkit.RepeatLines(4, "x"))
    v.Cur = 4
    v.Fd.History = []string{"c/x/y/"}
    commands.CmdChange(v, "/x/y/")
    commands.CmdRepeat(v, "-3")
    testkit.Check(t, "REPEAT -3 (UP 1 and =, twice)", testkit.Joined(v), "x|y|y|y")
    // (a line number or string: up to the line before it)
    v = testkit.Aview(t, testkit.RepeatLines(6, "a"))
    v.Fd.History = []string{"c/a/b/"}
    v.Cur = 0
    commands.CmdRepeat(v, ":4")
    testkit.Check(t, "REPEAT :4 from Top of File", testkit.Joined(v)+" "+utils.Itoa(v.Cur), "b|b|b|a|a|a 3")
    commands.CmdRepeat(v, "/a/")
    testkit.Check(t, "REPEAT /a/ (the next line is the target)", testkit.Joined(v)+" "+utils.Itoa(v.Cur), "b|b|b|a|a|a 3")
    v = testkit.Aview(t, []string{"a", "b", "c"})
    v.Fd.History = []string{"c/a/z/"}
    _, ok = commands.CmdRepeat(v, "2")
    testkit.Check(t, "REPEAT stops when the command fails", testkit.LastMsg(v, ok), "No line(s) changed")
    v.Fd.History = []string{"repeat 2", "="}
    _, ok = commands.CmdRepeat(v, "")
    testkit.Check(t, "REPEAT with nothing to repeat", testkit.LastMsg(v, ok), "No command to repeat")
}

// REPEAT with a target past End of File: repeated as far as End of File,
// which becomes current, with no message (XEDIT's behavior, checked on a real one).
func TestRepeatPastEOF(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"one", "two", "three"})
    editor.Command(v, ":1", false, "")
    editor.Command(v, "next", false, "")
    v.Fd.History = []string{"repeat 10", "next", ":1"} // (as typed)
    v.Msgs = nil
    _, ok := editor.Command(v, "repeat 10", false, "")
    testkit.Check(t, "REPEAT 10 on a 3-line file", fmt.Sprint(ok, " ", v.Cur == editor.Eofl(v), " ", len(v.Msgs)), "true true 0")
}

// EXTRACT and QUERY answer by the name asked for: /COLOUR/ gives
// colour.0 ..., as a macro written with that spelling looks for.
func TestExtractColourName(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    for _, c := range []struct{ item, want string }{
        {"color idline", "color.0=4"}, {"colour idline", "colour.0=4"},
        {"syncolour keyword", "syncolour.0=1"}, {"syncolor keyword", "syncolor.0=1"},
    } {
        v.Msgs = nil
        editor.Command(v, "extract /"+c.item+"/", false, "")
        testkit.Check(t, "EXTRACT /"+c.item+"/", strings.HasPrefix(testkit.MsgOf(v), c.want), true)
    }
    testkit.Check(t, "QUERY COLOUR", strings.HasPrefix(testkit.Q(v, "colour idline"), "COLOUR IDLINE"), true)
}
