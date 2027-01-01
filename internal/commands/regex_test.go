package commands_test

// Unit tests of regular expression targets, SET REGEX and REDO -- ported
// from the Icon version's unit tests.

import (
    "fmt"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func rxLines(t *testing.T) *editor.View {
    return testkit.Aview(t, []string{"x. one", "b.c two", "a. three", "dog", "Apple pie", "\tindented", "the end"})
}

func TestRegexTargets(t *testing.T) {
    testkit.Ut(t)
    v := rxLines(t)
    f := func(desc, s string, cur int, want string) {
        t.Helper()
        testkit.Check(t, desc, testkit.Findt(v, s, cur), want)
    }
    f("LOCATE `^[abc]\\.`", "`^[abc]\\.`", 0, "2 0")
    f("again, from line 2", "`^[abc]\\.`", 2, "3 0")
    testkit.Check(t, "implicit LOCATE `...`", editor.TgtStarts("`dog`"), true)
    f("closing ` optional", "`^dog$", 0, "4 0")
    f("alternation and groups", "`(pie|end)$`", 0, "5 0")
    f("\\w \\b classes", "`\\bthr\\w+`", 0, "3 0")
    f("& with a string", "`^[a-z]` & /two/", 0, "2 0")
    f("~ negates", "~`^[a-z.]`", 0, "5 0")
    commands.SetCase(v, "m i")
    f("CASE IGNORE", "`^apple`", 0, "5 0")
    commands.SetCase(v, "m r")
    f("CASE RESPECT", "`^apple`", 0, "- 2")
    v = testkit.Aview(t, []string{"X", "x"})
    commands.SetCase(v, "m i")
    f("CASE IGNORE regex x", "`^x$`", 0, "1 0")
    commands.SetCase(v, "m r")
    f("CASE RESPECT regex x after it", "`^x$`", 0, "2 0")
    v = rxLines(t)
    f("\\t is a tab (fillers skipped)", "`^\\tind`", 0, "6 0")
    v.Fd.Lines[5].Text = editor.TabNormalize(v, v.Lt(6))
    f("a tab expanded in the line", "`^\\tind`", 0, "6 0")
    sc := utils.Scan("a\\`b`")
    rx, _ := editor.TgtRegex(sc)
    testkit.Check(t, "\\` is a backtick", rx.Src, "a`b")
    testkit.Check(t, "invalid regex", parse("`a(b`"), "ERROR Invalid regular expression: `a(b`")
    // ZONE: ^ is the start of the zone
    v = testkit.Aview(t, []string{"abc xyz", "xyz abc"})
    commands.SetZone(v, "5 *")
    f("ZONE: ^ at the zone start", "`^xyz`", 0, "1 0")
    commands.SetZone(v, "1 *")
    // CLOCATE: the column of the match
    v = testkit.Aview(t, []string{"one two three"})
    v.Colptr = 1
    commands.CmdClocate(v, "`t[a-z]+e`")
    testkit.Check(t, "CLOCATE `t[a-z]+e`", v.Colptr, 9)
    _, ok := commands.CmdClocate(v, "`^o`")
    testkit.Check(t, "CLOCATE `^o` from column 9 fails", testkit.LastMsg(v, ok), "Target not found")
    // ALL and a range target
    v = testkit.Aview(t, []string{"int a;", "char b;", "int c;", "x"})
    commands.CmdAll(v, "`^int `")
    testkit.Check(t, "ALL `^int `", sels(v, 1, 2, 3, 4), "1010")
    commands.CmdAll(v, "")
    v.Cur = 1
    commands.CmdDelete(v, "`^x$`")
    testkit.Check(t, "DELETE to a regex", testkit.Joined(v), "x")
}

// SET REGEX: the lead-in character can be changed or turned off.
func TestSetRegex(t *testing.T) {
    testkit.Ut(t)
    t.Cleanup(func() { editor.TgtRxchar = "`" })
    v := testkit.Aview(t, []string{"a`b", "b! c", "x"})
    at := func(c string) string {
        v.Cur = 0
        return testkit.CmdOK(v, c, func() string { return utils.Itoa(v.Cur) })
    }
    commands.SetRegex(v, "on !")
    testkit.Check(t, "SET REGEX ON !", testkit.Q(v, "regex"), "REGEX ON !")
    testkit.Check(t, "! lead-in", at("locate !^b.*c$!"), "2") // (the Icon test had !^b!.*c$!, which ends at the second !)
    testkit.Check(t, "! regex with LOCATE", at("locate !^x$"), "3")
    // (a regular expression typed alone is not an implied LOCATE)
    v.Cur = 0
    _, ok0 := editor.Command(v, "-!^x$", false, "")
    testkit.Check(t, "regex without LOCATE refused", fmt.Sprint(ok0, " ", v.Cur), "false 0")
    testkit.Check(t, "` is an ordinary delimiter again", at("locate `b!`"), "2")
    testkit.Check(t, "\\! in a ! regex", at("locate !b\\! !"), "2")
    commands.SetRegex(v, "off")
    testkit.Check(t, "SET REGEX OFF", testkit.Q(v, "regex"), "REGEX OFF `")
    testkit.Check(t, "REGEX OFF: ` delimits a string", at("locate `b!`"), "2")
    editor.TgtRxchar = v.Rxchar
    testkit.Check(t, "REGEX OFF: not an implicit LOCATE", editor.TgtStarts("`x`"), false)
    commands.SetRegex(v, "on")
    testkit.Check(t, "SET REGEX ON (back to `)", testkit.Q(v, "regex"), "REGEX ON `")
    _, ok := commands.SetRegex(v, "on 5")
    testkit.Check(t, "refused: a digit", testkit.LastMsg(v, ok), "Invalid regular expression character: 5")
    _, ok = commands.SetRegex(v, "on ~")
    testkit.Check(t, "refused: the not sign", testkit.LastMsg(v, ok), "Invalid regular expression character: ~")
    _, ok = commands.SetRegex(v, "on ab")
    testkit.Check(t, "refused: two characters", testkit.LastMsg(v, ok), "Invalid operand: on ab")
    // LINEND ` (as in a PROFILE XEDIT) with another regex lead-in
    commands.SetLinend(v, "on `")
    commands.SetRegex(v, "on !")
    v.Cur = 0
    editor.RunLines(v, "locate !^x$!`-1")
    testkit.Check(t, "LINEND ` and REGEX !", v.Cur, 2)
    commands.SetLinend(v, "on #")
    commands.SetRegex(v, "on `")
}

// REDO: making again what UNDO reversed.
func TestRedo(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c", "d"})
    v.Points["C"] = 3
    pc := func() string {
        if l, ok := v.Points["C"]; ok {
            return utils.Itoa(l)
        }
        return "none"
    }
    testkit.Step(v, func() { editor.ReplaceLine(v, 1, "A") })
    testkit.Step(v, func() { editor.InsertLines(v, 2, []string{"x", "y"}, nil) })
    testkit.Step(v, func() { editor.DeleteLines(v, 5, 1) }) // (C's line)
    testkit.Check(t, "three changes", testkit.Joined(v)+" "+pc(), "A|b|x|y|d none")
    commands.CmdUndo(v, "")
    testkit.Check(t, "undo the delete: name back", testkit.Joined(v)+" "+pc(), "A|b|x|y|c|d 5")
    commands.CmdRedo(v, "")
    testkit.Check(t, "redo the delete: name gone", testkit.Joined(v)+" "+pc(), "A|b|x|y|d none")
    testkit.Check(t, "redo message", testkit.MsgOf(v), "1 change(s) redone")
    _, ok := commands.CmdRedo(v, "")
    testkit.Check(t, "nothing to redo", testkit.LastMsg(v, ok), "Nothing to redo")
    commands.CmdUndo(v, "*")
    testkit.Check(t, "undo all", testkit.Joined(v)+" "+pc(), "a|b|c|d 3")
    commands.CmdRedo(v, "2")
    testkit.Check(t, "redo 2", testkit.Joined(v), "A|b|x|y|c|d")
    commands.CmdRedo(v, "*")
    testkit.Check(t, "redo *", testkit.Joined(v), "A|b|x|y|d")
    commands.CmdUndo(v, "2")
    testkit.Check(t, "undo 2 again", testkit.Joined(v), "A|b|c|d")
    // a new change: the undone changes can no longer be redone
    testkit.Step(v, func() { editor.ReplaceLine(v, 2, "B") })
    _, ok = commands.CmdRedo(v, "")
    testkit.Check(t, "redo after a new change", testkit.LastMsg(v, ok), "Nothing to redo")
    commands.CmdUndo(v, "")
    commands.CmdUndo(v, "")
    testkit.Check(t, "undo still works", testkit.Joined(v), "a|b|c|d")
    testkit.Check(t, "REDO by command", testkit.CmdOK(v, "redo 1", func() string { return testkit.Joined(v) }), "A|b|c|d")
    testkit.Check(t, "REDO bad operand", testkit.CmdOK(v, "redo x", func() string { return "ok" }), "Invalid operand: x")
    // selection levels come back with the lines
    v = testkit.Aview(t, []string{"a", "b", "c"})
    v.Fd.Lines[1].Sel = 4
    testkit.Step(v, func() { editor.DeleteLines(v, 2, 1) })
    commands.CmdUndo(v, "")
    commands.CmdRedo(v, "")
    commands.CmdUndo(v, "")
    testkit.Check(t, "selection level kept through undo/redo", fmt.Sprint(v.Fd.Lines[1].Sel), "4")
}
