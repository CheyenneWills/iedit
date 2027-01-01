package commands_test

// Unit tests of abbreviations, RECOVER, HEXTYPE, SUPERSET, HEX,
// AUTOSAVE and other SET and QUERY items, COMPRESS and EXPAND, SET MASK,
// input mode and power typing -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "os"
    "regexp"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// Abbreviations of commands, operands and colors.
func TestAbbreviations(t *testing.T) {
    testkit.Ut(t)
    for _, c := range [][2]string{{"H", "HELP"}, {"FU", "FUP"}, {"FUZ", "FUZZY"}, {"NFU", "NFUP"}, {"RGTLEFT", "RGTLEFT"},
        {"ALT", "ALTER"}} {
        testkit.Check(t, c[0]+" is "+c[1], testkit.CmdName(editor.CmdLookup(c[0])), c[1])
    }
    for _, c := range [][2]string{{"PA", "PA"}, {"AU", "AUTOSAVE"}, {"AUTOI", "AUTOINDENT"}} {
        testkit.Check(t, "SET "+c[0]+" is "+c[1], testkit.CmdName(editor.SetLookup(c[0])), c[1])
    }
    // colors: the basic ones from one letter, the others from three
    c := &editor.Color{}
    editor.ParseColor([]string{"B", "ON", "Y", "U", "H"}, c, false)
    testkit.Check(t, "color B ON Y U H", fmt.Sprint(c.Name, " ", c.Bg, " ", c.Ext, " ", c.High), "BLUE YELLOW UNDERLINE true")
    c = &editor.Color{}
    editor.ParseColor([]string{"BLA", "NON", "N"}, c, false)
    testkit.Check(t, "color BLA NON N", fmt.Sprint(c.Name, " ", c.Ext, " ", c.High), "BLACK NONE false")
    c = &editor.Color{}
    editor.ParseColor([]string{"D"}, c, false)
    testkit.Check(t, "color D is DEFAULT", c.Name, "DEFAULT")
    c = &editor.Color{}
    editor.ParseColor([]string{"BLI"}, c, false)
    testkit.Check(t, "color BLI is BLINK", c.Ext, "BLINK")
    v := testkit.Aview(t, []string{"a"})
    _, ok := commands.SetPrefix(v, "n")
    testkit.Check(t, "SET PREFIX N is NULLS", testkit.LastMsg(v, ok), "ok")
    _, ok = commands.SetGutter(v, "on r")
    testkit.Check(t, "SET GUTTER ON R", testkit.LastMsg(v, ok)+" "+v.Gutter, "ok RIGHT")
    testkit.Check(t, "QUERY DISP", testkit.Q(v, "disp"), "DISPLAY 0 0")
    v.Msgs = nil
    _, ok = commands.CmdCursor(v, "home p 30")
    testkit.Check(t, "CURSOR ... P n: Priority", testkit.LastMsg(v, ok), "ok")
}

// RECOVER, HEXTYPE, SUPERSET, the TABL prefix command and the SET and
// QUERY items added with them.
func TestWorthHaving(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c", "d"})
    v.Fname = "worth.txt"
    v.Cur = 2
    editor.Command(v, "delete 2", false, "")
    testkit.Check(t, "RECOVER 1: the last deleted, before the current line",
        testkit.CmdOK(v, "recover 1", func() string { return testkit.Joined(v) + " " + utils.Itoa(v.Cur) }), "a|c|d 2")
    testkit.Check(t, "RECOVER: the rest", testkit.CmdOK(v, "rec", func() string { return testkit.Joined(v) }), "a|b|c|d")
    v.Msgs = nil
    testkit.Check(t, "RECOVER: none left", testkit.CmdOK(v, "recover", func() string { return "ok" }), "No line(s) to recover")
    v = testkit.Aview(t, []string{"AB", "c d"})
    v.Msgs = nil
    editor.Command(v, "hextype 2", false, "")
    testkit.Check(t, "HEXTYPE 2", strings.Join(v.Msgs, "|")+"|"+utils.Itoa(v.Cur), "4142|A B|632064|c   d|2")
    testkit.Check(t, "SUPERSET", testkit.CmdOK(v, "superset /zone 2 5/wrap on/", func() string {
        return fmt.Sprint(v.ZoneL, v.ZoneR, v.Wrap)
    }), "2 5 true")
    v = testkit.Aview(t, []string{"x"})
    testkit.Check(t, "SET TOFEOF OFF", testkit.CmdOK(v, "set tofeof off", func() string { return testkit.Q(v, "tofeof") + " [" + screen.TofText(v) + "]" }), "TOFEOF OFF []")
    qf := func(item string) func() string { return func() string { return testkit.Q(v, item) } }
    testkit.Check(t, "SET TABLINE ON 5", testkit.CmdOK(v, "set tabl on 5", qf("tabl")), "TABLINE ON 5")
    testkit.Check(t, "SET TABLINE OFF keeps the row", testkit.CmdOK(v, "set tabline off", qf("tabline")), "TABLINE OFF 5")
    testkit.Check(t, "tab line text", screen.TablineText(testkit.Aview(t, []string{"x"}), 12, 1), "T   T    T  ")
    testkit.Check(t, "SET COLPTR", testkit.CmdOK(v, "set colp off", qf("colptr")), "COLPTR OFF")
    testkit.Check(t, "SET HEX", testkit.CmdOK(v, "set hex on", qf("hex")), "HEX ON")
    v = testkit.Aview(t, []string{"ABC", "xyz"})
    editor.Command(v, "set hex on", false, "")
    editor.Command(v, ":0", false, "")
    testkit.Check(t, "HEX: a target", testkit.CmdOK(v, "/x'78'/", func() string { return utils.Itoa(v.Cur) }), "2")
    testkit.Check(t, "HEX: CHANGE", testkit.CmdOK(v, "c/x'7879'/x'4142'/", func() string { return testkit.Joined(v) }), "ABC|ABz")
    v.Msgs = nil
    testkit.Check(t, "HEX: odd digits", testkit.CmdOK(v, "/x'7'/", func() string { return "found" }), "Invalid hexadecimal string: /x'7'/")
    editor.Command(v, "set hex off", false, "")
    testkit.Check(t, "HEX OFF: as typed", testkit.CmdOK(v, "c/x'41'/q/", func() string { return testkit.Joined(v) }), "No line(s) changed")
    testkit.Check(t, "SET ALT 3 7", testkit.CmdOK(v, "set alt 3 7", qf("alt")), "ALT 3 7")
    testkit.Check(t, "SET ALT 1", testkit.CmdOK(v, "set alt 1", qf("alt")), "ALT 1 7")
    testkit.Check(t, "QUERY AU", testkit.Q(v, "au"), "AUTOSAVE OFF")
    testkit.Check(t, "SET ENTER", testkit.CmdOK(v, "set enter only top", qf("enter")), "ENTER ONLY top")
    testkit.Check(t, "SET ENTER (none)", testkit.CmdOK(v, "set enter", qf("enter")), "ENTER UNDEFINED")
    testkit.Check(t, "QUERY TOL EOL", testkit.Q(v, "tol")+" "+testkit.Q(v, "eol"), "TOL OFF EOL OFF")
    v.Colptr = 4
    testkit.Check(t, "QUERY EOL past the line", testkit.Q(v, "eol"), "EOL ON")
    testkit.Check(t, "QUERY UPDATE UNTIL", testkit.Q(v, "upd")+"|"+testkit.Q(v, "unt"), "UPDATE OFF|UNTIL ")
    testkit.Check(t, "QUERY WIDTH", testkit.Q(testkit.Aview(t, []string{"ab", "abcd"}), "w"), "WIDTH 4")
    testkit.Check(t, "QUERY ACTION", testkit.Q(testkit.Aview(t, []string{"x"}), "action"), "ACTION OFF")
    testkit.Check(t, "QUERY UNIQUEID", regexp.MustCompile(`^UNIQUEID \d+$`).MatchString(testkit.Q(v, "uniq")), true)
    v.Fd.History = append([]string{"top"}, v.Fd.History...)
    testkit.Check(t, "QUERY =", testkit.Q(v, "="), "= top")
    // AUTOSAVE: a copy after every n changes, gone when the file is saved
    v = testkit.Aview(t, []string{"one"})
    v.Fname = t.TempDir() + "/as"
    editor.Command(v, "set autosave 2", false, "")
    v.Fd.Alt = 1
    editor.AutosaveCheck(v)
    p, _ := editor.AutosavePath(v, true)
    _, err := os.Stat(p)
    testkit.Check(t, "AUTOSAVE: not yet", err != nil, true)
    v.Fd.Alt = 2
    editor.AutosaveCheck(v)
    testkit.Check(t, "AUTOSAVE: written", testkit.FileText(p), "one\n")
    testkit.Check(t, "QUERY AUTOSAVE", testkit.Q(v, "autosave"), "AUTOSAVE 2 "+p+" 0")
    editor.SaveFile(v, "")
    _, err = os.Stat(p)
    testkit.Check(t, "AUTOSAVE: gone after SAVE", err != nil, true)
}

// COMPRESS and EXPAND, SET MASK, input mode and power typing.
func TestInputMode(t *testing.T) {
    testkit.Ut(t)
    // COMPRESS and EXPAND: realign a table to new tab columns
    v := testkit.Aview(t, []string{"COUNTRY       MEN WOMEN", "SWEDEN        71.8 76.5", "x y"})
    editor.Command(v, "set tabs 1 15 20", false, "")
    // (a single blank before a column is a tab too: 76.5 is at 20)
    testkit.Check(t, "COMPRESS 2", testkit.CmdOK(v, "compress 2", func() string { return editor.TabCompress(testkit.Joined(v)) + " " + utils.Itoa(v.Cur) }),
        "COUNTRY\tMEN WOMEN|SWEDEN\t71.8\t76.5|x y 2")
    editor.Command(v, "set tabs 1 10 20", false, "")
    v.Cur = 1
    testkit.Check(t, "EXPAND *", testkit.CmdOK(v, "expand *", func() string { return testkit.Joined(v) }),
        "COUNTRY  MEN WOMEN|SWEDEN   71.8      76.5|x y")
    testkit.Check(t, "COMPRESS: a single blank too", editor.CompressText("ab c", []int{4}), "ab\tc")
    testkit.Check(t, "COMPRESS: leading blanks", editor.CompressText("    x", []int{5}), "\tx")
    testkit.Check(t, "COMPRESS: blanks past a column stay", editor.CompressText("a      b", []int{3, 5}), "a\t\t   b")
    v = testkit.Aview(t, []string{"a\tb"})
    editor.Command(v, "set tabs 1 9", false, "")
    testkit.Check(t, "EXPAND as a terminal does (TABS 1 9)", testkit.CmdOK(v, "exp", func() string { return testkit.Joined(v) }), "a       b")
    v = testkit.Aview(t, []string{"a\tb"})
    editor.Command(v, "set tabs 1 4", false, "")
    editor.Command(v, "set trunc 3", false, "")
    testkit.Check(t, "EXPAND past TRUNC: cut (SPILL OFF)", testkit.CmdOK(v, "expand", func() string { return testkit.Joined(v) }), "a")
    v = testkit.Aview(t, []string{"a\tb", "c"})
    editor.Command(v, "set tabs 1 4", false, "")
    editor.Command(v, "set trunc 3", false, "")
    editor.Command(v, "set spill on", false, "")
    testkit.Check(t, "EXPAND past TRUNC: SPILL ON", testkit.CmdOK(v, "expand", func() string { return testkit.Joined(v) + " " + utils.Itoa(v.Cur) }), "a|b|c 2")
    // SET MASK
    v = testkit.Aview(t, []string{"a"})
    testkit.Check(t, "SET MASK Immed", testkit.CmdOK(v, "set mask immed   /*  */", func() string { return testkit.Q(v, "mask") }), "MASK   /*  */")
    testkit.Check(t, "ADD: the mask", testkit.CmdOK(v, "add", func() string { return testkit.Joined(v) }), "a|  /*  */")
    testkit.Check(t, "INPUT text: typed over the mask", testkit.CmdOK(v, "input x", func() string { return v.Lt(v.Cur) }), "x /*  */")
    testkit.Check(t, "REPLACE: over the mask", testkit.CmdOK(v, "replace hello", func() string { return v.Lt(v.Cur) }), "hello */")
    editor.Command(v, "set mask immed", false, "")
    testkit.Check(t, "SET MASK Immed alone: blank", testkit.Q(v, "mask"), "MASK ")
    testkit.Check(t, "SET MASK Modify", testkit.CmdOK(v, "set mask m", func() string { return v.Cmdtext + fmt.Sprint(v.Maskdef) }), "true")
    testkit.Check(t, "SET MASK Define: the scale", testkit.CmdOK(v, "set mask d", func() string { return v.Cmdtext[:5] }), "|...+")
    testkit.Check(t, "SET MASK bad", testkit.CmdOK(v, "set mask x", func() string { return "set" }), "Invalid operand: x")
    // (a screen too narrow for the scale: no crash, an empty scale)
    editor.Scr.Cols = 5
    testkit.Check(t, "SET MASK Define, 5 columns", testkit.CmdOK(v, "set mask d", func() string { return "[" + v.Cmdtext + "]" }), "[]")
    editor.Scr.Cols = 80
    // input mode: the rows typed in, up to the last, after the current line
    v = testkit.Aview(t, []string{"a", "b"})
    editor.Command(v, "input", false, "")
    testkit.Check(t, "INPUT: input mode", v.Inputmode, "INPUT")
    editor.InputAdd(v, map[int]editor.InputRow{1: {Col: 1, Text: "one   "}, 3: {Col: 1, Text: "three "}})
    testkit.Check(t, "input mode: rows added", testkit.Joined(v)+" "+utils.Itoa(v.Cur), "a|one||three|b 4")
    v = testkit.Aview(t, []string{"a"})
    v.Cur = 2 // (End of File)
    editor.Command(v, "input", false, "")
    testkit.Check(t, "INPUT at End of File: after the last line", v.Cur, 1)
    editor.Command(v, "set mask immed ..", false, "")
    editor.InputAdd(v, map[int]editor.InputRow{2: {Col: 1, Text: "x"}})
    testkit.Check(t, "input mode: rows not typed in are the mask", testkit.Joined(v), "a|..|x.")
    editor.InputEnd(v)
    testkit.Check(t, "input mode ended", v.Inputmode, "")
    // power typing
    v = testkit.Aview(t, []string{"top"})
    testkit.Check(t, "POWERINP", testkit.CmdOK(v, "powerinp", func() string { return v.Inputmode }), "POWER")
    editor.PowerAdd(v, "one two three four#  five#", 9)
    testkit.Check(t, "power typing: lines, split between words and at #", testkit.Joined(v)+" "+utils.Itoa(v.Cur), "top|one two|three|four|five 5")
    v = testkit.Aview(t, []string{"x"})
    editor.PowerAdd(v, "  indented abcdefghijkl", 10)
    testkit.Check(t, "power typing: a long word cut, the first indent kept", testkit.Joined(v), "x|  indented|abcdefghij|kl")
    testkit.Check(t, "power typing: nothing typed", editor.PowerAdd(v, "   ", 8), false)
}
