package main

// Unit tests of regular expression targets, SET REGEX and REDO -- ported
// from the Icon version's unit tests.

import (
    "fmt"
    "testing"
)

func rxLines(t *testing.T) *View {
    return aview(t, []string{"x. one", "b.c two", "a. three", "dog", "Apple pie", "\tindented", "the end"})
}

func TestRegexTargets(t *testing.T) {
    ut(t)
    v := rxLines(t)
    f := func(desc, s string, cur int, want string) { t.Helper(); check(t, desc, findt(v, s, cur), want) }
    f("LOCATE `^[abc]\\.`", "`^[abc]\\.`", 0, "2 0")
    f("again, from line 2", "`^[abc]\\.`", 2, "3 0")
    check(t, "implicit LOCATE `...`", tgtStarts("`dog`"), true)
    f("closing ` optional", "`^dog$", 0, "4 0")
    f("alternation and groups", "`(pie|end)$`", 0, "5 0")
    f("\\w \\b classes", "`\\bthr\\w+`", 0, "3 0")
    f("& with a string", "`^[a-z]` & /two/", 0, "2 0")
    f("~ negates", "~`^[a-z.]`", 0, "5 0")
    setCase(v, "m i")
    f("CASE IGNORE", "`^apple`", 0, "5 0")
    setCase(v, "m r")
    f("CASE RESPECT", "`^apple`", 0, "- 2")
    v = aview(t, []string{"X", "x"})
    setCase(v, "m i")
    f("CASE IGNORE regex x", "`^x$`", 0, "1 0")
    setCase(v, "m r")
    f("CASE RESPECT regex x after it", "`^x$`", 0, "2 0")
    v = rxLines(t)
    f("\\t is a tab (fillers skipped)", "`^\\tind`", 0, "6 0")
    v.fd.lines[5].text = tabNormalize(v, v.lt(6))
    f("a tab expanded in the line", "`^\\tind`", 0, "6 0")
    sc := scan("a\\`b`")
    rx, _ := tgtRegex(sc)
    check(t, "\\` is a backtick", rx.src, "a`b")
    check(t, "invalid regex", parse("`a(b`"), "ERROR Invalid regular expression: `a(b`")
    // ZONE: ^ is the start of the zone
    v = aview(t, []string{"abc xyz", "xyz abc"})
    setZone(v, "5 *")
    f("ZONE: ^ at the zone start", "`^xyz`", 0, "1 0")
    setZone(v, "1 *")
    // CLOCATE: the column of the match
    v = aview(t, []string{"one two three"})
    v.colptr = 1
    cmdClocate(v, "`t[a-z]+e`")
    check(t, "CLOCATE `t[a-z]+e`", v.colptr, 9)
    _, ok := cmdClocate(v, "`^o`")
    check(t, "CLOCATE `^o` from column 9 fails", lastMsg(v, ok), "Target not found")
    // ALL and a range target
    v = aview(t, []string{"int a;", "char b;", "int c;", "x"})
    cmdAll(v, "`^int `")
    check(t, "ALL `^int `", sels(v, 1, 2, 3, 4), "1010")
    cmdAll(v, "")
    v.cur = 1
    cmdDelete(v, "`^x$`")
    check(t, "DELETE to a regex", joined(v), "x")
}

// SET REGEX: the lead-in character can be changed or turned off.
func TestSetRegex(t *testing.T) {
    ut(t)
    t.Cleanup(func() { tgtRxchar = "`" })
    v := aview(t, []string{"a`b", "b! c", "x"})
    at := func(c string) string {
        v.cur = 0
        return cmdOK(v, c, func() string { return itoa(v.cur) })
    }
    setRegex(v, "on !")
    check(t, "SET REGEX ON !", q(v, "regex"), "REGEX ON !")
    check(t, "! lead-in", at("locate !^b.*c$!"), "2") // (the Icon test had !^b!.*c$!, which ends at the second !)
    check(t, "! regex with LOCATE", at("locate !^x$"), "3")
    // (a regular expression typed alone is not an implied LOCATE)
    v.cur = 0
    _, ok0 := command(v, "-!^x$", false, "")
    check(t, "regex without LOCATE refused", fmt.Sprint(ok0, " ", v.cur), "false 0")
    check(t, "` is an ordinary delimiter again", at("locate `b!`"), "2")
    check(t, "\\! in a ! regex", at("locate !b\\! !"), "2")
    setRegex(v, "off")
    check(t, "SET REGEX OFF", q(v, "regex"), "REGEX OFF `")
    check(t, "REGEX OFF: ` delimits a string", at("locate `b!`"), "2")
    tgtRxchar = v.rxchar
    check(t, "REGEX OFF: not an implicit LOCATE", tgtStarts("`x`"), false)
    setRegex(v, "on")
    check(t, "SET REGEX ON (back to `)", q(v, "regex"), "REGEX ON `")
    _, ok := setRegex(v, "on 5")
    check(t, "refused: a digit", lastMsg(v, ok), "Invalid regular expression character: 5")
    _, ok = setRegex(v, "on ~")
    check(t, "refused: the not sign", lastMsg(v, ok), "Invalid regular expression character: ~")
    _, ok = setRegex(v, "on ab")
    check(t, "refused: two characters", lastMsg(v, ok), "Invalid operand: on ab")
    // LINEND ` (as in a PROFILE XEDIT) with another regex lead-in
    setLinend(v, "on `")
    setRegex(v, "on !")
    v.cur = 0
    runLines(v, "locate !^x$!`-1")
    check(t, "LINEND ` and REGEX !", v.cur, 2)
    setLinend(v, "on #")
    setRegex(v, "on `")
}

// REDO: making again what UNDO reversed.
func TestRedo(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c", "d"})
    v.points["C"] = 3
    pc := func() string {
        if l, ok := v.points["C"]; ok {
            return itoa(l)
        }
        return "none"
    }
    step(v, func() { replaceLine(v, 1, "A") })
    step(v, func() { insertLines(v, 2, []string{"x", "y"}, nil) })
    step(v, func() { deleteLines(v, 5, 1) }) // (C's line)
    check(t, "three changes", joined(v)+" "+pc(), "A|b|x|y|d none")
    cmdUndo(v, "")
    check(t, "undo the delete: name back", joined(v)+" "+pc(), "A|b|x|y|c|d 5")
    cmdRedo(v, "")
    check(t, "redo the delete: name gone", joined(v)+" "+pc(), "A|b|x|y|d none")
    check(t, "redo message", msgOf(v), "1 change(s) redone")
    _, ok := cmdRedo(v, "")
    check(t, "nothing to redo", lastMsg(v, ok), "Nothing to redo")
    cmdUndo(v, "*")
    check(t, "undo all", joined(v)+" "+pc(), "a|b|c|d 3")
    cmdRedo(v, "2")
    check(t, "redo 2", joined(v), "A|b|x|y|c|d")
    cmdRedo(v, "*")
    check(t, "redo *", joined(v), "A|b|x|y|d")
    cmdUndo(v, "2")
    check(t, "undo 2 again", joined(v), "A|b|c|d")
    // a new change: the undone changes can no longer be redone
    step(v, func() { replaceLine(v, 2, "B") })
    _, ok = cmdRedo(v, "")
    check(t, "redo after a new change", lastMsg(v, ok), "Nothing to redo")
    cmdUndo(v, "")
    cmdUndo(v, "")
    check(t, "undo still works", joined(v), "a|b|c|d")
    check(t, "REDO by command", cmdOK(v, "redo 1", func() string { return joined(v) }), "A|b|c|d")
    check(t, "REDO bad operand", cmdOK(v, "redo x", func() string { return "ok" }), "Invalid operand: x")
    // selection levels come back with the lines
    v = aview(t, []string{"a", "b", "c"})
    v.fd.lines[1].sel = 4
    step(v, func() { deleteLines(v, 2, 1) })
    cmdUndo(v, "")
    cmdRedo(v, "")
    cmdUndo(v, "")
    check(t, "selection level kept through undo/redo", fmt.Sprint(v.fd.lines[1].sel), "4")
}
