package main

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
)

// cmdOK runs command c: what view v then is (as f says), or the message.
func cmdOK(v *View, c string, f func() string) string {
    if _, ok := command(v, c, false, ""); !ok {
        return msgOf(v)
    }
    return f()
}

func cmdName(e *cmdEntry) string {
    if e == nil {
        return "(none)"
    }
    return e.name
}

// Abbreviations of commands, operands and colors.
func TestAbbreviations(t *testing.T) {
    ut(t)
    for _, c := range [][2]string{{"H", "HELP"}, {"FU", "FUP"}, {"FUZ", "FUZZY"}, {"NFU", "NFUP"}, {"RGTLEFT", "RGTLEFT"},
        {"ALT", "ALTER"}} {
        check(t, c[0]+" is "+c[1], cmdName(cmdLookup(c[0])), c[1])
    }
    for _, c := range [][2]string{{"PA", "PA"}, {"AU", "AUTOSAVE"}, {"AUTOI", "AUTOINDENT"}} {
        check(t, "SET "+c[0]+" is "+c[1], cmdName(setLookup(c[0])), c[1])
    }
    // colors: the basic ones from one letter, the others from three
    c := &Color{}
    parseColor([]string{"B", "ON", "Y", "U", "H"}, c, false)
    check(t, "color B ON Y U H", fmt.Sprint(c.name, " ", c.bg, " ", c.ext, " ", c.high), "BLUE YELLOW UNDERLINE true")
    c = &Color{}
    parseColor([]string{"BLA", "NON", "N"}, c, false)
    check(t, "color BLA NON N", fmt.Sprint(c.name, " ", c.ext, " ", c.high), "BLACK NONE false")
    c = &Color{}
    parseColor([]string{"D"}, c, false)
    check(t, "color D is DEFAULT", c.name, "DEFAULT")
    c = &Color{}
    parseColor([]string{"BLI"}, c, false)
    check(t, "color BLI is BLINK", c.ext, "BLINK")
    v := aview(t, []string{"a"})
    _, ok := setPrefix(v, "n")
    check(t, "SET PREFIX N is NULLS", lastMsg(v, ok), "ok")
    _, ok = setGutter(v, "on r")
    check(t, "SET GUTTER ON R", lastMsg(v, ok)+" "+v.gutter, "ok RIGHT")
    check(t, "QUERY DISP", q(v, "disp"), "DISPLAY 0 0")
    v.msgs = nil
    _, ok = cmdCursor(v, "home p 30")
    check(t, "CURSOR ... P n: Priority", lastMsg(v, ok), "ok")
}

// RECOVER, HEXTYPE, SUPERSET, the TABL prefix command and the SET and
// QUERY items added with them.
func TestWorthHaving(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c", "d"})
    v.fname = "worth.txt"
    v.cur = 2
    command(v, "delete 2", false, "")
    check(t, "RECOVER 1: the last deleted, before the current line",
        cmdOK(v, "recover 1", func() string { return joined(v) + " " + itoa(v.cur) }), "a|c|d 2")
    check(t, "RECOVER: the rest", cmdOK(v, "rec", func() string { return joined(v) }), "a|b|c|d")
    v.msgs = nil
    check(t, "RECOVER: none left", cmdOK(v, "recover", func() string { return "ok" }), "No line(s) to recover")
    v = aview(t, []string{"AB", "c d"})
    v.msgs = nil
    command(v, "hextype 2", false, "")
    check(t, "HEXTYPE 2", strings.Join(v.msgs, "|")+"|"+itoa(v.cur), "4142|A B|632064|c   d|2")
    check(t, "SUPERSET", cmdOK(v, "superset /zone 2 5/wrap on/", func() string {
        return fmt.Sprint(v.zoneL, v.zoneR, v.wrap)
    }), "2 5 true")
    v = aview(t, []string{"x"})
    check(t, "SET TOFEOF OFF", cmdOK(v, "set tofeof off", func() string { return q(v, "tofeof") + " [" + tofText(v) + "]" }), "TOFEOF OFF []")
    qf := func(item string) func() string { return func() string { return q(v, item) } }
    check(t, "SET TABLINE ON 5", cmdOK(v, "set tabl on 5", qf("tabl")), "TABLINE ON 5")
    check(t, "SET TABLINE OFF keeps the row", cmdOK(v, "set tabline off", qf("tabline")), "TABLINE OFF 5")
    check(t, "tab line text", tablineText(aview(t, []string{"x"}), 12, 1), "T   T    T  ")
    check(t, "SET COLPTR", cmdOK(v, "set colp off", qf("colptr")), "COLPTR OFF")
    check(t, "SET HEX", cmdOK(v, "set hex on", qf("hex")), "HEX ON")
    v = aview(t, []string{"ABC", "xyz"})
    command(v, "set hex on", false, "")
    command(v, ":0", false, "")
    check(t, "HEX: a target", cmdOK(v, "/x'78'/", func() string { return itoa(v.cur) }), "2")
    check(t, "HEX: CHANGE", cmdOK(v, "c/x'7879'/x'4142'/", func() string { return joined(v) }), "ABC|ABz")
    v.msgs = nil
    check(t, "HEX: odd digits", cmdOK(v, "/x'7'/", func() string { return "found" }), "Invalid hexadecimal string: /x'7'/")
    command(v, "set hex off", false, "")
    check(t, "HEX OFF: as typed", cmdOK(v, "c/x'41'/q/", func() string { return joined(v) }), "No line(s) changed")
    check(t, "SET ALT 3 7", cmdOK(v, "set alt 3 7", qf("alt")), "ALT 3 7")
    check(t, "SET ALT 1", cmdOK(v, "set alt 1", qf("alt")), "ALT 1 7")
    check(t, "QUERY AU", q(v, "au"), "AUTOSAVE OFF")
    check(t, "SET ENTER", cmdOK(v, "set enter only top", qf("enter")), "ENTER ONLY top")
    check(t, "SET ENTER (none)", cmdOK(v, "set enter", qf("enter")), "ENTER UNDEFINED")
    check(t, "QUERY TOL EOL", q(v, "tol")+" "+q(v, "eol"), "TOL OFF EOL OFF")
    v.colptr = 4
    check(t, "QUERY EOL past the line", q(v, "eol"), "EOL ON")
    check(t, "QUERY UPDATE UNTIL", q(v, "upd")+"|"+q(v, "unt"), "UPDATE OFF|UNTIL ")
    check(t, "QUERY WIDTH", q(aview(t, []string{"ab", "abcd"}), "w"), "WIDTH 4")
    check(t, "QUERY ACTION", q(aview(t, []string{"x"}), "action"), "ACTION OFF")
    check(t, "QUERY UNIQUEID", regexp.MustCompile(`^UNIQUEID \d+$`).MatchString(q(v, "uniq")), true)
    v.fd.history = append([]string{"top"}, v.fd.history...)
    check(t, "QUERY =", q(v, "="), "= top")
    // AUTOSAVE: a copy after every n changes, gone when the file is saved
    v = aview(t, []string{"one"})
    v.fname = t.TempDir() + "/as"
    command(v, "set autosave 2", false, "")
    v.fd.alt = 1
    autosaveCheck(v)
    p, _ := autosavePath(v, true)
    _, err := os.Stat(p)
    check(t, "AUTOSAVE: not yet", err != nil, true)
    v.fd.alt = 2
    autosaveCheck(v)
    check(t, "AUTOSAVE: written", fileText(p), "one\n")
    check(t, "QUERY AUTOSAVE", q(v, "autosave"), "AUTOSAVE 2 "+p+" 0")
    saveFile(v, "")
    _, err = os.Stat(p)
    check(t, "AUTOSAVE: gone after SAVE", err != nil, true)
}

// COMPRESS and EXPAND, SET MASK, input mode and power typing.
func TestInputMode(t *testing.T) {
    ut(t)
    // COMPRESS and EXPAND: realign a table to new tab columns
    v := aview(t, []string{"COUNTRY       MEN WOMEN", "SWEDEN        71.8 76.5", "x y"})
    command(v, "set tabs 1 15 20", false, "")
    // (a single blank before a column is a tab too: 76.5 is at 20)
    check(t, "COMPRESS 2", cmdOK(v, "compress 2", func() string { return tabCompress(joined(v)) + " " + itoa(v.cur) }),
        "COUNTRY\tMEN WOMEN|SWEDEN\t71.8\t76.5|x y 2")
    command(v, "set tabs 1 10 20", false, "")
    v.cur = 1
    check(t, "EXPAND *", cmdOK(v, "expand *", func() string { return joined(v) }),
        "COUNTRY  MEN WOMEN|SWEDEN   71.8      76.5|x y")
    check(t, "COMPRESS: a single blank too", compressText("ab c", []int{4}), "ab\tc")
    check(t, "COMPRESS: leading blanks", compressText("    x", []int{5}), "\tx")
    check(t, "COMPRESS: blanks past a column stay", compressText("a      b", []int{3, 5}), "a\t\t   b")
    v = aview(t, []string{"a\tb"})
    command(v, "set tabs 1 9", false, "")
    check(t, "EXPAND as a terminal does (TABS 1 9)", cmdOK(v, "exp", func() string { return joined(v) }), "a       b")
    v = aview(t, []string{"a\tb"})
    command(v, "set tabs 1 4", false, "")
    command(v, "set trunc 3", false, "")
    check(t, "EXPAND past TRUNC: cut (SPILL OFF)", cmdOK(v, "expand", func() string { return joined(v) }), "a")
    v = aview(t, []string{"a\tb", "c"})
    command(v, "set tabs 1 4", false, "")
    command(v, "set trunc 3", false, "")
    command(v, "set spill on", false, "")
    check(t, "EXPAND past TRUNC: SPILL ON", cmdOK(v, "expand", func() string { return joined(v) + " " + itoa(v.cur) }), "a|b|c 2")
    // SET MASK
    v = aview(t, []string{"a"})
    check(t, "SET MASK Immed", cmdOK(v, "set mask immed   /*  */", func() string { return q(v, "mask") }), "MASK   /*  */")
    check(t, "ADD: the mask", cmdOK(v, "add", func() string { return joined(v) }), "a|  /*  */")
    check(t, "INPUT text: typed over the mask", cmdOK(v, "input x", func() string { return v.lt(v.cur) }), "x /*  */")
    check(t, "REPLACE: over the mask", cmdOK(v, "replace hello", func() string { return v.lt(v.cur) }), "hello */")
    command(v, "set mask immed", false, "")
    check(t, "SET MASK Immed alone: blank", q(v, "mask"), "MASK ")
    check(t, "SET MASK Modify", cmdOK(v, "set mask m", func() string { return v.cmdtext + fmt.Sprint(v.maskdef) }), "true")
    check(t, "SET MASK Define: the scale", cmdOK(v, "set mask d", func() string { return v.cmdtext[:5] }), "|...+")
    check(t, "SET MASK bad", cmdOK(v, "set mask x", func() string { return "set" }), "Invalid operand: x")
    // (a screen too narrow for the scale: no crash, an empty scale)
    scr.cols = 5
    check(t, "SET MASK Define, 5 columns", cmdOK(v, "set mask d", func() string { return "[" + v.cmdtext + "]" }), "[]")
    scr.cols = 80
    // input mode: the rows typed in, up to the last, after the current line
    v = aview(t, []string{"a", "b"})
    command(v, "input", false, "")
    check(t, "INPUT: input mode", v.inputmode, "INPUT")
    inputAdd(v, map[int]InputRow{1: {1, "one   "}, 3: {1, "three "}})
    check(t, "input mode: rows added", joined(v)+" "+itoa(v.cur), "a|one||three|b 4")
    v = aview(t, []string{"a"})
    v.cur = 2 // (End of File)
    command(v, "input", false, "")
    check(t, "INPUT at End of File: after the last line", v.cur, 1)
    command(v, "set mask immed ..", false, "")
    inputAdd(v, map[int]InputRow{2: {1, "x"}})
    check(t, "input mode: rows not typed in are the mask", joined(v), "a|..|x.")
    inputEnd(v)
    check(t, "input mode ended", v.inputmode, "")
    // power typing
    v = aview(t, []string{"top"})
    check(t, "POWERINP", cmdOK(v, "powerinp", func() string { return v.inputmode }), "POWER")
    powerAdd(v, "one two three four#  five#", 9)
    check(t, "power typing: lines, split between words and at #", joined(v)+" "+itoa(v.cur), "top|one two|three|four|five 5")
    v = aview(t, []string{"x"})
    powerAdd(v, "  indented abcdefghijkl", 10)
    check(t, "power typing: a long word cut, the first indent kept", joined(v), "x|  indented|abcdefghij|kl")
    check(t, "power typing: nothing typed", powerAdd(v, "   ", 8), false)
}
