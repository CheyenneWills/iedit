package commands_test

import (
    "fmt"
    "strings"
    "testing"
    "time"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/fuzzy"
    "iedit/internal/git"
    "iedit/internal/lsp"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// Operands the code review found taken wrongly: each is refused, or
// taken as written.
func TestReviewOperands(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    for _, c := range []struct{ cmd, want string }{
        {"set prefix off bogus", "false Invalid operand: off bogus"},
        {"set mask define ", "true "},
        {"set key c-e command/top", "false Invalid operand: command/top"},
        {"set back on .b", "false Invalid SET option: back"},
        {"set backu on .b", "true "},
        {"left *", "false Invalid operand: *"},
        {"right *", "false Invalid operand: *"},
        {"rgtleft *", "false Invalid operand: *"},
        {"set synonym off ", "true "},
    } {
        v.Msgs = nil
        _, ok := editor.Command(v, c.cmd, false, "")
        got := "false "
        if ok {
            got = "true "
        }
        if len(v.Msgs) > 0 {
            got += v.Msgs[len(v.Msgs)-1]
        }
        testkit.Check(t, c.cmd, got, c.want)
    }
    testkit.Check(t, "SYNONYM OFF with a blank after", v.SynonymOff, true)
    testkit.Check(t, "BACKU is BACKUP", testkit.Q(v, "backup"), "BACKUP ON .b")
}

// SHOWKEY says what a key press does: a command given a key with a
// function of its own is what it runs.
func TestKeyMeaningCommandFirst(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    testkit.Bc(v, "set key c-e command top")
    testkit.Check(t, "C-E", commands.KeyMeaning(v, "C-E"), "command top")
}

// A heading's closing #s go only after a blank.
func TestMdHeadingHash(t *testing.T) {
    for _, c := range [][2]string{{"## C#", "C#"}, {"## Title ##", "Title"}, {"# #", ""}} {
        _, h, _ := syntax.MdHeading(c[0])
        testkit.Check(t, c[0], h, c[1])
    }
}

// BACKU without SET is SET BACKUP (BACK is BACKWARD).
func TestImplicitBackup(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    testkit.Bc(v, "backu on .x")
    testkit.Check(t, "BACKU on", testkit.Q(v, "backup"), "BACKUP ON .x")
}

// Power typing on the end-of-file line adds after the last line and
// leaves the current line on the last line added.
func TestPowerAddAtEnd(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b"})
    v.Cur = editor.Eofl(v)
    editor.PowerAdd(v, "one two", 80)
    testkit.Check(t, "lines", v.Nl(), 3)
    testkit.Check(t, "current line", v.Cur, 3)
}

// SET SCREEN DEFINE with the terminal made too small for it: the screens
// one above the other for now, the definition kept for the terminal made
// large again.
func TestScreenDefineKeptSmall(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    editor.Ring = []*editor.View{v}
    rows, cols := editor.Scr.Rows, editor.Scr.Cols
    t.Cleanup(func() { editor.Ring = nil; editor.Screens = nil; editor.Scr.Rows, editor.Scr.Cols = rows, cols })
    editor.Scr.Rows, editor.Scr.Cols = 24, 80
    screen.ScreensInit(v)
    testkit.Bc(v, "set screen define 16 40 1 1 16 40 1 41")
    editor.Scr.Rows, editor.Scr.Cols = 12, 60
    screen.ScreensGeometry()
    testkit.Check(t, "too small: one above the other", editor.Screens[1].Top > 1 && editor.Screens[1].Left == 1, true)
    editor.Scr.Rows, editor.Scr.Cols = 24, 80
    screen.ScreensGeometry()
    testkit.Check(t, "large again: as defined", testkit.Q(v, "screen")+" "+utils.Itoa(editor.Screens[1].Left), "SCREEN DEFINE 16 40 1 1 16 40 1 41 41")
}

// __strong__ only outside a word: my__var__name is left as it is.
func TestMdStrongInWord(t *testing.T) {
    for _, c := range [][2]string{{"my__var__name", "my__var__name"}, {"a __b__ c", "a b c"},
        {"**x** and __y__.", "x and y."}} {
        testkit.Check(t, c[0], syntax.MdInline(c[0]), c[1])
    }
}

// A table's columns line up with characters that are not ASCII in them.
func TestMdTableUTF8(t *testing.T) {
    out := syntax.MdTable([]string{"| né | x |", "| ab | y |"}, 72)
    testkit.Check(t, "rows", len(out), 2)
    testkit.Check(t, "lined up", syntax.MdVisLen(out[0]), syntax.MdVisLen(out[1]))
}

// A dropped file's name shown with its control characters, C1 too, as ?.
func TestUtf8FitTailC1(t *testing.T) {
    testkit.Check(t, "C1", screen.Utf8FitTail("a\u009bb\x01", 4), "a?b?")
}

// IEDIT f (READONLY): the file read-only before its profile runs (the
// profile's change refused), a closing parenthesis allowed; a file its
// profile opens is not read-only.
func TestIeditReadonlyProfile(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    t.Setenv("HOME", d)
    testkit.WriteFile(t, d+"/one.txt", "a\n")
    testkit.WriteFile(t, d+"/two.txt", "b\n")
    testkit.WriteFile(t, d+"/p.iedit", "input added\n")
    v := editor.LoadFile(d+"/one.txt", false)
    editor.Ring = []*editor.View{v}
    t.Cleanup(func() { editor.Ring, screen.RingSwitch, screen.RingSwitchPos, editor.Screens = nil, nil, nil, nil })
    _, ok := editor.Command(v, "iedit two.txt (readonly profile p.iedit)", false, "")
    testkit.Check(t, "opened", ok && screen.RingSwitch != nil, true)
    testkit.Check(t, "read-only, the profile's INPUT refused", screen.RingSwitch.Fd.Readonly && screen.RingSwitch.Nl() == 1, true)
    testkit.Check(t, "next not read-only", commands.RoOpen, false)
}

// TABSIN OFF: byte FF is a character -- LENGTH counts it, and joining
// lines keeps it.
func TestTabsinOffFF(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"ab", "cd"})
    testkit.Bc(v, "set tabsin off")
    editor.ReplaceLine(v, 2, "\xFFcd")
    v.Cur = 2
    testkit.Check(t, "LENGTH", testkit.Q(v, "length"), "LENGTH 3")
    editor.JoinAt(v, 1, 3)
    testkit.Check(t, "joined", v.Lt(1), "ab\xFFcd")
}

// A STREAM block that ends at column 0 has the whole of its last line:
// text moved into that line is moved into the block, refused.
func TestBlockDestStreamToEnd(t *testing.T) {
    _, ok := commands.BlockDest([4]int{1, 3, 2, 0}, "STREAM", []int{2, 4}, 1)
    testkit.Check(t, "into the last line", ok, false)
    d, ok := commands.BlockDest([4]int{1, 3, 2, 0}, "STREAM", []int{3, 4}, 1)
    testkit.Check(t, "after it", fmt.Sprint(ok, d), "true [2 4]")
}

// Classes by name in a regular expression's set: [[:digit:]].
func TestRePatPosixClass(t *testing.T) {
    re, ok := editor.RePat(editor.TgtCodec, "a[[:digit:]x]+b", false)
    testkit.Check(t, "compiles", ok, true)
    if ok {
        testkit.Check(t, "matches", re.MatchString("a1x2b"), true)
        testkit.Check(t, "not a letter", re.MatchString("ayb"), false)
    }
    re, ok = editor.RePat(editor.TgtCodec, "[[]", false)
    testkit.Check(t, "a [ in a set still itself", ok && re.MatchString("["), true)
}

// SHOWMATCH goes on past an empty match: `a*` shows the aaa further on.
func TestShowmatchEmptyMatch(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"xxaaa"})
    testkit.Bc(v, "set showmatch `a+|q*`")
    rs := syntax.MatchRuns(v, 1, 1, 5)
    testkit.Check(t, "runs", len(rs) > 0, true)
}

// Prefix M with F on the line itself, or P on the line before it:
// nothing moves, the file not changed; to another place it moves.
func TestPrefixMoveOntoItself(t *testing.T) {
    testkit.Ut(t)
    v := five(t)
    testkit.Pfx(v, testkit.Pin{L: 3, Text: "m", Shadow: false}, testkit.Pin{L: 3, Text: "f", Shadow: false})
    testkit.Pfx(v, testkit.Pin{L: 3, Text: "m", Shadow: false}, testkit.Pin{L: 2, Text: "f", Shadow: false})
    testkit.Check(t, "unchanged", strings.Join(editor.LineTexts(v, 1, 5), "")+" "+utils.Itoa(v.Fd.Alt), "12345 0")
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "m", Shadow: false}, testkit.Pin{L: 3, Text: "f", Shadow: false})
    testkit.Check(t, "moved", strings.Join(editor.LineTexts(v, 1, 5), "")+" "+utils.Itoa(v.Fd.Alt), "23145 1")
}

// COMPRESS on a line with a tab already: the columns as shown.
func TestCompressWithTab(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    testkit.Bc(v, "set tabs 9 17")
    editor.ReplaceLine(v, 1, "\tab      x")
    v.Cur = 1
    testkit.Bc(v, "compress 1")
    testkit.Check(t, "compressed", editor.TabCompress(v.Lt(1)), "\tab\tx")
}

// SOS TABF n with SET INDENT, whose levels go on: no farther than
// MAX_COLUMN, at once (it counted n steps, the column overflowing).
func TestTabfIndentFar(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc"})
    v.Fd.Indent = 4
    v.Cur = 1
    st := time.Now()
    r := testkit.Bc(v, "sos tabf 999999999999", 1, 1)
    testkit.Check(t, "quick", time.Since(st) < 2*time.Second, true)
    testkit.Check(t, "no error", strings.HasPrefix(r, "ERROR"), false)
}

// Changes journaled, JOURNAL OFF (the journal removed), then ON with no
// change between: the new journal still has the earlier changes.
func TestJournalOffOnKeepsChanges(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    name := d + "/f.txt"
    testkit.WriteFile(t, name, "one\ntwo\n")
    v := editor.LoadFile(name, false)
    testkit.Step(v, func() { editor.ReplaceLine(v, 1, "ONE") })
    v.Fd.Alt++
    editor.JournalFlush(v)
    editor.Command(v, "journal off", false, "")
    editor.Command(v, "journal on", false, "")
    testkit.Step(v, func() { editor.ReplaceLine(v, 2, "TWO") })
    editor.JournalFlush(v)
    if v.Fd.Journal.File != nil {
        v.Fd.Journal.File.Close()
    }
    w := editor.LoadFile(name, false)
    editor.Command(w, "journal recover", false, "")
    testkit.Check(t, "both changes", strings.Join(editor.LineTexts(w, 1, 2), "|"), "ONE|TWO")
}

// JOURNAL RECOVER stops at a damaged entry (a line that is not there),
// the changes before it made.
func TestJournalRecoverDamaged(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    name := d + "/f.txt"
    testkit.WriteFile(t, name, "one\ntwo\n")
    v := editor.LoadFile(name, false)
    j, _ := editor.JournalOf(v)
    j.Recover = d + "/old"
    testkit.WriteFile(t, j.Recover, "IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nR 1\nONE\nR 9\nbad\nR 2\nTWO\n")
    editor.Command(v, "journal recover", false, "")
    testkit.Check(t, "first made, stopped at the bad one", strings.Join(editor.LineTexts(v, 1, 2), "|"), "ONE|two")
    testkit.Check(t, "message", testkit.HasMsg(v.Msgs, "1 change(s) recovered"), true)
}

// A name ..foo is inside the directory, .. and ../x outside.
func TestRelOutside(t *testing.T) {
    for _, c := range []struct {
        r    string
        want bool
    }{{"..foo", false}, {"..", true}, {"../x", true}, {"a/..b", false}} {
        testkit.Check(t, c.r, utils.RelOutside(c.r), c.want)
    }
}

// A profile line of REXX strings: 'a' 'b' is "a b", 'it”s' is it's.
func TestProfileCommandRexx(t *testing.T) {
    for _, c := range [][2]string{
        {"'SET PF1' 'foo'", "SET PF1 foo"}, {"'set linend on ;';", "set linend on ;"},
        {"'msg it''s'", "msg it's"}, {"\"top\"", "top"}, {"set pf1 'x'", "set pf1 'x'"},
        {"'unclosed", "'unclosed"}, {"SET LINEND ON ;", "SET LINEND ON ;"},
    } {
        got, _ := macro.ProfileCommand(c[0])
        testkit.Check(t, c[0], got, c[1])
    }
}

// RELOAD of a file that has byte FF in it now: a character (TABSIN OFF),
// as when it is first read, not a tab's filler dropped.
func TestReloadFF(t *testing.T) {
    testkit.Ut(t)
    name := t.TempDir() + "/f.txt"
    testkit.WriteFile(t, name, "caf\xe9\n")
    v := editor.LoadFile(name, false)
    testkit.WriteFile(t, name, "a\xffb\n")
    editor.Command(v, "reload", false, "")
    testkit.Check(t, "TABSIN OFF, the byte kept", fmt.Sprint(v.Fd.Tabsin, " ", len(v.Lt(1))), "0 3")
}

// JSON nested deeper than jsonMaxDepth is refused (not a stack overflow).
func TestJsonDepth(t *testing.T) {
    _, ok := utils.JsonDecode(strings.Repeat("[", 100000) + strings.Repeat("]", 100000))
    testkit.Check(t, "too deep", ok, false)
    _, ok = utils.JsonDecode(strings.Repeat("[", 50) + strings.Repeat("]", 50))
    testkit.Check(t, "50 deep", ok, true)
}

// A snippet's placeholders in placeholders: ${1:f(${2:x})} is f(x).
func TestLspSnippetNested(t *testing.T) {
    for _, c := range [][2]string{
        {"call(${1:f(${2:x})})$0", "call(f(x))"}, {"${1:a\\}b}", "a}b"},
        {"if ${1:cond} {\n\t$0\n}", "if cond {\n\t\n}"},
    } {
        got, _ := lsp.Snippet(c[0])
        testkit.Check(t, c[0], got, c[1])
    }
    testkit.Check(t, "capability false", lsp.Has(utils.JBool(false)), false)
    testkit.Check(t, "capability given", lsp.Has(utils.JObj{}), true)
}

// An extend file with errors adds no keywords to the syntax it extends
// (they are shared: they were added as it was read).
func TestSynExtendFailedKeepsKeywords(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/ini.syn", "syntax INI\nextensions ini\nkeywords BUILTIN true\n"+
        "state INIT\n   span(letters) => keywords\n")
    testkit.WriteFile(t, d+"/zbad.syn", "extend INI\nkeywords BUILTIN bogusword\nstate INIT\n   nosuchthing( => X\n")
    useSyntax(t, d)
    testkit.Check(t, "the bad one said so", len(syntax.Errors) > 0, true)
    for _, x := range syntax.Syntaxes {
        if x.Name == "INI" {
            _, has := x.Kw.Words["bogusword"]
            testkit.Check(t, "not added", has, false)
            _, has = x.Kw.Words["true"]
            testkit.Check(t, "its own kept", has, true)
        }
    }
}

// QUERY MEMORY: ON for a file only in memory.
func TestQueryMemory(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    testkit.Check(t, "on disk", testkit.Q(v, "memory"), "MEMORY OFF")
    v.Fd.Memory = true
    testkit.Check(t, "in memory", testkit.Q(v, "mem"), "MEMORY ON")
}

// EXTRACT /SYNCOLOR class/ gives the color's parts apart, as COLOR does;
// QUERY the line.  CTLCHAR c gives a background as SET CTLCHAR takes it.
func TestSyncolorCtlcharExtract(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    t.Cleanup(func() { delete(editor.Syncolors, "MINE") })
    testkit.Bc(v, "set syncolor mine red underline high")
    r, _ := commands.QueryGet(v, "syncolor mine")
    testkit.Check(t, "values", strings.Join(r.Vals, "|"), "RED|UNDERLINE|HIGH")
    testkit.Check(t, "QUERY", testkit.Q(v, "syncolor mine"), "SYNCOLOR MINE     RED UNDERLINE HIGH")
    r, _ = commands.QueryGet(v, "syncolor nosuch")
    testkit.Check(t, "none", strings.Join(r.Vals, "|")+" "+testkit.Q(v, "syncolor nosuch"), "OFF SYNCOLOR NOSUCH OFF")
    testkit.Bc(v, "set ctlchar ! escape")
    testkit.Bc(v, "set ctlchar % protect red on blue")
    r, _ = commands.QueryGet(v, "ctlchar %")
    testkit.Check(t, "CTLCHAR c", strings.Join(r.Vals, "|"), "PROTECT|RED ON BLUE|NONE|NOHIGH|PS0")
}

// QUERY SYNONYM *: a synonym's LINEND character with it.
func TestSynonymStarLinend(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    t.Cleanup(func() { editor.Synonyms = nil })
    editor.Synonyms = nil
    testkit.Bc(v, "set synonym linend ! tt top!down 1")
    testkit.Bc(v, "set synonym bb bottom")
    r, _ := commands.QueryGet(v, "synonym *")
    testkit.Check(t, "lines", strings.Join(r.Vals, "|"), "BB 2 bottom|TT 2 LINEND ! top!down 1")
}

// STATUS has every SET option (but spellings of others, KEYDEF -- KEY *
// has those -- and PENDING, which is not a setting).
func TestStatusEverySetting(t *testing.T) {
    testkit.Ut(t)
    in := map[string]bool{}
    for _, s := range commands.StatusItems {
        in[strings.Fields(s)[0]] = true
    }
    for _, c := range editor.SetOptions {
        switch c.Name {
        case "COLOUR", "SYNCOLOUR", "KEYDEF", "PENDING":
            continue
        }
        testkit.Check(t, "STATUS has "+c.Name, in[c.Name], true)
    }
}

// DELETE BLOCK of a line block: RECOVER brings the lines back.
func TestDeleteBlockRecover(t *testing.T) {
    testkit.Ut(t)
    editor.RecoverBuf = nil
    v := five(t)
    v.Cur = 2
    commands.CmdMark(v, "line 2") // (lines 2 and 3)
    testkit.Bc(v, "delete block")
    testkit.Check(t, "deleted", strings.Join(editor.LineTexts(v, 1, v.Nl()), ""), "145")
    v.Cur = 2
    testkit.Bc(v, "recover 2")
    testkit.Check(t, "recovered", strings.Join(editor.LineTexts(v, 1, v.Nl()), ""), "12345")
    // (MOVE BLOCK moves the lines: nothing for RECOVER)
    editor.RecoverBuf = nil
    v.Cur = 1
    commands.CmdMark(v, "line 1")
    v.Cur = 4
    testkit.Bc(v, "move block")
    testkit.Check(t, "MOVE BLOCK", fmt.Sprint(strings.Join(editor.LineTexts(v, 1, v.Nl()), ""), " ", len(editor.RecoverBuf)), "23415 0")
}

// MERGE with SCOPE DISPLAY: the lines shown, onto those shown (lines
// excluded neither merged nor merged onto); RECOVER gives them back in
// order.
func TestMergeScope(t *testing.T) {
    testkit.Ut(t)
    editor.RecoverBuf = nil
    v := testkit.Aview(t, []string{"a", "xx", "b", "    1", "xx", "    2"})
    v.Ln(2).Sel, v.Ln(5).Sel = 1, 1
    testkit.Bc(v, "set display 0 0")
    testkit.Bc(v, "set scope display")
    v.Cur = 1
    // shown: a b (1 3), onto 1 2 (4 6)
    v.Msgs = nil
    testkit.Bc(v, "merge 2 :4")
    testkit.Check(t, "merged", strings.Join(editor.LineTexts(v, 1, v.Nl()), "|"), "xx|a   1|xx|b   2")
    v.Cur = 1
    testkit.Bc(v, "recover 2")
    testkit.Check(t, "recovered in order", strings.Join(editor.LineTexts(v, 1, 2), "|"), "a|b")
}

// F01 and PF01 (as QUERY PF writes them) are F1; S-F05 is S-F5.
func TestKeyLeadingZero(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    for _, c := range [][2]string{{"F01", "F1"}, {"PF01", "F1"}, {"pf13", "S-F1"}, {"S-F05", "S-F5"}} {
        _, ok := editor.Command(v, "set key "+c[0]+" command top", false, "")
        testkit.Check(t, c[0], fmt.Sprint(ok, " ", testkit.Q(v, "key "+c[1])), "true KEY "+c[1]+" COMMAND top")
    }
}

// PRESERVE and RESTORE: SHOWMATCH and SPELL with the others.
func TestPreserveSpellShowmatch(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    testkit.Bc(v, "set showmatch /a/")
    v.Spell, v.SpellLang = "ALL", "de"
    testkit.Bc(v, "preserve")
    testkit.Bc(v, "set showmatch off")
    v.Spell, v.SpellLang = "", ""
    testkit.Bc(v, "restore")
    testkit.Check(t, "restored", fmt.Sprint(v.Showmatch != nil, " ", v.Spell, " ", v.SpellLang), "true ALL de")
}

// IGIT NEXT and PREV with SCOPE DISPLAY: to the hunks' lines shown, past
// a hunk wholly hidden.
func TestGitGotoScope(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"1", "2", "3", "4", "5", "6", "7", "8"})
    for _, l := range []int{3, 4, 6} {
        v.Ln(l).Sel = 1
    }
    testkit.Bc(v, "set display 0 0")
    testkit.Bc(v, "set scope display")
    g := &editor.GitInfo{Hunks: [][4]int{{3, 2, 3, 2}, {6, 1, 6, 1}, {7, 2, 7, 2}}}
    v.Cur = 1
    git.Goto(v, g, 1)
    testkit.Check(t, "NEXT past hidden hunks", v.Cur, 7)
    v.Cur = 8
    git.Goto(v, g, -1)
    testkit.Check(t, "PREV", v.Cur, 7)
    v.Cur = 7
    _, ok := git.Goto(v, g, -1)
    testkit.Check(t, "PREV: none shown", fmt.Sprint(ok, " ", v.Cur), "false 7")
    testkit.Bc(v, "set scope all")
    v.Cur = 1
    git.Goto(v, g, 1)
    testkit.Check(t, "SCOPE ALL", v.Cur, 3)
}

// CDELETE across lines (STREAM ON) with SCOPE DISPLAY: the lines not
// shown are kept, after the joined line (XEDIT's behavior, checked on a
// real one).
func TestCdeleteScope(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc", "hid", "q", "hid2", "Xyz"})
    v.Ln(2).Sel, v.Ln(4).Sel = 1, 1
    testkit.Bc(v, "set display 0 0")
    testkit.Bc(v, "set scope display")
    testkit.Bc(v, "set stream on")
    v.Cur, v.Colptr = 1, 2
    testkit.Bc(v, "cdelete /y/")
    testkit.Check(t, "joined, hidden kept", fmt.Sprint(testkit.Joined(v), " ", v.Msgs), "ayz|hid|hid2 [2 line(s) deleted]")
}

// CLOCATE with SCOPE DISPLAY finds nothing in a line not shown: past one
// (STREAM ON), and not in the current line when it is one.
func TestClocateScope(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc", "hid y", "q y"})
    v.Ln(2).Sel = 1
    testkit.Bc(v, "set display 0 0")
    testkit.Bc(v, "set scope display")
    v.Cur, v.Colptr = 1, 1
    testkit.Bc(v, "clocate /y/")
    testkit.Check(t, "past a hidden line", fmt.Sprint(v.Cur, " ", v.Colptr), "3 3")
    v.Cur, v.Colptr = 2, 1
    testkit.Bc(v, "clocate /y/")
    testkit.Check(t, "not in a hidden current line", fmt.Sprint(v.Cur, " ", v.Colptr), "3 3")
    v.Cur, v.Colptr = 2, 1
    testkit.Bc(v, "set stream off")
    r := testkit.Bc(v, "clocate /y/")
    testkit.Check(t, "STREAM OFF, current hidden", r, "ERROR Target not found")
}

// The line protocol's READ reply has what READ stacks (QUEUE lines, as
// JSON's "queue"); a Latin-1 file's text goes to the macro in UTF-8.
func TestMacroLineReplyQueue(t *testing.T) {
    testkit.Ut(t)
    r := &macro.Reply{Read: true, Key: "ENTER", Line: "x", Queue: []string{"FIL 3 1 a", "CMD x"}}
    testkit.Check(t, "lines", strings.Join(r.Lines(), "|"), "QUEUE FIL 3 1 a|QUEUE CMD x|KEY ENTER|LINE x|RC 0")
    v := testkit.Aview(t, []string{"a"})
    v.Codec = editor.CodecFor([]string{"caf\xE9"}) // (a Latin-1 file)
    testkit.Check(t, "Latin-1 text", macro.Text(v, "caf\xE9"), "café")
    m := &macro.Run{Cv: v}
    rep, _ := m.Request("CMD", "emsg café")
    testkit.Check(t, "CMD's message", strings.Join(rep.Msgs, "|"), "café")
}

// CMD EXTRACT and CMD READ in the line protocol are the requests, as
// in JSON: EXTRACT's values as VAR lines.
func TestMacroCmdExtract(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    m := &macro.Run{Cv: v}
    for _, c := range []string{"extract /size/", "command ext /size/"} {
        rep, _ := m.Request("CMD", c)
        testkit.Check(t, c, strings.Join(rep.Lines(), "|"), "VAR size.0 1|VAR size.1 1|RC 0")
    }
}

// JSON strings, for the macros (bytes not UTF-8 as \udcXX) and the
// language servers (as they are).
func TestJSONQuote(t *testing.T) {
    s := "a\"\\\n\t\x01\x7f é\xff"
    testkit.Check(t, "macros", macro.JStr(s), `"a\"\\\n\t\u0001\u007f é\udcff"`)
    testkit.Check(t, "LSP", utils.JsonString(s), "\"a\\\"\\\\\\n\\t\\u0001\\u007f é\xff\"")
    x, ok := utils.JsonDecodeB(macro.JStr(s), true)
    testkit.Check(t, "back", fmt.Sprint(ok, " ", x == s), "true true")
}

// The fuzzy file list's order: by each part of the path in turn.
func TestFuzzyPathSort(t *testing.T) {
    l := fuzzy.PathSort([]string{"a.b/c", "a/b", "a", "a/b/c", "b", "a-x", "a/a"})
    testkit.Check(t, "order", strings.Join(l, " "), "a a/a a/b a/b/c a-x a.b/c b")
}
